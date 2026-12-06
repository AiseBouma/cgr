package main

// The frontend of an app with its own tools (Vite, ...): app.json "frontend" says how to install, build and serve it.
// cgrc app dev starts its dev server and runs the app with CGR_DEV_SERVER, so the runtime gets the pages from it
// (webview.cgr asks it for every asset; the page keeps the address of the app); cgrc app build builds it first.

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

// frontendConfig is the "frontend" section of app.json.
type frontendConfig struct {
	Dir       string `json:"dir"`       // the frontend project (package.json); default "frontend"
	Install   string `json:"install"`   // run in Dir when it has no node_modules: "npm install"
	Dev       string `json:"dev"`       // the dev server: "npm run dev"
	DevServer string `json:"devServer"` // its address: "auto" (read from its output) or "http://localhost:5173"
	Build     string `json:"build"`     // the release build of the frontend: "npm run build"
	Dist      string `json:"dist"`      // where that build goes (what main.cgr embeds): "frontend/dist"
	Bindings  string `json:"bindings"`  // where bindings.js and bindings.d.ts go; default Dir
}

func (f *frontendConfig) defaults() {
	if f.Dir == "" {
		f.Dir = "frontend"
	}
	if f.Bindings == "" {
		f.Bindings = f.Dir
	}
	if f.DevServer == "" {
		f.DevServer = "auto"
	}
}

// shellCommand runs line with the shell of the system (sh -c, cmd /C) in dir.
func shellCommand(line, dir string) *exec.Cmd {
	var c *exec.Cmd
	if runtime.GOOS == "windows" {
		c = exec.Command("cmd", "/C", line)
	} else {
		c = exec.Command("sh", "-c", line)
	}
	c.Dir = dir
	return c
}

// runFrontend runs a command of the frontend (install, build) with its output shown; what says what it is.
func runFrontend(what, line, dir string) error {
	fmt.Printf("cgrc app: %s: %s (in %s)\n", what, line, dir)
	c := shellCommand(line, dir)
	c.Stdout, c.Stderr = os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		return fmt.Errorf("%s (%s) failed: %v", what, line, err)
	}
	return nil
}

// installFrontend runs the install command when the frontend has no node_modules yet.
func installFrontend(project string, f frontendConfig) error {
	if f.Install == "" {
		return nil
	}
	dir := filepath.Join(project, f.Dir)
	if _, err := os.Stat(filepath.Join(dir, "node_modules")); err == nil {
		return nil
	}
	return runFrontend("installing the frontend", f.Install, dir)
}

// ensureDist makes sure that the directory main.cgr embeds exists and has a file, so the program compiles before
// the frontend has ever been built (cgrc app dev serves the frontend from its dev server anyway).
func ensureDist(project string, f frontendConfig) {
	if f.Dist == "" {
		return
	}
	dist := filepath.Join(project, f.Dist)
	entries, err := os.ReadDir(dist)
	if err == nil && len(entries) > 0 {
		return
	}
	os.MkdirAll(dist, 0o755)
	os.WriteFile(filepath.Join(dist, "index.html"), []byte("<!DOCTYPE html>\n<title>not built</title>\n"+
		"<p>The frontend has not been built yet: <code>cgrc app build</code> builds it, <code>cgrc app dev</code> serves it.</p>\n"+
		"<!-- This directory is made by the build of the frontend: edit the files of the frontend itself, not these. -->\n"), 0o644)
}

var (
	ansiCodes = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]`)
	localURL  = regexp.MustCompile(`https?://(localhost|127\.0\.0\.1|\[::1\]|0\.0\.0\.0)(:[0-9]+)?/?`)
)

// devServer is a running dev server of the frontend.
type devServer struct {
	cmd  *exec.Cmd
	addr string // host:port to connect to
	done chan struct{}
}

// startDevServer starts the dev command, shows its output (as [frontend] ...), and waits until its server answers.
func startDevServer(project string, f frontendConfig) (*devServer, error) {
	dir := filepath.Join(project, f.Dir)
	fmt.Printf("cgrc app dev: starting the frontend: %s (in %s)\n", f.Dev, dir)
	c := shellCommand(f.Dev, dir)
	c.Env = append(os.Environ(), "BROWSER=none", "FORCE_COLOR=0", "NO_COLOR=1")
	newGroup(c)
	out, err := c.StdoutPipe()
	if err != nil {
		return nil, err
	}
	c.Stderr = c.Stdout
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("the dev server (%s): %v", f.Dev, err)
	}
	s := &devServer{cmd: c, done: make(chan struct{})}
	found := make(chan string, 1)
	go func() {
		rd := bufio.NewReader(out)
		for {
			line, err := rd.ReadString('\n')
			if line != "" {
				plain := ansiCodes.ReplaceAllString(strings.TrimRight(line, "\r\n"), "")
				fmt.Println("[frontend] " + plain)
				if m := localURL.FindString(plain); m != "" {
					select {
					case found <- m:
					default:
					}
				}
			}
			if err != nil {
				if err != io.EOF {
					fmt.Fprintln(os.Stderr, "[frontend]", err)
				}
				break
			}
		}
		c.Wait()
		close(s.done)
	}()
	address := f.DevServer
	if address == "auto" {
		select {
		case address = <-found:
		case <-s.done:
			return nil, fmt.Errorf("the dev server (%s) ended", f.Dev)
		case <-time.After(90 * time.Second):
			s.stop()
			return nil, fmt.Errorf("the dev server (%s) did not say its address within 90 s (set frontend.devServer in app.json)", f.Dev)
		}
	}
	u, err := url.Parse(address)
	if err != nil || u.Host == "" {
		s.stop()
		return nil, fmt.Errorf("frontend.devServer: not an address: %q", address)
	}
	port := u.Port()
	if port == "" {
		port = map[bool]string{true: "443", false: "80"}[u.Scheme == "https"]
	}
	var candidates []string
	switch u.Hostname() {
	case "localhost", "0.0.0.0", "::":
		candidates = []string{"127.0.0.1:" + port, "[::1]:" + port} // (a dev server may listen on one of them only)
	default:
		candidates = []string{net.JoinHostPort(u.Hostname(), port)}
	}
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		for _, a := range candidates {
			if conn, err := net.DialTimeout("tcp", a, 500*time.Millisecond); err == nil {
				conn.Close()
				s.addr = a
				fmt.Printf("cgrc app dev: the frontend is served at %s\n", address)
				return s, nil
			}
		}
		select {
		case <-s.done:
			return nil, fmt.Errorf("the dev server (%s) ended", f.Dev)
		case <-time.After(200 * time.Millisecond):
		}
	}
	s.stop()
	return nil, fmt.Errorf("the dev server does not answer at %s", address)
}

// stop ends the dev server with all its processes (npm starts node, which may start more).
func (s *devServer) stop() {
	if s == nil || s.cmd.Process == nil {
		return
	}
	killGroup(s.cmd)
	select {
	case <-s.done:
	case <-time.After(5 * time.Second):
	}
}
