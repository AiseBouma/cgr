package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"cgr/internal/pkgs"
)

// Packages end to end, with git repositories on disk standing in for https://example.com/... (git's insteadOf):
// cgrc get with a version, a commit without a tag and -u, minimal version selection between two packages, the files
// of a package importing each other, the build fetching from cgr.sum into an empty cache, a moved tag, a replace by
// a directory, and the errors for a package that is not required or not downloaded.
func TestPackages(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	base := t.TempDir()
	t.Setenv("CGR_CACHE", filepath.Join(base, "cache"))
	t.Setenv("GIT_CONFIG_COUNT", "1")
	t.Setenv("GIT_CONFIG_KEY_0", "url.file://"+filepath.ToSlash(filepath.Join(base, "repos"))+"/.insteadOf")
	t.Setenv("GIT_CONFIG_VALUE_0", "https://example.com/")
	t.Setenv("GIT_AUTHOR_NAME", "t")
	t.Setenv("GIT_AUTHOR_EMAIL", "t@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "t")
	t.Setenv("GIT_COMMITTER_EMAIL", "t@example.com")
	git := func(dir string, args ...string) string {
		t.Helper()
		c := exec.Command("git", args...)
		c.Dir = dir
		out, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(dir string, files map[string]string) {
		for name, text := range files {
			f := filepath.Join(dir, filepath.FromSlash(name))
			os.MkdirAll(filepath.Dir(f), 0o755)
			os.WriteFile(f, []byte(text), 0o644)
		}
	}
	geom := filepath.Join(base, "repos", "ann", "geom")
	write(geom, map[string]string{
		"geom.cgr":      "// geom: points.\ntype Point struct {\n\tx int\n\ty int\n}\n\nfunc origin() Point {\n\treturn Point{x: 0, y: 0}\n}\n\nfunc version() string {\n\treturn \"1.0\"\n}\n",
		"shape.cgr":     "import \"util/calc\"\n\nfunc area(w, h int) int {\n\treturn calc.mul(w, h)\n}\n",
		"util/calc.cgr": "func mul(a, b int) int {\n\treturn a * b\n}\n",
	})
	git(geom, "init", "-q")
	git(geom, "add", "-A")
	git(geom, "commit", "-qm", "one")
	git(geom, "tag", "v1.0.0")
	write(geom, map[string]string{"geom.cgr": strings.Replace(mustRead(t, filepath.Join(geom, "geom.cgr")), "\"1.0\"", "\"1.1\"", 1)})
	git(geom, "commit", "-qam", "two")
	git(geom, "tag", "v1.1.0")
	color := filepath.Join(base, "repos", "bob", "color")
	write(color, map[string]string{
		"color.cgr": "import \"example.com/ann/geom\"\n\nfunc name() string {\n\treturn \"red (geom \" + geom.version() + \")\"\n}\n",
		"cgr.mod":   "module example.com/bob/color\nrequire example.com/ann/geom v1.0.0\n",
	})
	git(color, "init", "-q")
	git(color, "add", "-A")
	git(color, "commit", "-qm", "c")
	colorCommit := git(color, "rev-parse", "HEAD")

	app := filepath.Join(base, "app")
	write(app, map[string]string{"main.cgr": "import \"example.com/ann/geom\"\nimport \"example.com/ann/geom/shape\"\nimport \"example.com/bob/color\"\n\n" +
		"func main() {\n\tprintln(geom.origin(), shape.area(3, 4), color.name())\n}\n"})
	main := filepath.Join(app, "main.cgr")
	build := func() (string, error) {
		csrc, err := compileFile(main)
		if err != nil {
			return "", err
		}
		cfile, exe := filepath.Join(app, "p.c"), filepath.Join(app, "p")
		os.WriteFile(cfile, []byte(csrc), 0o644)
		if out, err := ccCommand("cc", []string{"-O0"}, exe, cfile, csrc).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		out, _ := exec.Command(exe).Output()
		return string(out), nil
	}
	get := func(args ...string) (string, int) {
		r, w, _ := os.Pipe()
		saved := os.Stdout
		os.Stdout = w
		code := getMain(append([]string{"-C", app}, args...))
		w.Close()
		os.Stdout = saved
		var b bytes.Buffer
		b.ReadFrom(r)
		return b.String(), code
	}
	pkgs.AutoDownload = true
	defer func() { pkgs.AutoDownload = false }()

	if _, err := build(); err == nil || !strings.Contains(err.Error(), "the project has no cgr.mod: run cgrc get example.com/ann/geom") {
		t.Errorf("without cgr.mod: %v", err)
	}
	out, code := get("example.com/ann/geom@v1.0.0", "example.com/bob/color")
	if code != 0 || !strings.Contains(out, "added example.com/ann/geom v1.0.0") || !strings.Contains(out, "added example.com/bob/color v0.0.0-"+colorCommit[:12]) {
		t.Fatalf("cgrc get: %d\n%s", code, out)
	}
	sum := mustRead(t, filepath.Join(app, "cgr.sum"))
	if !strings.Contains(sum, "example.com/bob/color v0.0.0-"+colorCommit[:12]+" "+colorCommit+" h1:") {
		t.Errorf("cgr.sum:\n%s", sum)
	}
	if out, err := build(); err != nil || out != "{0 0} 12 red (geom 1.0)\n" {
		t.Errorf("build: %q %v", out, err)
	}
	if out, code := get("-u"); code != 0 || !strings.Contains(out, "example.com/ann/geom v1.0.0 -> v1.1.0") {
		t.Errorf("cgrc get -u: %d\n%s", code, out)
	}
	if out, err := build(); err != nil || out != "{0 0} 12 red (geom 1.1)\n" { // (color asks for 1.0, the app for 1.1)
		t.Errorf("after -u: %q %v", out, err)
	}
	os.RemoveAll(filepath.Join(base, "cache")) // a fresh checkout: the build fetches from cgr.sum
	if out, err := build(); err != nil || out != "{0 0} 12 red (geom 1.1)\n" {
		t.Errorf("into an empty cache: %q %v", out, err)
	}
	pkgs.AutoDownload = false
	os.RemoveAll(filepath.Join(base, "cache"))
	if _, err := build(); err == nil || !strings.Contains(err.Error(), "is not downloaded: run cgrc get") {
		t.Errorf("offline: %v", err)
	}
	pkgs.AutoDownload = true
	write(geom, map[string]string{"geom.cgr": mustRead(t, filepath.Join(geom, "geom.cgr")) + "// changed\n"})
	git(geom, "commit", "-qam", "three")
	git(geom, "tag", "-f", "v1.1.0")
	if _, err := build(); err == nil || !strings.Contains(err.Error(), "the tag was moved") {
		t.Errorf("moved tag: %v", err)
	}
	if out, code := get("example.com/ann/geom@v1.1.0"); code != 0 { // (accepts it)
		t.Errorf("cgrc get to accept the moved tag: %d\n%s", code, out)
	}
	work := filepath.Join(base, "geomwork")
	write(work, map[string]string{"geom.cgr": "type Point struct {\n\tx int\n}\n\nfunc origin() Point {\n\treturn Point{x: 9}\n}\n\nfunc version() string {\n\treturn \"work\"\n}\n",
		"shape.cgr": "func area(w, h int) int {\n\treturn 0\n}\n"})
	os.WriteFile(filepath.Join(app, "cgr.mod"), []byte(mustRead(t, filepath.Join(app, "cgr.mod"))+"replace example.com/ann/geom => ../geomwork\n"), 0o644)
	if out, err := build(); err != nil || out != "{9} 0 red (geom work)\n" {
		t.Errorf("replace: %q %v", out, err)
	}
	write(app, map[string]string{"main.cgr": "import \"example.com/carl/other\"\n\nfunc main() {\n}\n"})
	if _, err := build(); err == nil || !strings.Contains(err.Error(), "no package of cgr.mod has it: run cgrc get example.com/carl/other") {
		t.Errorf("not required: %v", err)
	}
	write(app, map[string]string{"main.cgr": "import \"example.com/ann/geom/missing\"\n\nfunc main() {\n}\n"})
	if _, err := build(); err == nil || !strings.Contains(err.Error(), "has no missing.cgr") {
		t.Errorf("no such file: %v", err)
	}
	if out, code := get("example.com/ann/geom@v9.9.9"); code == 0 || strings.Contains(mustRead(t, filepath.Join(app, "cgr.mod")), "v9.9.9") {
		t.Errorf("a version that does not exist: %d %s", code, out)
	}
	if _, code := get("example.com/bob/color@none"); code != 0 || strings.Contains(mustRead(t, filepath.Join(app, "cgr.mod")), "color") {
		t.Errorf("@none: %d", code)
	}
}

func mustRead(t *testing.T, f string) string {
	t.Helper()
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
