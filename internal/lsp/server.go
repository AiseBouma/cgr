// Package lsp is the language server of cgr (cgrc -lsp): an editor (the VS Code extension in editors/vscode, or any
// other editor that speaks the Language Server Protocol) starts it and talks JSON-RPC with it over stdin and stdout.
//
// For now it does one thing: it checks the program while you type (with the text of open files that have not been saved
// yet) and reports the errors (textDocument/publishDiagnostics). The structure is meant to grow: hover, go to
// definition and completion are new request methods in handle, which use the checked modules of the last analysis.
package lsp

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"cgr/internal/check"
)

// Server is one session with an editor.
// analysisMu: one analysis at a time in the whole process (the checker uses global type tables; a test can run
// several servers at once).
var analysisMu sync.Mutex

type Server struct {
	in  *bufio.Reader
	out io.Writer
	log *log.Logger

	wmu sync.Mutex // one message at a time to out

	mu        sync.Mutex           // protects the fields below
	docs      map[string]*document // the open files, by path
	timers    map[string]*time.Timer
	published map[string]map[string]bool // per analysed file: the files that got diagnostics from it
	cache     map[string]*analysis       // per open file: the names of the last analysis, and the text it was of
	shutdown  bool
}

type document struct {
	path    string
	text    string
	version int
}

// Delay between the last change and checking (typing goes on, so we wait a moment).
const Delay = 250 * time.Millisecond

// Run serves an editor on in and out until it says exit (or closes the connection). Messages for a log go to logw.
func Run(in io.Reader, out io.Writer, logw io.Writer) error {
	s := &Server{in: bufio.NewReader(in), out: out, log: log.New(logw, "cgr-lsp: ", log.LstdFlags),
		docs: map[string]*document{}, timers: map[string]*time.Timer{}, published: map[string]map[string]bool{}, cache: map[string]*analysis{}}
	for {
		msg, err := s.read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if s.handle(msg) {
			return nil
		}
	}
}

// ---------- JSON-RPC ----------

type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  any              `json:"result,omitempty"`
	Error   *rpcError        `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

// read reads one message: headers ("Content-Length: n"), an empty line, n bytes of JSON.
func (s *Server) read() (*message, error) {
	n := -1
	for {
		line, err := s.in.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if k, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(strings.TrimSpace(k), "Content-Length") {
			if n, err = strconv.Atoi(strings.TrimSpace(v)); err != nil {
				return nil, fmt.Errorf("invalid Content-Length %q", v)
			}
		}
	}
	if n < 0 {
		return nil, fmt.Errorf("message without Content-Length")
	}
	body := make([]byte, n)
	if _, err := io.ReadFull(s.in, body); err != nil {
		return nil, err
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, fmt.Errorf("invalid JSON: %v", err)
	}
	return &m, nil
}

func (s *Server) write(m *message) {
	m.JSONRPC = "2.0"
	b, err := json.Marshal(m)
	if err != nil {
		s.log.Printf("cannot encode a message: %v", err)
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	fmt.Fprintf(s.out, "Content-Length: %d\r\n\r\n%s", len(b), b)
}

func (s *Server) reply(id *json.RawMessage, result any) {
	if result == nil {
		result = json.RawMessage("null")
	}
	s.write(&message{ID: id, Result: result})
}

func (s *Server) replyError(id *json.RawMessage, code int, msg string) {
	s.write(&message{ID: id, Error: &rpcError{Code: code, Message: msg}})
}

func (s *Server) notify(method string, params any) {
	b, _ := json.Marshal(params)
	s.write(&message{Method: method, Params: b})
}

// ---------- methods ----------

type textDocumentItem struct {
	URI     string `json:"uri"`
	Version int    `json:"version"`
	Text    string `json:"text"`
}

type docParams struct {
	TextDocument   textDocumentItem `json:"textDocument"`
	ContentChanges []struct {
		Text string `json:"text"`
	} `json:"contentChanges"`
	Text *string `json:"text"`
}

// handle handles one message; true means: stop (exit).
func (s *Server) handle(m *message) (stop bool) {
	defer func() {
		if r := recover(); r != nil { // an error in the server must not stop the editor's session
			s.log.Printf("internal error in %s: %v\n%s", m.Method, r, debug.Stack())
			if m.ID != nil {
				s.replyError(m.ID, -32603, fmt.Sprint(r))
			}
		}
	}()
	switch m.Method {
	case "initialize":
		s.reply(m.ID, map[string]any{
			"capabilities": map[string]any{
				// 1: the editor sends the whole text at every change (a file is small; simple and robust)
				"textDocumentSync":           map[string]any{"openClose": true, "change": 1, "save": map[string]any{"includeText": false}},
				"hoverProvider":              true,
				"definitionProvider":         true,
				"referencesProvider":         true,
				"documentHighlightProvider":  true,
				"renameProvider":             map[string]any{"prepareProvider": true},
				"completionProvider":         map[string]any{"triggerCharacters": []string{"."}},
				"documentSymbolProvider":     true,
				"documentFormattingProvider": true,
				"codeLensProvider":           map[string]any{},
			},
			"serverInfo": map[string]any{"name": "cgr", "version": "0.1"},
		})
	case "initialized", "$/setTrace", "$/cancelRequest", "workspace/didChangeConfiguration", "workspace/didChangeWatchedFiles":
	case "shutdown":
		s.mu.Lock()
		s.shutdown = true
		s.mu.Unlock()
		s.reply(m.ID, nil)
	case "exit":
		return true
	case "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didClose":
		var p docParams
		if err := json.Unmarshal(m.Params, &p); err != nil {
			s.log.Printf("%s: %v", m.Method, err)
			return false
		}
		path, err := uriToPath(p.TextDocument.URI)
		if err != nil {
			s.log.Printf("%s: %v", m.Method, err)
			return false
		}
		s.mu.Lock()
		switch m.Method {
		case "textDocument/didOpen":
			s.docs[path] = &document{path: path, text: p.TextDocument.Text, version: p.TextDocument.Version}
		case "textDocument/didChange":
			if d := s.docs[path]; d != nil && len(p.ContentChanges) > 0 {
				d.text = p.ContentChanges[len(p.ContentChanges)-1].Text
				d.version = p.TextDocument.Version
			}
		case "textDocument/didClose":
			delete(s.docs, path)
		}
		s.mu.Unlock()
		if m.Method == "textDocument/didClose" {
			s.clear(path)
			return false
		}
		delay := Delay
		if m.Method != "textDocument/didChange" {
			delay = 0
		}
		s.schedule(path, delay)
	case "textDocument/hover", "textDocument/definition", "textDocument/references", "textDocument/documentHighlight",
		"textDocument/prepareRename", "textDocument/rename", "textDocument/completion", "textDocument/documentSymbol":
		result, err := s.feature(m.Method, m.Params)
		if err != nil {
			s.replyError(m.ID, -32602, err.Error())
		} else {
			s.reply(m.ID, result)
		}
	case "textDocument/formatting", "textDocument/codeLens":
		result, err := s.document(m.Method, m.Params)
		if err != nil {
			s.replyError(m.ID, -32602, err.Error())
		} else {
			s.reply(m.ID, result)
		}
	default:
		if m.ID != nil { // a request we do not know (yet)
			s.replyError(m.ID, -32601, "method not supported: "+m.Method)
		}
	}
	return false
}

// schedule checks the file at path after delay (a new change in the meantime starts the delay again).
func (s *Server) schedule(path string, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.timers[path]; t != nil {
		t.Stop()
	}
	s.timers[path] = time.AfterFunc(delay, func() { s.check(path) })
}

// check analyses the file at path (in its program, see analyze) and publishes the diagnostics of every file involved.
func (s *Server) check(path string) {
	s.mu.Lock()
	if s.docs[path] == nil || s.shutdown {
		s.mu.Unlock()
		return
	}
	overlay := map[string][]byte{}
	for p, d := range s.docs {
		overlay[p] = []byte(d.text)
	}
	s.mu.Unlock()

	analysisMu.Lock()
	info := &check.Info{}
	diags := analyze(path, overlay, info)
	analysisMu.Unlock()
	s.mu.Lock()
	if d := s.docs[path]; d != nil && string(overlay[path]) == d.text {
		s.cache[path] = &analysis{text: d.text, info: info}
	}
	s.mu.Unlock()

	s.mu.Lock()
	old := s.published[path]
	s.published[path] = map[string]bool{}
	for f := range diags {
		s.published[path][f] = true
	}
	s.mu.Unlock()
	for f, ds := range diags {
		s.publish(f, ds)
	}
	for f := range old { // fixed meanwhile
		if _, ok := diags[f]; !ok {
			s.publish(f, nil)
		}
	}
	if _, ok := diags[path]; !ok {
		s.publish(path, nil)
	}
}

// clear removes the diagnostics that came from the analysis of path (when the file is closed).
func (s *Server) clear(path string) {
	s.mu.Lock()
	old := s.published[path]
	delete(s.published, path)
	if t := s.timers[path]; t != nil {
		t.Stop()
		delete(s.timers, path)
	}
	s.mu.Unlock()
	for f := range old {
		s.publish(f, nil)
	}
	s.publish(path, nil)
}

func (s *Server) publish(path string, ds []Diagnostic) {
	if ds == nil {
		ds = []Diagnostic{}
	}
	s.notify("textDocument/publishDiagnostics", map[string]any{"uri": pathToURI(path), "diagnostics": ds})
}

// ---------- URIs ----------

func uriToPath(uri string) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", fmt.Errorf("only file: URIs are supported, not %q", uri)
	}
	p := u.Path
	if len(p) >= 3 && p[0] == '/' && p[2] == ':' { // /c:/dir on Windows
		p = p[1:]
	}
	return filepath.Clean(filepath.FromSlash(p)), nil
}

func pathToURI(path string) string {
	p := filepath.ToSlash(path)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	return (&url.URL{Scheme: "file", Path: p}).String()
}

// readFile is the text of a file: the open version, or the one on disk.
func readFile(path string, overlay map[string][]byte) []byte {
	if b, ok := overlay[path]; ok {
		return b
	}
	b, _ := os.ReadFile(path)
	return b
}
