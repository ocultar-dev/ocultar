package refinery_test

// tier3_rehydrate_test.go — Tier 3 greedy expansion must stay reversible.
//
// Tier 3 merges a token with neighbouring capitalized words ("[PERSON_x] et Muller").
// The merged span used to be vaulted verbatim, inner token included, so re-hydration
// returned "[PERSON_x] et Muller" and leaked a raw token to the client. It also
// expanded structured identifiers ("[EMAIL_x] and SSN"), hiding plain words.
//
// Run: cd services/refinery && CGO_ENABLED=1 go test ./pkg/refinery/ -run TestTier3 -v

import (
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/refinery"
)

func TestTier3_ExpansionRoundTripsWithoutNestedTokens(t *testing.T) {
	eng, v := makeEntityRefinery(t)

	cases := []struct {
		name       string
		input      string
		preScan    map[string][]string // simulated SLM detections
		wantTokens []string            // token type prefixes expected in output
		wantKept   []string            // plain words that must stay visible
	}{
		{
			name:       "email followed by conjunction and capitalized label",
			input:      "Email jane.roe@example.com and SSN 123-45-6789",
			wantTokens: []string{"[EMAIL_", "[SSN_"},
			wantKept:   []string{"and SSN"},
		},
		{
			name:       "iban followed by capitalized word",
			input:      "Pay FR7630006000011234567890189 Monday please",
			wantTokens: []string{"[IBAN_"},
			wantKept:   []string{"Monday"},
		},
		{
			name:       "person expanded across conjunction",
			input:      "Signed by Jean Dupont et Muller today",
			preScan:    map[string][]string{"PERSON": {"Jean Dupont"}},
			wantTokens: []string{"[PERSON_"},
		},
		{
			name:       "person expanded with direct surname",
			input:      "Contact Marie Curie Sklodowska tomorrow",
			preScan:    map[string][]string{"PERSON": {"Marie Curie"}},
			wantTokens: []string{"[PERSON_"},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			redacted, err := eng.RefineString(c.input, "test", c.preScan)
			if err != nil {
				t.Fatalf("RefineString: %v", err)
			}
			for _, want := range c.wantTokens {
				if !strings.Contains(redacted, want) {
					t.Errorf("want token %q in %q", want, redacted)
				}
			}
			for _, kept := range c.wantKept {
				if !strings.Contains(redacted, kept) {
					t.Errorf("want %q to stay visible in %q", kept, redacted)
				}
			}

			restored, err := refinery.RehydrateString(v, eng.MasterKey, redacted)
			if err != nil {
				t.Fatalf("RehydrateString(%q): %v", redacted, err)
			}
			if refinery.ContainsTokens(restored) {
				t.Errorf("re-hydrated output still contains a token (nested vault value): %q", restored)
			}
			if restored != c.input {
				t.Errorf("round trip mismatch:\n input:    %q\n redacted: %q\n restored: %q", c.input, redacted, restored)
			}
		})
	}
}
