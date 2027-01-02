package config

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// inConfigDir runs the test from a temp directory holding the given configs/ files.
func inConfigDir(t *testing.T, files map[string]string) {
	t.Helper()
	t.Chdir(t.TempDir())
	if err := os.Mkdir("configs", 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join("configs", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	prev := Global
	t.Cleanup(func() { Global = prev })
}

// count returns how many times term is listed under dictType, ignoring case.
func count(dicts []DictRule, dictType, term string) int {
	n := 0
	for _, d := range dicts {
		for _, v := range d.Terms {
			if d.Type == dictType && strings.EqualFold(v, term) {
				n++
			}
		}
	}
	return n
}

func embeddedProtectedEntity(t *testing.T) string {
	t.Helper()
	data, err := embeddedData.ReadFile("data/protected_entities.json")
	if err != nil {
		t.Fatal(err)
	}
	var terms []string
	if err := json.Unmarshal(data, &terms); err != nil || len(terms) == 0 {
		t.Fatalf("no embedded protected entities (err %v)", err)
	}
	return terms[0]
}

const yamlWithDictionaries = `
dictionaries:
  - type: PERSON
    terms: ["Wilma Oakenshaw", "ottoline brackwater"]
  - type: INTERNAL_PROJECT
    terms: ["Projet Mistral"]
`

const namesFile = `["Ottoline Brackwater", "Ysolde Ferncastle"]`

// config.yaml must add to the built-in, embedded and names.json dictionaries.
func TestLoad_ConfigYAMLAddsToOtherDictionaries(t *testing.T) {
	inConfigDir(t, map[string]string{"config.yaml": yamlWithDictionaries, "names.json": namesFile})
	Load()

	cases := []struct{ source, dictType, term string }{
		{"config.yaml", "PERSON", "Wilma Oakenshaw"},
		{"config.yaml", "INTERNAL_PROJECT", "Projet Mistral"},
		{"names.json", "PERSON", "Ysolde Ferncastle"},
		{"names.json and config.yaml", "PERSON", "Ottoline Brackwater"},
		{"built-in", "PERSON_VIP", "Ouroboros Protocol"},
		{"embedded (VULN-004)", "PROTECTED_ENTITY", embeddedProtectedEntity(t)},
	}
	for _, c := range cases {
		if n := count(Global.Dictionaries, c.dictType, c.term); n != 1 {
			t.Errorf("%s term under %s: listed %d times after Load, want exactly 1", c.source, c.dictType, n)
		}
	}
}

// An empty key or a broken file must not disable the Dictionary Shield either.
func TestLoad_DictionariesSurviveEmptyOrBrokenYAML(t *testing.T) {
	cases := map[string]string{
		"null key":   "dictionaries:\n",
		"empty list": "dictionaries: []\n",
		"type error": "dictionaries:\n  - type: PERSON\n    terms: [\"Wilma Oakenshaw\"]\nqueue_size: many\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			inConfigDir(t, map[string]string{"config.yaml": body, "names.json": namesFile})
			Load()
			if count(Global.Dictionaries, "PROTECTED_ENTITY", embeddedProtectedEntity(t)) != 1 {
				t.Error("embedded PROTECTED_ENTITY dictionary is gone")
			}
			if count(Global.Dictionaries, "PERSON", "Ysolde Ferncastle") != 1 {
				t.Error("names.json dictionary is gone")
			}
		})
	}
}

// Save persists what the operator put in config.yaml or added at runtime, and
// nothing that was merged in from another source.
func TestSave_DoesNotCopyMergedNamesIntoConfigYAML(t *testing.T) {
	yamlIn := yamlWithDictionaries + "  - type: PROTECTED_ENTITY\n    terms: [\"Operation Larkspur\"]\n"
	inConfigDir(t, map[string]string{"config.yaml": yamlIn, "names.json": namesFile})
	Load()
	AddDictionaryTerm("PERSON", "Runtime Addition")
	if err := Save(); err != nil {
		t.Fatal(err)
	}

	data, err := os.ReadFile("configs/config.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var saved Settings
	if err := yaml.Unmarshal(data, &saved); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		dictType, term string
		want           int
	}{
		{"PERSON", "Wilma Oakenshaw", 1},
		{"PERSON", "Ottoline Brackwater", 1}, // in both sources: stays in config.yaml
		{"PERSON", "Runtime Addition", 1},
		{"INTERNAL_PROJECT", "Projet Mistral", 1},
		{"PROTECTED_ENTITY", "Operation Larkspur", 1},
		{"PERSON", "Ysolde Ferncastle", 0},      // names.json only
		{"PERSON_VIP", "Ouroboros Protocol", 0}, // built-in only
		{"PROTECTED_ENTITY", embeddedProtectedEntity(t), 0},
	}
	for _, c := range cases {
		if n := count(saved.Dictionaries, c.dictType, c.term); n != c.want {
			t.Errorf("config.yaml lists %s %q %d times after Save, want %d", c.dictType, c.term, n, c.want)
		}
	}

	// A restart after Save still has every source, without duplicates.
	Load()
	for _, term := range []string{"Wilma Oakenshaw", "Ottoline Brackwater", "Ysolde Ferncastle", "Runtime Addition"} {
		if n := count(Global.Dictionaries, "PERSON", term); n != 1 {
			t.Errorf("after Save and reload, %q is listed %d times, want 1", term, n)
		}
	}
}

// The log reports the merged result once, as counts, and never a name.
func TestLoad_LogsActiveDictionariesAsCountsOnly(t *testing.T) {
	inConfigDir(t, map[string]string{"config.yaml": yamlWithDictionaries, "names.json": namesFile})
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	Load()

	out := buf.String()
	if strings.Contains(out, "local name dictionary loaded") {
		t.Error("names.json is reported as loaded before the merge is final")
	}
	if n := strings.Count(out, "dictionaries active"); n != 1 {
		t.Errorf("want exactly one 'dictionaries active' line, got %d", n)
	}
	if !strings.Contains(out, `"PERSON":3`) {
		t.Errorf("want a count of 3 PERSON terms in the log, got:\n%s", out)
	}
	for _, name := range []string{"Oakenshaw", "Brackwater", "Ferncastle", "Mistral", "Ouroboros"} {
		if strings.Contains(strings.ToLower(out), strings.ToLower(name)) {
			t.Errorf("log contains the dictionary term %q", name)
		}
	}
}
