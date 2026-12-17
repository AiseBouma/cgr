package main

import (
	"os"
	"strings"
	"testing"

	"cgr/internal/lang"
	"cgr/internal/pkgs"
)

// A new project says it is written for the current version of the language: cgrc app new writes newModFile, the GUI
// designer copies its template (which must be changed with lang.Version).
func TestNewProjectLanguage(t *testing.T) {
	if !strings.Contains(newModFile, "\ncgr "+lang.Version+"\n") {
		t.Errorf("newModFile: %q", newModFile)
	}
	const tmpl = "../../designer/project/templates/cgr.mod"
	if _, err := os.Stat(tmpl); err != nil {
		t.Fatal(err)
	}
	m, err := pkgs.ParseMod(tmpl)
	if err != nil || m.Lang != lang.Version {
		t.Errorf("%s: cgr %q, but the language is %s (change the template with lang.Version): %v", tmpl, m.Lang, lang.Version, err)
	}
}
