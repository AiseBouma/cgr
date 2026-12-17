package load

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cgr/internal/lang"
)

// The language version of a project (the cgr line of its cgr.mod) and the reserved words.
func TestLanguageVersion(t *testing.T) {
	const prog = `type Job struct {
	n int
}

func (j Job) try() int {
	return j.n
}

func main() {
	await := Job{n: 1}
	println(await.try())
}
`
	project := func(mod string) string {
		dir := t.TempDir()
		os.WriteFile(filepath.Join(dir, "main.cgr"), []byte(prog), 0o644)
		if mod != "" {
			os.WriteFile(filepath.Join(dir, "cgr.mod"), []byte(mod), 0o644)
		}
		return filepath.Join(dir, "main.cgr")
	}
	// without cgr.mod: the current version, so 'await' cannot be a name; the method try (after a dot) can
	_, err := Program(project(""))
	if err == nil || !strings.Contains(err.Error(), "main.cgr:10:2: 'await' is reserved") || strings.Contains(err.Error(), "try") {
		t.Errorf("current version: %v", err)
	}
	// written for 0.8, before the words were reserved: it compiles as it did
	mods, err := Program(project("cgr 0.8\n"))
	if err != nil {
		t.Fatalf("cgr 0.8: %v", err)
	}
	main := mods[len(mods)-1]
	if main.Lang != lang.MustParse("0.8") {
		t.Errorf("the main program: %v", main.Lang)
	}
	for _, m := range mods {
		if m.Std && m.Lang != lang.Current {
			t.Errorf("%s: %v (the standard library is of the current version)", m.Path, m.Lang)
		}
	}
	// a newer version than this cgrc knows
	future := lang.V{Major: lang.Current.Major + 1}
	_, err = Program(project("cgr " + future.String() + "\n"))
	if err == nil || !strings.Contains(err.Error(), "written for cgr "+future.String()) || !strings.Contains(err.Error(), "update cgrc") {
		t.Errorf("a newer version: %v", err)
	}
}
