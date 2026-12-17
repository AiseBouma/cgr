package main

import (
	"bufio"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ed25519"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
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

// os.tempDir, makeTempDir, copy and removeAll; t.tempDir in cgrc test (a folder per call, removed afterwards).
func TestTempDirs(t *testing.T) {
	src := `func main() {
	tmp := os.tempDir()
	println(tmp != "", !strings.hasSuffix(tmp, "/"), !strings.contains(tmp, "\\"))
	d := os.makeTempDir("cgrx-") else e {
		panic(e)
	}
	println(strings.hasPrefix(path.base(d), "cgrx-"), os.isDir(d))
	os.mkdirAll(d + "/a/b/c") else e {
		panic(e)
	}
	os.writeFile(d + "/a/b/c/f.txt", "deep") else e {
		panic(e)
	}
	os.writeFile(d + "/a/g.txt", "top") else e {
		panic(e)
	}
	os.copy(d + "/a/g.txt", d + "/h.txt") else e {
		panic(e)
	}
	println(os.readFile(d + "/h.txt"))
	println(os.copy(d + "/nope", d + "/x").isErr())
	os.removeAll(d) else e {
		panic(e)
	}
	println(os.exists(d), os.removeAll(d))
}
`
	if got, want := runProgram(t, src, ""), "true true true\ntrue true\nOk(top)\ntrue\nfalse Ok(true)\n"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}

	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "a_test.cgr"), []byte(`func testDirs(t testing.T) {
	a := t.tempDir()
	b := t.tempDir()
	if a == b || !os.isDir(a) || !os.isDir(b) {
		t.errorf("%s %s", a, b)
	}
	os.writeFile(a + "/x.txt", "x") else e {
		t.fatal(e)
	}
	os.writeFile("`+filepath.ToSlash(dir)+`/seen.txt", a) else e {
		t.fatal(e)
	}
}
`), 0o644)
	var status int
	out := captureStdout(t, func() { status = testMain([]string{dir}) })
	if status != 0 || !strings.Contains(out, "ok ") {
		t.Fatalf("status %d:\n%s", status, out)
	}
	seen, _ := os.ReadFile(filepath.Join(dir, "seen.txt"))
	if len(seen) == 0 {
		t.Fatal("the test wrote no folder name")
	}
	if _, err := os.Stat(string(seen)); !os.IsNotExist(err) {
		t.Errorf("the folder of t.tempDir is still there: %s (%v)", seen, err)
	}
}

func TestFlag(t *testing.T) {
	src := `func defs() []flag.Flag {
	return []flag.Flag{
		flag.integer("port", 8080, "the port to listen on"),
		flag.str("name", "world", "who to greet"),
		flag.boolean("v", false, "verbose output"),
		flag.number("ratio", 0.5, "a fraction"),
	}
}

func parseArgs(args []string) {
	switch flag.parse(args, defs()) {
	case Ok(f):
		println(f.integer("port"), f.str("name"), f.boolean("v"), f.number("ratio"), f.isSet("port"), f.args())
	case Err(e):
		println("ERR " + e)
	}
}

func main() {
	parseArgs([]string{})
	parseArgs([]string{"-port", "9000", "--name=Ann", "-v", "rest", "-x"})
	parseArgs([]string{"-v=false", "-ratio", "2.25", "--", "-port"})
	parseArgs([]string{"-port", "abc"})
	parseArgs([]string{"-nope"})
	parseArgs([]string{"-name"})
	parseArgs([]string{"-h"})
}
`
	usage := "Usage of p:\n  -port int\n    \tthe port to listen on (default 8080)\n  -name string\n    \twho to greet (default \"world\")\n  -v\tverbose output\n  -ratio float\n    \ta fraction (default 0.5)\n"
	got := runProgram(t, src, "")
	for _, want := range []string{
		"8080 world false 0.5 false []\n",
		"9000 Ann true 0.5 true [rest -x]\n",
		"8080 world false 2.25 false [-port]\n",
		"ERR invalid value \"abc\" for -port",
		"ERR flag provided but not defined: -nope",
		"ERR flag needs an argument: -name",
		usage,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q in:\n%s", want, got)
		}
	}
}

func TestLogging(t *testing.T) {
	file := filepath.ToSlash(filepath.Join(t.TempDir(), "app.log"))
	src := `func main() {
	os.remove("` + file + `")
	logging.toFile("` + file + `") else e {
		panic(e)
	}
	println(logging.level(), logging.enabled("debug"))
	logging.debug("hidden")
	logging.info("started on port " + strings.itoa(8080))
	logging.warn("disk almost full")
	println(logging.setLevel("debug"), logging.setLevel("loud"))
	logging.debug("now visible")
	logging.setLevel("error")
	logging.warn("hidden too")
	logging.error("failed")
	logging.toStderr()
	for _, line := range strings.split(strings.trimRight(os.readFile("` + file + `").or("")), "\n") {
		ok := regexp.mustCompile("^\\d{4}-\\d\\d-\\d\\d \\d\\d:\\d\\d:\\d\\d\\.\\d{3} ").matches(line)
		println(ok, line[24..])
	}
}
`
	got := runProgram(t, src, "")
	want := "info false\nOk(true) Err(logging: the level is debug, info, warn, error or off, not \"loud\")\n" +
		"true INFO  started on port 8080\ntrue WARN  disk almost full\ntrue DEBUG now visible\ntrue ERROR failed\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestWatch(t *testing.T) {
	dir := filepath.ToSlash(t.TempDir())
	src := `func main() {
	os.writeFile("` + dir + `/a.txt", "1") else e {
		panic(e)
	}
	w := watch.paths([]string{"` + dir + `"}, 20)
	time.sleep(80 * time.MILLISECOND)
	os.writeFile("` + dir + `/b.txt", "new") else e {
		panic(e)
	}
	println(w.next())
	time.sleep(30 * time.MILLISECOND)
	os.writeFile("` + dir + `/a.txt", "changed, longer") else e {
		panic(e)
	}
	println(w.next())
	os.remove("` + dir + `/b.txt") else e {
		panic(e)
	}
	println(w.next())
	os.mkdirAll("` + dir + `/.hidden") else e {
		panic(e)
	}
	os.writeFile("` + dir + `/.hidden/x", "x") else e {
		panic(e)
	}
	time.sleep(100 * time.MILLISECOND)
	w.stop()
	println(w.next())
}
`
	got := runProgram(t, src, "")
	want := "Some({created " + dir + "/b.txt})\nSome({changed " + dir + "/a.txt})\nSome({removed " + dir + "/b.txt})\nNone\n"
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestTemplate(t *testing.T) {
	src := `type Item struct {
	name  string
	price float
}

type Order struct {
	customer string
	items    []Item
	paid     bool
	tags     []string
	note     Option<string>
}

func show(text string, data json.Value) {
	switch template.render(text, data) {
	case Ok(s):
		println("[" + s + "]")
	case Err(e):
		println("ERR " + e)
	}
}

func main() {
	o := Order{customer: "Ann <a@b>", items: []Item{Item{name: "tea", price: 2.5}, Item{name: "cake", price: 3.0}}, tags: []string{"x", "y"}}
	d := json.toValue(o)
	show("Hello {{.customer}}!", d)
	show("{{range .items}}{{$index}}:{{.name | upper}}={{.price}} {{else}}none{{end}}", d)
	show("{{if .paid}}paid{{else if .items}}{{len .items}} open{{else}}empty{{end}}", d)
	show("{{with .note}}note {{.}}{{else}}no note{{end}} {{join .tags \", \"}} {{json .tags}}", d)
	show("{{define \"row\"}}<{{.name}}>{{end}}{{range .items}}{{template \"row\" .}}{{end}} {{$.customer}}", d)
	show("a  {{- \" b \" -}}  c {{/* note */}}{{eq .customer \"x\"}} {{or .note \"-\"}} {{not .paid}} {{.items.1.name}} [{{.missing}}]", d)
	show("{{range .}}{{$key}}={{.}};{{end}}", json.parse("{\"b\":2,\"a\":1}").or(json.null()))
	show("line 1\n{{range .items}}\n  {{.name}}\n{{end}}", d)
	h := template.parseHTML("<b>{{.customer}}</b> {{raw \"<i>\"}}") else err {
		println(err)
		return
	}
	println(h.render(d))
	show("x\n{{if .x}}", d)
	show("{{end}}", d)
	show("{{frob .x}}", d)
	show("{{template \"nope\"}}", d)
	show("{{len}}", d)
	show("{{\"open}}", d)
}
`
	got := runProgram(t, src, "")
	want := `[Hello Ann <a@b>!]
[0:TEA=2.5 1:CAKE=3 ]
[2 open]
[no note x, y ["x","y"]]
[<tea><cake> Ann <a@b>]
[a b c false - true cake []]
[a=1;b=2;]
[line 1

  tea

  cake
]
Ok(<b>Ann &lt;a@b&gt;</b> <i>)
ERR template: line 2: {{end}} is missing
ERR template: line 1: {{end}} without {{if}}, {{range}} or {{with}}
ERR template: line 1: unknown function "frob" (there are len, upper, lower, json, eq, ne, not, and, or, join, raw; a field is .name)
ERR template: line 1: no template "nope" ({{define "nope"}})
ERR template: line 1: len takes 1 argument(s), not 0
ERR template: line 1: a string without its closing quote
`
	if got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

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

// crypto against Go: Go opens what seal made and verifies what sign made; cgr opens and verifies what Go made; the
// scrypt test vector of RFC 7914.
func TestCrypto(t *testing.T) {
	key := []byte("0123456789abcdef0123456789abcdef")
	block, _ := aes.NewCipher(key)
	gcm, _ := cipher.NewGCM(block)
	nonce := []byte("twelve bytes")
	goSealed := append(append([]byte{}, nonce...), gcm.Seal(nil, nonce, []byte("from go"), []byte("ad"))...)
	seed := make([]byte, 32)
	for i := range seed {
		seed[i] = byte(i * 7)
	}
	priv := ed25519.NewKeyFromSeed(seed)
	goSig := ed25519.Sign(priv, []byte("signed by go"))
	vector := "fdbabe1c9d3472007856e7190d01e9fe7c6ad7cbc8237830e77376634b3731622eaf30d92e22a3886ff109279d9830dac727afb94a83ee6d8360cbdfa2cc0640"
	vb, _ := hex.DecodeString(vector)
	sealedFile := filepath.ToSlash(filepath.Join(t.TempDir(), "sealed"))
	stored := "$scrypt$10$8$16$" + base64.RawURLEncoding.EncodeToString([]byte("NaCl")) + "$" + base64.RawURLEncoding.EncodeToString(vb)
	src := `func bytes(s string) []byte {
	return hash.fromHex(s).or([]byte{})
}

func main() {
	key := []byte("0123456789abcdef0123456789abcdef")
	sealed := crypto.sealWith(key, []byte("from cgr"), []byte("ad")) else e {
		panic(e)
	}
	os.writeFile("` + sealedFile + `", hash.hex(sealed)) else e {
		panic(e)
	}
	println(string(crypto.openWith(key, bytes("` + hex.EncodeToString(goSealed) + `"), []byte("ad")).or([]byte("ERR"))))
	println(crypto.openWith(key, bytes("` + hex.EncodeToString(goSealed) + `"), []byte("ae")).isErr())
	k := crypto.keyFromSeed(bytes("` + hex.EncodeToString(seed) + `")) else e {
		panic(e)
	}
	println(hash.hex(k.public))
	println(hash.hex(crypto.sign(k.secret, []byte("signed by cgr")).or([]byte{})))
	println(crypto.verify(k.public, []byte("signed by go"), bytes("` + hex.EncodeToString(goSig) + `")),
		crypto.verify(k.public, []byte("signed by Go"), bytes("` + hex.EncodeToString(goSig) + `")))
	println(crypto.checkPassword("password", "` + stored + `"), crypto.checkPassword("passwore", "` + stored + `"))
	h := crypto.hashPassword("pw").or("")
	println(crypto.checkPassword("pw", h), crypto.checkPassword("pw ", h), crypto.equal([]byte("ab"), []byte("ab")),
		crypto.equal([]byte("ab"), []byte("abc")))
	println(crypto.open(crypto.newKey(), sealed).isErr(), crypto.open(key, []byte("short")), crypto.sign([]byte("k"), []byte{}))
}
`
	got := append([]string{""}, strings.Split(runProgram(t, src, ""), "\n")...)
	sealedHex, _ := os.ReadFile(sealedFile)
	got[0] = string(sealedHex)
	if len(got) < 9 {
		t.Fatalf("output:\n%s", strings.Join(got, "\n"))
	}
	sealed, _ := hex.DecodeString(strings.ToLower(got[0]))
	if len(sealed) < 28 {
		t.Fatalf("sealed: %q", got[0])
	}
	plain, err := gcm.Open(nil, sealed[:12], sealed[12:], []byte("ad"))
	if err != nil || string(plain) != "from cgr" {
		t.Errorf("Go cannot open what cgr sealed: %v %q", err, plain)
	}
	pub := priv.Public().(ed25519.PublicKey)
	sig, _ := hex.DecodeString(strings.ToLower(got[4])) // (Ed25519 signatures are deterministic)
	if !strings.EqualFold(got[3], hex.EncodeToString(pub)) || !ed25519.Verify(pub, []byte("signed by cgr"), sig) {
		t.Errorf("Ed25519: public %s (want %x), signature %s", got[3], pub, got[4])
	}
	want := []string{"from go", "true", "true false", "true false", "true false true false",
		"true Err(crypto.open: too short to be sealed data) Err(crypto.sign: the key must be 32 bytes, not 1)"}
	if g := []string{got[1], got[2], got[5], got[6], got[7], got[8]}; strings.Join(g, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s\nwant:\n%s", strings.Join(g, "\n"), strings.Join(want, "\n"))
	}
}

// x.copy() (shallow) and x.clone() (deep, with shared objects and cycles kept) on structs, enums, arrays, maps, Option
// and Result; a method or field of its own named copy wins; what cannot be copied gives an error.
func TestCopyClone(t *testing.T) {
	src := `type Node struct {
	name string
	kids []Node
	next Option<Node>
}

type Shape enum {
	Circle(r float)
	Rect(w float, h float)
}

type Point struct {
	x    int
	tags []string
	n    Node
}

func main() {
	a := Point{x: 1, tags: []string{"a"}, n: Node{name: "n"}}
	b := a.copy()
	b.x = 2
	b.tags.append("b")
	b.n.name = "changed"
	println(a.x, a.tags, a.n.name)          // 1 [a b] changed: shallow
	c := a.clone()
	c.tags.append("c")
	c.n.name = "deep"
	println(a.tags, a.n.name, c.tags, c.n.name)

	// cycles and sharing
	x := Node{name: "x"}
	y := Node{name: "y", next: Some(x)}
	x.next = Some(y)
	shared := Node{name: "s"}
	x.kids = []Node{shared, shared}
	x2 := x.clone()
	switch x2.next {
	case Some(y2):
		println(y2.name, sameObject(y2.next.or(Node{}), x2), sameObject(y2, y))
	case None:
	}
	println(sameObject(x2.kids[0], x2.kids[1]), sameObject(x2.kids[0], shared), x2.kids[0] == shared)

	m := map<string, []int>{"a": []int{1}}
	m2 := m.copy()
	m2["b"] = []int{2}
	m2["a"].append(9)
	println(m.len(), m2.len(), m["a"])
	m3 := m.clone()
	m3["a"].append(7)
	println(m["a"], m3["a"])

	arr := []Node{Node{name: "p"}}
	arr2 := arr.copy()
	arr2.append(Node{name: "q"})
	arr3 := arr.clone()
	arr3[0].name = "r"
	println(arr.len(), arr2.len(), arr[0].name, sameObject(arr2[0], arr[0]), arr3[0].name)

	s := Shape.Circle(2.0)
	s2 := s.clone()
	println(s2)
	o := Some(a)
	o2 := o.clone()
	println(sameObject(o2.or(Point{}), a), o2.or(Point{}) == a)
	var r Result<Point, string> = Ok(a)
	println(r.clone().isOk())
	n := 5
	println(n.clone(), "abc".clone())
}
`
	want := `1 [a b] changed
[a b] changed [a b c] deep
y true false
true false true
1 2 [1 9]
[1 9] [1 9 7]
1 2 p true r
Circle(2)
false true
true
5 abc
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	own := "type P struct {\n\tx int\n}\n\nfunc (p P) copy() int {\n\treturn 42\n}\n\nfunc main() {\n\tp := P{x: 1}\n\tprintln(p.copy(), p.clone().x)\n}\n"
	if got := runProgram(t, own, ""); got != "42 1\n" {
		t.Errorf("own copy method: %q", got)
	}
	for _, c := range []struct{ src, want string }{
		{"type P struct { c chan int }\nfunc main() { p := P{c: make(chan int)}\nprintln(p.clone().c.len()) }", "P cannot be cloned: field 'c' of P: chan int belongs to one worker"},
		{"func main() { x := 1\nprintln(x.copy()) }", "int is a value, not a reference"},
		{"func main() { println(\"a\".copy()) }", "a string is immutable"},
		{"func main() { o := Some(1)\nprintln(o.copy()) }", "use clone() for a copy of what it holds"},
		{"func main() { a := []int{1}\nprintln(a.copy(1)) }", "copy takes no arguments"},
	} {
		if _, err := compile([]byte(c.src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.src, err, c.want)
		}
	}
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

// fmt.printf with widths and precisions from the arguments (*) and argument indexes ([n]), against what Go prints
// (except a negative precision, which is none in cgr and %!(BADPREC) in Go); the arguments are evaluated once, in order.
func TestFmtStarIndex(t *testing.T) {
	src := `func next(n int) int {
	println("next", n)
	return n
}

func main() {
	fmt.printf("[%*d] [%-*d] [%*d]\n", 5, 42, 5, 42, -5, 42)
	fmt.printf("[%.*f] [%*.*f] [%.*f]\n", 2, 3.14159, 8, 3, 3.14159, -1, 2.5)
	fmt.printf("%[2]s %[1]s %[2]s\n", "world", "hello")
	fmt.printf("%[3]*.[2]*[1]f|\n", 12.0, 2, 6)
	fmt.printf("%d %d %[1]d %d\n", 1, 2)
	fmt.printf("%[2]d %[1]d\n", next(1), next(2))
	s := fmt.sprintf("%-*s|%v", 6, "ab", []int{1, 2})
	println(s)
	w := 4
	fmt.printf("%0*x %[2]T %[2]v\n", w, 255)
	type1 := fmt.sprintf("%*v|", 8, Some(3))
	println(type1)
	fmt.printf("plain %5.1f %s\n", 2.25, "ok")
}
`
	want := `[   42] [42   ] [42   ]
[3.14] [   3.142] [2.500000]
hello world hello
 12.00|
1 2 1 2
next 1
next 2
2 1
ab    |[1 2]
00ff int 255
 Some(3)|
plain   2.2 ok
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// uint in JSON: exact above MAX_INT (fields, arrays, map keys, json.Value), and errors for what does not fit.
func TestJSONUint(t *testing.T) {
	src := `type Rec struct {
	id    uint
	small uint
	ids   []uint
	byId  map<uint, string>
}

func main() {
	r := Rec{id: 18446744073709551615, small: 7, ids: []uint{0, 9223372036854775808}, byId: map<uint, string>{18446744073709551615: "max"}}
	s := json.encode(r)
	println(s)
	r2 := json.decode<Rec>(s) else e {
		println(e)
		return
	}
	println(r2.id, r2.small, r2.ids, r2.byId[18446744073709551615])
	v := json.parse("[18446744073709551615, 18446744073709551616, -1, 3, 9223372036854775807, 9223372036854775808, 2.5]") else e {
		println(e)
		return
	}
	for _, x := range v.items() {
		println(x.encode(), x.asUint(), x.asInt(), x.asNumber())
	}
	println(json.decode<uint>("-1"), json.decode<uint>("1.5"), json.decode<map<uint, int>>("{\"x\": 1}"))
	println(json.unsigned(5).encode(), json.unsigned(18446744073709551615).uintOr(0), json.str("a").uintOr(3))
}
`
	want := `{"id":18446744073709551615,"small":7,"ids":[0,9223372036854775808],"byId":{"18446744073709551615":"max"}}
18446744073709551615 7 [0 9223372036854775808] max
18446744073709551615 Some(18446744073709551615) None Some(1.8446744073709552e+19)
18446744073709552000 None None Some(1.8446744073709552e+19)
-1 None Some(-1) Some(-1)
3 Some(3) Some(3) Some(3)
9223372036854775807 Some(9223372036854775807) Some(9223372036854775807) Some(9.223372036854776e+18)
9223372036854775808 Some(9223372036854775808) None Some(9.223372036854776e+18)
2.5 None None Some(2.5)
Err($: expected a whole number from 0 to 18446744073709551615, found a number) Err($: expected a whole number from 0 to 18446744073709551615, found a number) Err($: the key "x" is not a whole number from 0 to 18446744073709551615)
5 18446744073709551615 3
`
	if got := runProgram(t, src, ""); got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
}

// Tuples: results of functions (return a, b), taking them apart (a, b := f(), _ skips, a, b = f()), t.0, nested tuples,
// == and map keys, printing, Option, Result, arrays, channels, links to workers, generics with inference, JSON (an
// array); and keywords as method names (w.run(), w.select(x), w.type(), in an interface, as a method value).
func TestTuples(t *testing.T) {
	for _, c := range []struct{ name, src, want string }{
		{"tu", `type P struct {
	x int
}

func divmod(a, b int) (int, int) {
	return a / b, a % b
}

func minmax(xs []int) (int, int) {
	lo, hi := xs[0], xs[0]
	for _, x := range xs {
		if x < lo {
			lo = x
		}
		if x > hi {
			hi = x
		}
	}
	return (lo, hi)
}

func pairs() []( string, int) {
	return []( string, int){("a", 1), ("b", 2)}
}

func main() {
	q, r := divmod(17, 5)
	println(q, r)
	t := minmax([]int{3, 1, 4, 1, 5})
	println(t, t.0, t.1)
	_, hi := minmax([]int{2, 7})
	println(hi)
	a, b := 1, 2
	a, b = b, a
	println(a, b)
	var x, y int
	x, y = divmod(9, 4)
	println(x, y)
	for _, p := range pairs() {
		println(p.0, p.1)
	}
	m := map<(int, int), string>{(0, 0): "origin", (1, 2): "point"}
	println(m[(1, 2)], m.has((3, 3)))
	println((1, "a") == (1, "a"), (1, "a") != (2, "a"))
	o := Some((1, 2.5))
	println(o)
	var empty (int, string)
	println(empty)
	n := (1, (2, 3))
	println(n.1.0)
}
`, `3 2
(1, 5) 1 5
7
2 1
2 1
a 1
b 2
point false
true true
Some((1, 2.5))
(0, )
2
`},
		{"tu2", `func f() (int, string) {
	return 1, "a"
}

type W struct {
	n int
}

func (w W) run() int {
	return w.n
}

func (w W) select(x int) int {
	return x
}

func (w W) type() string {
	return "w"
}

type Runner interface {
	run() int
}

func main() {
	w := W{n: 3}
	var r Runner = w
	g := w.run
	println(w.run(), w.select(4), w.type(), r.run(), g())
	t := f()
	fmt.printf("%v %d %s\n", t, t.0, t.1)
	println(json.encode(t), json.encode([]( int, string){t}))
	t2 := json.decode<(int, string)>("[2, \"b\"]") else e {
		println(e)
		return
	}
	println(t2)
	println(json.decode<(int, string)>("[2]"))
	ch := make(chan (int, bool), 1)
	ch <- (5, true)
	println(<-ch)
	var res Result<(int, int), string> = Ok((1, 2))
	if v := res.ok() {
		println(v.0 + v.1)
	}
}
`, `3 4 w 3 3
(1, a) 1 a
[1,"a"] [[1,"a"]]
(2, b)
Err($: expected an array with one value per element of the tuple, found an array)
(5, true)
3
`},
		{"tu3", `type Box<T> struct {
	v T
}

func swap<A, B>(t (A, B)) (B, A) {
	return t.1, t.0
}

func zipWith<A, B>(as []A, bs []B) [](A, B) {
	var out [](A, B)
	for i := 0; i < as.len() && i < bs.len(); i++ {
		out.append((as[i], bs[i]))
	}
	return out
}

func main() {
	println(swap((1, "a")))
	println(zipWith([]int{1, 2, 3}, []string{"x", "y"}))
	b := Box<(int, bool)>{v: (1, true)}
	println(b.v.1)
	f := func(p (int, int)) int { return p.0 * p.1 }
	println(f((6, 7)))
	done := make(link (int, string), 1)
	worker send(done)
	println(<-done)
}

func send(l link (int, string)) {
	l <- (42, "from a worker")
}
`, `(a, 1)
[(1, x) (2, y)]
true
42
(42, from a worker)
`},
	} {
		if got := runProgram(t, c.src, ""); got != c.want {
			t.Errorf("%s: got:\n%s\nwant:\n%s", c.name, got, c.want)
		}
	}
	for _, c := range []struct{ src, want string }{
		{"func main() {\n\ta, b := 5\n\tprintln(a, b)\n}", "2 names on the left need a tuple on the right (as a function that returns (int, string)), not int"},
		{"func main() {\n\ta, b := (1, 2, 3)\n\tprintln(a, b)\n}", "the tuple (int, int, int) has 3 elements, but there are 2 names on the left"},
		{"func main() {\n\tt := (1, 2)\n\tt.0 = 5\n}", "a tuple cannot change: make a new one, as t = (x, t.1)"},
		{"func main() {\n\tt := (1, 2)\n\tt.0 += 5\n}", "a tuple cannot change"},
		{"func main() {\n\tt := (1, 2)\n\tprintln(t.2)\n}", "the tuple (int, int) has 2 elements: t.0 to t.1"},
		{"func main() {\n\tt := (1, 2)\n\tprintln(t.e0)\n}", "a tuple has no fields or methods: its elements are t.0 to t.1"},
		{"func main() {\n\tx := 5\n\tprintln(x.0)\n}", "int has no element 0: only a tuple has elements (t.0, t.1, ...)"},
		{"func main() {\n\tvar t (int)\n\tprintln(t)\n}", "a tuple has at least two elements: (int, string)"},
		{"func main() {\n\tprintln((1, func() {}) == (1, func() {}))\n}", "(int, func()) cannot be compared with ==: an element cannot be compared"},
		{"func f() (int, string) {\n\treturn 1\n}\nfunc main() {}", "cannot use an integer constant as (int, string)"},
		{"func f() (int, string) {\n\treturn 1, 2\n}\nfunc main() {}", "cannot use an integer constant as string"},
	} {
		if _, err := compile([]byte(c.src)); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", c.src, err, c.want)
		}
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
