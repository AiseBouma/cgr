package lang

import "testing"

func TestVersions(t *testing.T) {
	if Current.String() != Version {
		t.Fatal(Current)
	}
	for _, bad := range []string{"", "1", "1.", ".2", "a.b", "1.2.3", "-1.2", "1.-2", "1.2 "} {
		if _, err := Parse(bad); err == nil {
			t.Errorf("Parse(%q) accepted", bad)
		}
	}
	a, b := MustParse("0.9"), MustParse("0.10")
	if !a.Less(b) || b.Less(a) || !b.AtLeast(a) || !a.AtLeast(a) || a.Less(a) {
		t.Error("0.9 < 0.10")
	}
	if Check(MustParse("0.1")) != nil || Check(Current) != nil || Check(V{Current.Major + 1, 0}) == nil {
		t.Error("Check")
	}
	if ReservedIn("try", Current) == "" || ReservedIn("try", MustParse("0.8")) != "" || ReservedIn("tryAgain", Current) != "" {
		t.Error("ReservedIn")
	}
}
