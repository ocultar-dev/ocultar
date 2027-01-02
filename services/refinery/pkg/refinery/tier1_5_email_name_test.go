package refinery

import (
	"strings"
	"testing"
)

// TestTier15NameBeforeEmail covers a person's name directly before an address,
// both as raw text and as the token that Tier 1 leaves in its place.
func TestTier15NameBeforeEmail(t *testing.T) {
	const token = "[EMAIL_0123456789abcdef]"
	cases := []struct {
		name  string
		input string // EMAIL stands for the address
		gone  []string
		kept  []string
	}{
		{"header", "From: Benoit Lindqvist <EMAIL>", []string{"Benoit", "Lindqvist"}, []string{"From: "}},
		{"parentheses", "Reporter: Noor Mbeki (EMAIL)", []string{"Noor", "Mbeki"}, []string{"Reporter: "}},
		{"square brackets", "Owner: Noor Mbeki [EMAIL]", []string{"Noor", "Mbeki"}, []string{"Owner: "}},
		{"no brackets", "écrire à Noor Mbeki EMAIL", []string{"Noor", "Mbeki"}, []string{"écrire à "}},
		{"quoted", `From: "Benoit Lindqvist" <EMAIL>`, []string{"Benoit", "Lindqvist"}, []string{"From: "}},
		{"several recipients", "To: Zoe Lindqvist <EMAIL>, Paolo Petrov <EMAIL>", []string{"Zoe", "Lindqvist", "Paolo", "Petrov"}, []string{"To: "}},
		{"accents and hyphen", "À : Jean-Loup Dupré <EMAIL>", []string{"Loup", "Dupr", "é"}, []string{"À : "}},
		{"family name in capitals", "De : Benoit LINDQVIST <EMAIL>", []string{"Benoit", "LINDQVIST"}, []string{"De : "}},
		{"particle", "Cc: Noor van den Berg <EMAIL>", []string{"Noor", "van", "Berg"}, []string{"Cc: "}},
		{"initial", "Cc: Paolo J. Petrov <EMAIL>", []string{"Paolo", "J.", "Petrov"}, []string{"Cc: "}},
		{"word before the name", "Merci Zoe Lindqvist (EMAIL)", []string{"Zoe", "Lindqvist"}, []string{"Merci "}},
		{"verb before the name", "Contact Zoe Lindqvist (EMAIL)", []string{"Zoe", "Lindqvist"}, []string{"Contact "}},
		{"same name elsewhere", "From: Zoe Lindqvist <EMAIL>\nZoe Lindqvist a validé.", []string{"Zoe", "Lindqvist"}, []string{"a validé."}},

		{"team", "Layout Team <EMAIL>", nil, []string{"Layout Team"}},
		{"article and team", "The Layout Team <EMAIL>", nil, []string{"The Layout Team"}},
		{"équipe", "Équipe Lithographie <EMAIL>", nil, []string{"Équipe Lithographie"}},
		{"equipo", "Equipo Compras (EMAIL)", nil, []string{"Equipo Compras"}},
		{"support", "Technical Support (EMAIL)", nil, []string{"Technical Support"}},
		{"department in capitals", "Platform QA <EMAIL>", nil, []string{"Platform QA"}},
		{"tool number", "RLT-6205 <EMAIL>", nil, []string{"RLT-6205"}},
		{"lot number", "Lot WF-2301 (EMAIL)", nil, []string{"Lot WF-2301"}},
		{"material", "Couche SiO2 (EMAIL)", nil, []string{"Couche SiO2"}},
		{"pressure", "Pression 2.3 Torr (EMAIL)", nil, []string{"Pression 2.3 Torr"}},
		{"one word", "Plasma <EMAIL>", nil, []string{"Plasma"}},
		{"name on the line above", "Process Notes\nEMAIL", nil, []string{"Process Notes"}},
		{"name further away", "Zone Nord est fermée, voir EMAIL", nil, []string{"Zone Nord est fermée"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for _, address := range []string{token, "someone.else@example.com"} {
				input := strings.ReplaceAll(c.input, "EMAIL", address)
				out := runTier15(t, input)
				for _, s := range c.gone {
					if strings.Contains(strings.ReplaceAll(out, address, ""), s) {
						t.Errorf("%q still visible in %q", s, out)
					}
				}
				for _, s := range c.kept {
					if !strings.Contains(out, s) {
						t.Errorf("harmless text %q was changed in %q", s, out)
					}
				}
				if !strings.Contains(out, address) {
					t.Errorf("address was changed in %q", out)
				}
			}
		})
	}
}
