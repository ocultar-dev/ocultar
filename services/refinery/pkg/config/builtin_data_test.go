package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The terms that ship with the public code must be fictional. Real names belong
// in the operator's own configs/names.json or configs/config.yaml.
func TestBuiltInDictionaries_HoldOnlyAFictionalEntry(t *testing.T) {
	inConfigDir(t, nil)
	InitDefaults()
	for _, d := range Global.Dictionaries {
		if d.Type != "PROTECTED_ENTITY" {
			t.Errorf("unexpected built-in %s dictionary with %d terms", d.Type, len(d.Terms))
			continue
		}
		for i, term := range d.Terms {
			if !strings.HasPrefix(term, "Fictional ") {
				t.Errorf("built-in %s term %d is not marked as fictional", d.Type, i)
			}
		}
	}
	if len(Global.Dictionaries) == 0 {
		t.Error("the embedded PROTECTED_ENTITY dictionary is missing")
	}
}

// The copies under configs/ must not bring a real name back.
func TestProtectedEntityCopies_MatchTheEmbeddedFile(t *testing.T) {
	want, err := os.ReadFile("data/protected_entities.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"../../configs/protected_entities.json", "../../../../configs/protected_entities.json"} {
		got, err := os.ReadFile(filepath.FromSlash(path))
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(want) {
			t.Errorf("%s differs from the embedded file", path)
		}
	}
}

// [VULN-004] An empty or unreadable list must stop the refinery from starting.
func TestParseProtectedEntities_RefusesAnEmptyList(t *testing.T) {
	cases := []struct {
		name, data string
		wantErr    bool
	}{
		{"one entry", `["Fictional Example"]`, false},
		{"empty list", `[]`, true},
		{"null", `null`, true},
		{"only blanks", `["", "  "]`, true},
		{"not JSON", `{`, true},
		{"empty file", ``, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := parseProtectedEntities([]byte(c.data)); (err != nil) != c.wantErr {
				t.Errorf("error = %v, want error: %v", err, c.wantErr)
			}
		})
	}
}
