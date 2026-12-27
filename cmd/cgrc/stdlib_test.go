package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The http Client against Go's net/http: redirects (with the method rules), cookies, credentials not sent to another
// host, and streamed (chunked) bodies read line by line as they come.
func TestHTTPClient(t *testing.T) {
	other := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "other auth=%q cookie=%q", r.Header.Get("Authorization"), r.Header.Get("Cookie"))
	})}
	ol, _ := net.Listen("tcp", "127.0.0.1:0")
	go other.Serve(ol)
	defer other.Close()
	mux := http.NewServeMux()
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "abc", Path: "/", Expires: time.Now().Add(time.Hour)})
		http.SetCookie(w, &http.Cookie{Name: "theme", Value: "dark"})
		http.Redirect(w, r, "/home", http.StatusFound)
	})
	mux.HandleFunc("/home", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s home cookie=%q body=%q", r.Method, r.Header.Get("Cookie"), readBody(r))
	})
	mux.HandleFunc("/keep", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "home", http.StatusTemporaryRedirect)
	})
	mux.HandleFunc("/logout", func(w http.ResponseWriter, r *http.Request) {
		http.SetCookie(w, &http.Cookie{Name: "theme", MaxAge: -1})
		w.Write([]byte("bye"))
	})
	mux.HandleFunc("/away", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://"+ol.Addr().String()+"/", http.StatusFound)
	})
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/loop", http.StatusFound)
	})
	mux.HandleFunc("/events", func(w http.ResponseWriter, r *http.Request) {
		for i := 1; i <= 3; i++ {
			fmt.Fprintf(w, "data: %d\n", i)
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
		w.Write([]byte("last line without end"))
	})
	srv := http.Server{Handler: mux}
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	go srv.Serve(l)
	defer srv.Close()
	base := "http://" + l.Addr().String()
	src := `func show(r Result<http.Response, string>) {
	switch r {
	case Ok(resp):
		println(resp.status, resp.body, strings.replace(resp.url, "` + base + `", ""))
	case Err(e):
		println("ERR", e)
	}
}

func main() {
	c := http.newClient()
	c.headers["authorization"] = "Bearer t"
	show(c.post("` + base + `/login", "text/plain", "user=ann"))
	println(c.cookie("` + base + `", "sid"), c.cookie("` + base + `", "theme"))
	show(c.send("PUT", "` + base + `/keep", map<string, string>{}, "kept"))
	show(c.get("` + base + `/logout"))
	println(c.cookie("` + base + `", "theme"))
	show(c.get("` + base + `/away"))
	r := c.get("` + base + `/loop").or(http.Response{})
	println(r.status)
	c.redirects = 0
	show(c.get("` + base + `/login"))
	s := http.stream("GET", "` + base + `/events", map<string, string>{}, "", 5000) else e {
		panic(e)
	}
	println(s.status, s.header("transfer-encoding"))
	for {
		line := s.readLine() else {
			break
		}
		println("line:", line)
	}
	println(s.error())
	s2 := c.stream("GET", "` + base + `/events", map<string, string>{}, "") else e {
		panic(e)
	}
	println(s2.readAll())
}
`
	got := runProgram(t, src, "")
	want := "200 GET home cookie=\"sid=abc; theme=dark\" body=\"\" /home\n" +
		"Some(abc) Some(dark)\n" +
		"200 PUT home cookie=\"sid=abc; theme=dark\" body=\"kept\" /home\n" +
		"200 bye /logout\n" +
		"None\n" +
		"200 other auth=\"\" cookie=\"\" http://" + ol.Addr().String() + "/\n" +
		"302\n" +
		"302 <a href=\"/home\">Found</a>.\n\n /login\n" +
		"200 Some(chunked)\nline: data: 1\nline: data: 2\nline: data: 3\nline: last line without end\nNone\n" +
		"Ok(data: 1\ndata: 2\ndata: 3\nlast line without end)\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func readBody(r *http.Request) string {
	b := make([]byte, 100)
	n, _ := r.Body.Read(b)
	return string(b[:n])
}

// WebSockets: a cgr server with a cgr client (text, binary, a large message, ping, close), and the same server with a
// client in Go that writes the frames by hand (the handshake of RFC 6455 and masking).
func TestWebSocket(t *testing.T) {
	dir := t.TempDir()
	portFile := filepath.ToSlash(filepath.Join(dir, "port"))
	server := `type Echo struct {
	n int
}

func (e Echo) handle(r http.Request) http.Response {
	if r.path != "/ws" {
		if r.isUpgrade() {
			return http.reply(200, "plain upgrade")
		}
		return http.reply(200, "plain")
	}
	ws := http.upgrade(r) else err {
		return http.reply(400, err)
	}
	run echo(ws)
	return http.reply(200, "")
}

func echo(ws http.WebSocket) {
	for {
		m := ws.receive() else {
			break
		}
		if m.text() == "bye" {
			ws.close()
			return
		}
		if m.binary {
			ws.sendBytes(m.data)
		} else {
			ws.send("echo " + m.text())
		}
	}
}
`
	client := `func main() {
	l := net.listen("127.0.0.1:0") else e {
		panic(e)
	}
	stopped := make(chan bool)
	run serve(l, stopped)
	base := "127.0.0.1:" + strings.itoa(l.port())
	os.writeFile("` + portFile + `", base) else e {
		panic(e)
	}
	println(http.get("http://" + base + "/").or(http.Response{}).body)
	ws := http.websocket("ws://" + base + "/ws") else e {
		panic(e)
	}
	ws.send("hi")
	println(ws.receive())
	ws.sendBytes([]byte{0, 1, 255})
	m := ws.receive().or(http.Message{})
	println(m.binary, hash.hex(m.data))
	ws.send(strings.repeat("ab", 40000))
	println(ws.receive().or(http.Message{}).data.len())
	ws.ping()
	ws.send("bye")
	println(ws.receive(), ws.error(), ws.isOpen())
	println(strings.replace(http.websocket("ws://" + base + "/plain").err().or(""), base, "ADDR"))
	if os.args().len() > 1 { // (a client in Go connects meanwhile)
		time.sleep(strings.atoi(os.args()[1]).or(0) * time.MILLISECOND)
	}
	l.close()
	<-stopped
	time.sleep(50 * time.MILLISECOND)
}

func serve(l net.Listener, stopped chan bool) {
	http.serveOn(l, Echo{})
	stopped <- true
}
`
	got := runProgram(t, server+client, "")
	want := "plain\nSome({false [101 99 104 111 32 104 105]})\ntrue 0001ff\n80005\nNone None false\n" +
		"websocket: ADDR answered 200 OK, not 101\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	// a client in Go against the server, kept alive for 3 seconds
	path := filepath.Join(dir, "srv.cgr")
	os.WriteFile(path, []byte(server+client), 0o644)
	os.Remove(filepath.Join(dir, "port"))
	exe := buildFile(t, path)
	cmd := exec.Command(exe, "3000")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer cmd.Wait()
	var addr []byte
	for i := 0; i < 100 && len(addr) == 0; i++ {
		time.Sleep(20 * time.Millisecond)
		addr, _ = os.ReadFile(filepath.Join(dir, "port"))
	}
	c, err := net.Dial("tcp", string(addr))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	key := "dGhlIHNhbXBsZSBub25jZQ=="
	fmt.Fprintf(c, "GET /ws HTTP/1.1\r\nHost: x\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: %s\r\nSec-WebSocket-Version: 13\r\n\r\n", key)
	r := bufio.NewReader(c)
	var head strings.Builder
	for {
		line, err := r.ReadString('\n')
		if err != nil {
			t.Fatal(err)
		}
		head.WriteString(line)
		if line == "\r\n" {
			break
		}
	}
	sum := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if accept := base64.StdEncoding.EncodeToString(sum[:]); !strings.HasPrefix(head.String(), "HTTP/1.1 101 ") ||
		!strings.Contains(head.String(), "Sec-WebSocket-Accept: "+accept+"\r\n") || accept != "s3pPLMBiTxaQ9kYGzzhZRbK+xOo=" {
		t.Fatalf("handshake:\n%s", head.String())
	}
	// a masked text message in two frames, with a ping in between
	mask := []byte{1, 2, 3, 4}
	frame := func(first byte, payload string) []byte {
		b := []byte{first, 0x80 | byte(len(payload))}
		b = append(b, mask...)
		for i := 0; i < len(payload); i++ {
			b = append(b, payload[i]^mask[i%4])
		}
		return b
	}
	c.Write(frame(0x01, "hel"))
	c.Write(frame(0x89, "p"))
	c.Write(frame(0x80, "lo"))
	read := func() (byte, string) {
		h := make([]byte, 2)
		if _, err := ioReadFull(r, h); err != nil {
			t.Fatal(err)
		}
		n := int(h[1] & 0x7f)
		if h[1]&0x80 != 0 {
			t.Fatal("a server frame with a mask")
		}
		if n == 126 {
			e := make([]byte, 2)
			ioReadFull(r, e)
			n = int(binary.BigEndian.Uint16(e))
		}
		p := make([]byte, n)
		ioReadFull(r, p)
		return h[0], string(p)
	}
	if op, p := read(); op != 0x8a || p != "p" {
		t.Errorf("pong: %x %q", op, p)
	}
	if op, p := read(); op != 0x81 || p != "echo hello" {
		t.Errorf("echo: %x %q", op, p)
	}
	c.Write(frame(0x88, "\x03\xe8"))
	if op, p := read(); op != 0x88 || p != "\x03\xe8" {
		t.Errorf("close: %x %q", op, p)
	}
}

func ioReadFull(r *bufio.Reader, b []byte) (int, error) {
	n := 0
	for n < len(b) {
		m, err := r.Read(b[n:])
		n += m
		if err != nil {
			return n, err
		}
	}
	return n, nil
}

// The debug adapter of the VS Code extension (editors/vscode/test/debug.test.js) with this cgrc and gdb: breakpoints,
// variables as cgr values, stepping, panics, the source of the standard library, a program in a terminal.
func TestDebugAdapter(t *testing.T) {
	for _, tool := range []string{"node", "gdb", "cc"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("no " + tool)
		}
	}
	bin := filepath.Join(t.TempDir(), "cgrc")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	cmd := exec.Command("node", "test/debug.test.js", bin)
	cmd.Dir = "../../editors/vscode"
	if out, err := cmd.CombinedOutput(); err != nil || !strings.Contains(string(out), "all checks passed") {
		t.Fatalf("%v\n%s", err, out)
	}
}

// cgrc -lsp as editors start it: VS Code's language client adds --stdio, which cgrc accepts.
func TestLSPStdio(t *testing.T) {
	bin := filepath.Join(t.TempDir(), "cgrc")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	msg := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{}}`
	cmd := exec.Command(bin, "-lsp", "--stdio")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(msg), msg))
	out, _ := cmd.Output()
	if !strings.Contains(string(out), `"id":1,"result":{"capabilities"`) {
		t.Errorf("no answer to initialize: %q", out)
	}
}

// cgrc app dev does not rebuild an app for a change in a subfolder that is an app of its own (a project made with the
// GUI designer inside the designer's folder), but does for its own .cgr files.
func TestDevScanSkipsOtherApps(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	os.MkdirAll(filepath.Join(dir, "myapp", "gui"), 0o755)
	os.WriteFile(filepath.Join(dir, "main.cgr"), []byte("func main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "lib", "x.cgr"), []byte("func f() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "myapp", "app.json"), []byte(`{"name": "myapp"}`), 0o644)
	before, _ := devScan(dir, filepath.Join(dir, "frontend"))
	os.WriteFile(filepath.Join(dir, "myapp", "main.cgr"), []byte("func main() {}\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "myapp", "gui", "gui.cgr"), []byte("// generated\n"), 0o644)
	if after, _ := devScan(dir, filepath.Join(dir, "frontend")); after != before {
		t.Errorf("a change in another app counts as a change:\n%s\n---\n%s", before, after)
	}
	os.WriteFile(filepath.Join(dir, "lib", "x.cgr"), []byte("func f() { println(1) }\n"), 0o644)
	if after, _ := devScan(dir, filepath.Join(dir, "frontend")); after == before {
		t.Errorf("a change in the app's own module is not seen")
	}
}
