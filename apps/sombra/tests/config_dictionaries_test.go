package connector_test

import (
	"os"
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/pkg/refinery"
	"github.com/ocultar-dev/ocultar/vault"
)

// Sombra boots with InitDefaults() followed by Load(). Names from names.json must
// still be redacted when config.yaml has its own dictionaries, and be listed once.
func TestBootConfig_NamesFileAndConfigYAMLAreBothActive(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Cleanup(config.InitDefaults)
	if err := os.Mkdir("configs", 0o750); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"configs/names.json":  `["Ysolde Ferncastle"]`,
		"configs/config.yaml": "dictionaries:\n  - type: PERSON\n    terms: [\"Wilma Oakenshaw\"]\n",
	} {
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	config.InitDefaults()
	config.Load()

	v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { v.Close() })
	eng, err := refinery.NewRefinery(v, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Ysolde Ferncastle", "Wilma Oakenshaw"} {
		out, err := eng.RefineString("the file for "+name+" is complete", "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, name) || !strings.Contains(out, "[PERSON_") {
			t.Errorf("%q not redacted: %q", name, out)
		}
		listed := 0
		for _, d := range config.Global.Dictionaries {
			for _, term := range d.Terms {
				if term == name {
					listed++
				}
			}
		}
		if listed != 1 {
			t.Errorf("%q listed %d times, want 1", name, listed)
		}
	}
}
