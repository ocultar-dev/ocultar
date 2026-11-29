package refinery

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/vault"
)

func newBase64TestRefinery(t *testing.T) (*Refinery, vault.Provider, []byte) {
	t.Helper()
	v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
	if err != nil {
		t.Fatalf("vault.New: %v", err)
	}
	t.Cleanup(func() { v.Close() })
	config.InitDefaults()
	masterKey := []byte("01234567890123456789012345678901")
	eng, err := NewRefinery(v, masterKey)
	if err != nil {
		t.Fatalf("NewRefinery: %v", err)
	}
	return eng, v, masterKey
}

func TestTier01Base64_RoundTripPreservesUnmodifiedSpans(t *testing.T) {
	cases := []struct {
		name           string
		input          string
		wantTokenPref  string // non-empty if PII must be tokenized
		mustNotContain string // raw PII that must not appear in refined output
	}{
		{
			name:           "unspaced French IBAN (27 chars)",
			input:          "IBAN FR7630006000011234567890189",
			wantTokenPref:  "[IBAN_",
			mustNotContain: "FR7630006000011234567890189",
		},
		{
			name:           "unspaced German IBAN (22 chars)",
			input:          "Transfer to DE89370400440532013000 please",
			wantTokenPref:  "[IBAN_",
			mustNotContain: "DE89370400440532013000",
		},
		{
			name:  "Spanish DNI in sentence",
			input: "Documento DNI 12345678Z registrado",
		},
		{
			name:  "Spanish NIE in sentence",
			input: "Residencia NIE X1234567L confirmada",
		},
		{
			name:  "Italian codice fiscale (16 chars)",
			input: "Codice fiscale RSSMRA85M01H501Z verificato",
		},
		{
			name:  "long synthetic alphanumeric reference (27 chars, non-PII)",
			input: "Reference code OrderReference20261128XYZ99",
		},
		{ //nolint:gosec // synthetic test credential, not a real token
			name:           "synthetic GitHub token",
			input:          "token: ghp_1234567890abcdef1234567890abcdef1234",
			wantTokenPref:  "[",
			mustNotContain: "ghp_1234567890abcdef1234567890abcdef1234",
		},
		{
			name:           "synthetic AWS-style key assignment",
			input:          "secret=AbCdEfGhIjKlMnOpQrStUvWxYz123456",
			wantTokenPref:  "[",
			mustNotContain: "AbCdEfGhIjKlMnOpQrStUvWxYz123456",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng, v, masterKey := newBase64TestRefinery(t)

			refined, err := eng.RefineString(tc.input, "test-actor", nil)
			if err != nil {
				t.Fatalf("RefineString(%q): %v", tc.input, err)
			}
			if tc.wantTokenPref != "" && !strings.Contains(refined, tc.wantTokenPref) {
				t.Errorf("RefineString(%q) = %q; want token prefix %q", tc.input, refined, tc.wantTokenPref)
			}
			if tc.mustNotContain != "" && strings.Contains(refined, tc.mustNotContain) {
				t.Errorf("RefineString(%q) leaked raw PII %q in %q", tc.input, tc.mustNotContain, refined)
			}

			rehydrated, err := RehydrateString(v, masterKey, refined)
			if err != nil {
				t.Fatalf("RehydrateString(%q): %v", refined, err)
			}
			if rehydrated != tc.input {
				t.Errorf("round trip mismatch:\n  input:      %q\n  refined:    %q\n  rehydrated: %q", tc.input, refined, rehydrated)
			}
		})
	}
}

func TestTier01Base64_JSONFieldIBANRoundTrip(t *testing.T) {
	eng, v, masterKey := newBase64TestRefinery(t)

	payload := map[string]interface{}{
		"iban": "FR7630006000011234567890189",
		"ref":  "OrderRefAlphaBetaGammaDelta99",
	}

	refinedAny, err := eng.ProcessInterface(payload, "test-actor")
	if err != nil {
		t.Fatalf("ProcessInterface: %v", err)
	}
	refinedMap := refinedAny.(map[string]interface{})
	ibanVal := refinedMap["iban"].(string)
	if !strings.Contains(ibanVal, "[IBAN_") {
		t.Errorf("expected JSON iban field to be tokenized as [IBAN_...], got %q", ibanVal)
	}
	if refinedMap["ref"].(string) != "OrderRefAlphaBetaGammaDelta99" {
		t.Errorf("non-PII alphanumeric ref was corrupted: got %q", refinedMap["ref"])
	}

	rehydratedAny, err := RehydrateInterface(v, masterKey, refinedMap)
	if err != nil {
		t.Fatalf("RehydrateInterface: %v", err)
	}
	rehydratedMap := rehydratedAny.(map[string]interface{})
	if rehydratedMap["iban"].(string) != "FR7630006000011234567890189" {
		t.Errorf("JSON IBAN round trip corrupted: got %q, want %q", rehydratedMap["iban"], "FR7630006000011234567890189")
	}
}

func TestTier01Base64_EvasionDetectionPreserved(t *testing.T) {
	cases := []struct {
		name         string
		rawPayload   string
		useRawB64    bool
		leakedSecret string
	}{
		{
			name:         "padded base64 email",
			rawPayload:   "contact alice.smith@example.com now",
			useRawB64:    false,
			leakedSecret: "alice.smith@example.com",
		},
		{
			name:         "unpadded raw base64 SSN",
			rawPayload:   "employee SSN 123-45-6789",
			useRawB64:    true,
			leakedSecret: "123-45-6789",
		},
		{
			name:         "padded base64 JSON with email",
			rawPayload:   `{"email":"bob.jones@example.org","note":"urgent"}`,
			useRawB64:    false,
			leakedSecret: "bob.jones@example.org",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			eng, _, _ := newBase64TestRefinery(t)

			var encoded string
			if tc.useRawB64 {
				encoded = base64.RawStdEncoding.EncodeToString([]byte(tc.rawPayload))
			} else {
				encoded = base64.StdEncoding.EncodeToString([]byte(tc.rawPayload))
			}

			input := "payload: " + encoded
			refined, err := eng.RefineString(input, "test-actor", nil)
			if err != nil {
				t.Fatalf("RefineString: %v", err)
			}
			if refined == input {
				t.Fatalf("expected Base64-encoded PII to be modified, got unchanged %q", refined)
			}

			outB64 := strings.TrimPrefix(refined, "payload: ")
			decoded, err := decodeBase64(outB64)
			if err != nil {
				t.Fatalf("refined output %q is not valid base64: %v", outB64, err)
			}
			decodedStr := string(decoded)
			if strings.Contains(decodedStr, tc.leakedSecret) {
				t.Errorf("decoded refined output still contains raw PII %q: %q", tc.leakedSecret, decodedStr)
			}
			if !strings.Contains(decodedStr, "[") {
				t.Errorf("expected vault token in decoded refined output, got %q", decodedStr)
			}
		})
	}
}
