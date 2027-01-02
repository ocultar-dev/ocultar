package refinery

import (
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/vault"
)

// runTier15 runs the shield alone, so that Tier 3 cannot hide or cause a result.
func runTier15(t *testing.T, input string) string {
	t.Helper()
	out, err := tier15GreetingShield(newTestRefinery(&SpyScanner{}), input, "test")
	if err != nil {
		t.Fatalf("tier15GreetingShield(%q): %v", input, err)
	}
	return out
}

// TestTier15GreetingShield_RedactsTheRightText checks which words disappear and
// which stay when one text holds several matches.
func TestTier15GreetingShield_RedactsTheRightText(t *testing.T) {
	cases := []struct {
		name  string
		input string
		gone  []string
		kept  []string
	}{
		{"reported message",
			"Bonjour,\n\nIntervention de Zoe Lindqvist sur la pompe PR-01.\n\nCordialement,\nPaolo Petrov",
			[]string{"Paolo", "Petrov"}, []string{"Bonjour", "Intervention", "pompe PR-01", "Cordialement"}},
		{"FR greeting and signature",
			"Bonjour Zoe Lindqvist,\n\nLa pompe est réparée.\n\nCordialement,\nPaolo Petrov",
			[]string{"Zoe", "Lindqvist", "Paolo", "Petrov"}, []string{"Bonjour", "La pompe est réparée.", "Cordialement"}},
		{"EN, all three patterns, not in text order",
			"Please contact Noor Mbeki.\nMy name is Ines Calloway.\nRegards,\nPaolo Petrov",
			[]string{"Noor", "Mbeki", "Ines", "Calloway", "Paolo", "Petrov"}, []string{"Please contact", "name is", "Regards"}},
		{"ES text with accents",
			"Hello Íñigo Muñoz,\n\nLa reunión será mañana.\n\nRegards,\nBelén Ibáñez",
			[]string{"Íñigo", "Muñoz", "Belén", "Ibáñez"}, []string{"La reunión será mañana.", "Regards"}},
		{"accented last letter",
			"Cordialement,\nRené Dupré",
			[]string{"Ren", "Dupr", "é"}, []string{"Cordialement"}},
		{"ligature, hyphen, apostrophe and inner capital",
			"Regards, Cœlia O'Brannigan\nRegards, Jean-Loup McTavish",
			[]string{"lia", "Brannigan", "Loup", "Tavish"}, []string{"Regards"}},
		{"repeated name",
			"Bonjour Zoe,\n\nZoe a appelé. Merci Zoe.\n\nCordialement,\nZoe",
			[]string{"Zoe"}, []string{"Bonjour", "a appelé. Merci", "Cordialement"}},
		{"overlapping matches",
			"Hi, this is Ines Calloway. Who is Ines Calloway? Call Ines Calloway Junior.",
			[]string{"Ines", "Calloway"}, []string{"this is", "Who is", "Call "}},
		{"short name found first is part of a longer one",
			"Bonjour Zoe,\n\nCordialement,\nZoe Lindqvist",
			[]string{"Zoe", "Lindqvist"}, []string{"Bonjour", "Cordialement"}},
		{"name is not replaced inside another word",
			"Bonjour Marc,\n\nLe marché est une bonne démarche.",
			[]string{"Marc,"}, []string{"Le marché est une bonne démarche."}},
		{"signature after a blank line",
			"Cordialement,\n\nPaolo Petrov\nResponsable qualité",
			[]string{"Paolo", "Petrov"}, []string{"Cordialement", "Responsable qualité"}},
		{"two-word closing",
			"Best Regards,\nPaolo Petrov\n\nKind regards, Zoe",
			[]string{"Paolo", "Petrov", "Zoe"}, []string{"Best Regards", "Kind regards"}},
		{"signature with a job title after a blank line",
			"Regards,\n\nPaolo Petrov, Site Lead",
			[]string{"Paolo", "Petrov"}, []string{"Site Lead"}},
		{"name followed by a department",
			"Regards, Paolo Petrov Support",
			[]string{"Paolo", "Petrov"}, []string{"Support"}},
		{"Windows line endings",
			"Bonjour,\r\n\r\nIntervention prévue.\r\n\r\nCordialement,\r\nPaolo Petrov\r\nResponsable",
			[]string{"Paolo", "Petrov"}, []string{"Intervention prévue.", "Cordialement", "Responsable"}},
		{"salutation then body on the next line",
			"Bonjour,\nIntervention terminée.",
			nil, []string{"Bonjour,\nIntervention terminée."}},
		{"closing then a new paragraph",
			"Regards,\n\nMaintenance is planned on Monday.",
			nil, []string{"Maintenance is planned on Monday."}},
		{"trigger inside another word",
			"Delhi Express is late.", nil, []string{"Delhi Express is late."}},
		{"team names are not people",
			"Hi Team,\n\nThe layer is done.\n\nRegards,\nLayout Team",
			nil, []string{"Hi Team,", "Regards,\nLayout Team"}},
		{"équipe names are not people",
			"Bonjour Équipe,\n\nC'est fait.\n\nCordialement,\n\nService Maintenance",
			nil, []string{"Bonjour Équipe,", "Cordialement,\n\nService Maintenance"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out := runTier15(t, c.input)
			for _, s := range c.gone {
				if strings.Contains(out, s) {
					t.Errorf("%q still visible in %q", s, out)
				}
			}
			for _, s := range c.kept {
				if !strings.Contains(out, s) {
					t.Errorf("harmless text %q was changed in %q", s, out)
				}
			}
		})
	}
}

// Replacing a long name with a shorter token moves everything after it to the
// left. Offsets taken before that can then lie past the end of the text.
func TestTier15GreetingShield_DoesNotPanicWhenTextShrinks(t *testing.T) {
	long := "Maximilianabartholomea Featherstonehaughcholmondeley Wolfeschlegelsteinhausen"
	out := runTier15(t, "Regards, "+long+"\nCheers, Zoe")
	if strings.Contains(out, "Zoe") || strings.Contains(out, "Featherstonehaugh") {
		t.Errorf("name still visible in %q", out)
	}
}

// Tier 0 protects email addresses from dictionary terms. The protected positions
// must follow the text when an earlier term has already changed its length.
func TestTier0DictionaryShield_ProtectedSpansFollowTheText(t *testing.T) {
	prev := config.Global.Dictionaries
	t.Cleanup(func() { config.Global.Dictionaries = prev })
	config.Global.Dictionaries = []config.DictRule{{Type: "PERSON", Terms: []string{"Ana", "Ferncastle"}}}

	cases := []struct{ name, input, want string }{
		{"address after a replacement stays whole", "Ana Ana Ana wrote to y.ferncastle@example.com", "y.ferncastle@example.com"},
		{"name after an address is redacted", "Ana y.ysolde.long.address@example.com and then Ferncastle left", "] left"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			out, err := tier0DictionaryShield(newTestRefinery(&SpyScanner{}), c.input, "test")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("want %q in %q", c.want, out)
			}
		})
	}
}

// Tier 3 looked up the text after a title by searching for the title from the
// start, so the second "Dr" was paired with the name after the first one.
func TestTier3ProfessionalTitle_UsesItsOwnPosition(t *testing.T) {
	cases := []string{
		"Dr Lindqvist est absent.",
		"Dr Lindqvist est absent. Dr Petrov remplace.",
		"Le dr est absent. Dr Petrov remplace.",
	}
	for _, input := range cases {
		v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "") // real vault: the mock cannot rehydrate
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { v.Close() })
		e, err := NewRefinery(v, []byte("01234567890123456789012345678901"))
		if err != nil {
			t.Fatal(err)
		}
		out, err := e.applyStructuralHeuristics(input, "test")
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "Petrov") || strings.Contains(out, "Lindqvist") {
			t.Errorf("name still visible in %q", out)
		}
		back, err := RehydrateString(e.Vault, e.MasterKey, out)
		if err != nil {
			t.Fatal(err)
		}
		if back != input {
			t.Errorf("rehydration changed the text:\n got %q\nwant %q", back, input)
		}
	}
}
