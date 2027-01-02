package refinery

import (
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/vault"
)

func TestGDPRComplianceHeuristics(t *testing.T) {
	config.InitDefaults()

	// Use a temporary file for the test vault to avoid DSN issues with :memory:
	tmpVault := "test_compliance_vault.db"
	v, err := vault.New(config.Global, tmpVault)
	if err != nil {
		t.Fatalf("Failed to create vault: %v", err)
	}
	defer v.Close()

	e, err := NewRefinery(v, []byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatalf("Failed to init refinery: %v", err)
	}

	testCases := []struct {
		desc     string
		input    string
		requires []string // Substrings that MUST NOT be present in refined output
	}{
		{
			desc:     "Greedy Neighborhood (Surname Proximity)",
			input:    "[PERSON_VIP_849b0f6c] LINDQVIST [PERSON_VIP_48666084]",
			requires: []string{"LINDQVIST"},
		},
		{
			desc:     "Multilingual Conjunction Linkage (ET)",
			input:    "SPECIMEN [PERSON_VIP_849b0f6c] LINDQVIST ET SAMPLETON",
			requires: []string{"LINDQVIST", "SAMPLETON"},
		},
		{
			desc:     "Professional Title Shield (DR)",
			input:    "X0000 DR EXEMPLAR VILLEFICTIVE 01/01",
			requires: []string{"DR", "EXEMPLAR", "VILLEFICTIVE"},
		},
		{
			desc:     "Semantic Scrubbing (Sensitive Life Event)",
			input:    "Copy divorce papers",
			requires: []string{"divorce"},
		},
		{
			desc:     "Possessive Case Names",
			input:    "Oscar's bday and groceries",
			requires: []string{"Oscar"},
		},
	}

	for _, tc := range testCases {
		t.Run(tc.desc, func(t *testing.T) {
			refined, err := e.RefineString(tc.input, "test-compliance", nil)
			if err != nil {
				t.Fatalf("RefineString failed: %v", err)
			}
			for _, req := range tc.requires {
				if strings.Contains(strings.ToLower(refined), strings.ToLower(req)) {
					t.Errorf("[%s] Exposure detected: found %q in result %q", tc.desc, req, refined)
				}
			}
		})
	}
}
