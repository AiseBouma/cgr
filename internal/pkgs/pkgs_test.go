package pkgs

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"v1.2.0", "v1.10.0", -1}, {"v2.0.0", "v1.99.99", 1}, {"v1.0.0", "v1.0.0", 0}, {"v1.0.0-rc1", "v1.0.0", -1},
		{"v0.0.0-0123456789ab", "v0.1.0", -1}, {"v1.0.0", "v1.0.0-beta", 1},
	} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("Compare(%s, %s) = %d, want %d", c.a, c.b, got, c.want)
		}
	}
}

func TestParseMod(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "cgr.mod")
	os.WriteFile(f, []byte("// a comment\nmodule example.com/me/app\n\nrequire github.com/ann/geom v1.2.0 // why\nreplace github.com/ann/geom => ../geom\n"), 0o644)
	m, err := ParseMod(f)
	if err != nil || m.Module != "example.com/me/app" || len(m.Requires) != 1 || m.Requires[0].Version != "v1.2.0" ||
		len(m.Replaces) != 1 || m.Replaces[0].Target != "../geom" {
		t.Fatalf("%+v %v", m, err)
	}
	for _, bad := range []string{"require geom v1.0.0", "require github.com/a/b 1.0", "requires github.com/a/b v1.0.0", "replace a b"} {
		os.WriteFile(f, []byte(bad+"\n"), 0o644)
		if _, err := ParseMod(f); err == nil || !strings.Contains(err.Error(), "cgr.mod:1:") {
			t.Errorf("%q: %v", bad, err)
		}
	}
	b := &BuildList{Pkgs: []*Package{{Path: "github.com/ann/geom", Dir: "/x"}, {Path: "github.com/ann/geom/v2", Dir: "/y"}}}
	if p, rest := b.Lookup("github.com/ann/geom/shape"); p == nil || p.Dir != "/x" || rest != "shape" {
		t.Errorf("Lookup: %v %q", p, rest)
	}
	if p, rest := b.Lookup("github.com/ann/geom/v2/x/y"); p == nil || p.Dir != "/y" || rest != "x/y" {
		t.Errorf("Lookup v2: %v %q", p, rest)
	}
	if p, _ := b.Lookup("github.com/ann/geometry"); p != nil {
		t.Errorf("Lookup of another package: %v", p)
	}
	if ModuleFile(b.Pkgs[0], "") != filepath.Join("/x", "geom.cgr") {
		t.Errorf("ModuleFile: %s", ModuleFile(b.Pkgs[0], ""))
	}
}
