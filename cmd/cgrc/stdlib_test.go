package main

import (
	"bufio"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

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
