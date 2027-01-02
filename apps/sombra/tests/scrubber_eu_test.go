package connector_test

import (
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/apps/sombra/pkg/scrubber"
	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/vault"
)

// newTestScrubber creates an in-memory vault-backed scrubber for testing.
func newTestScrubber(t *testing.T) *scrubber.Scrubber {
	t.Helper()
	config.InitDefaults()
	v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
	if err != nil {
		t.Fatalf("vault init: %v", err)
	}
	t.Cleanup(func() { v.Close() })
	key := make([]byte, 32)
	sc, err := scrubber.New(v, key)
	if err != nil {
		t.Fatalf("scrubber init: %v", err)
	}
	return sc
}

// assertRedacted checks that original PII is not present in output.
func assertRedacted(t *testing.T, output, pii, caseName string) {
	t.Helper()
	if strings.Contains(output, pii) {
		t.Errorf("[%s] PII not redacted — found %q in:\n%s", caseName, pii, output)
	}
}

// assertTokenPresent checks that a token type is present.
func assertTokenPresent(t *testing.T, output, tokenType, caseName string) {
	t.Helper()
	if !strings.Contains(output, "["+tokenType+"_") {
		t.Errorf("[%s] expected token [%s_...] not found in:\n%s", caseName, tokenType, output)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 1 — IBAN / BIC / Creditor Refs
// ─────────────────────────────────────────────────────────────

func TestPass1_IBAN(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"French IBAN", "IBAN: FR7630006000011234567890189", "FR7630006000011234567890189"},
		{"German IBAN", "Konto IBAN DE89370400440532013000", "DE89370400440532013000"},
		{"Luxembourg creditor ID", "LU03ZZZ0000000000000000011", "LU03ZZZ0000000000000000011"},
		{"Spanish IBAN", "IBAN ES9121000418450200051332", "ES9121000418450200051332"},
		{"Italian IBAN", "IT60X0542811101000000123456", "IT60X0542811101000000123456"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
		assertTokenPresent(t, out, "IBAN", tc.name)
	}
}

func TestPass1_CreditorRef(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"French creditor ref", "FR72ZZZ123456", "FR72ZZZ123456"},
		{"French tax ref", "FR11ZZZ111111", "FR11ZZZ111111"},
		{"French utility ref", "FR22ZZZ222222", "FR22ZZZ222222"},
		{"French ERE ref", "FR33ERE333333", "FR33ERE333333"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 2 — Account numbers with EU label prefixes
// ─────────────────────────────────────────────────────────────

func TestPass2_AccountLabels(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"French 'n°' format", "Compte de Dépôt n° 10203040506", "10203040506"},
		{"English account_number:", "account_number: 883726194", "883726194"},
		{"German Konto-Nr (dash)", "Konto-Nr 12345678901", "12345678901"},
		{"Spanish número de cuenta", "número de cuenta 00490001512310001234", "00490001512310001234"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
		assertTokenPresent(t, out, "ACCOUNT_NUMBER", tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 3 — Wire-transfer person names
// ─────────────────────────────────────────────────────────────

func TestPass3_WireTransferNames(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"French VIR INST vers", "VIR INST vers Marta Sampleton Groceries", "Marta Sampleton"},
		{"French WEB MONSIEUR", "WEB MONSIEUR Specimen Lindqvist repayment", "Specimen"},
		{"French DE MADAME", "DE MADAME Lindqvist Nora birthday gift", "Lindqvist"},
		// German wire transfers use the same VIR/WEB pattern via SEPA, not ÜBERWEISUNG literal
		{"French DE MONSIEUR (German sender)", "DE MONSIEUR Otto Beispiel Miete", "Otto Beispiel"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 4 — Terminal vendor personal names
// ─────────────────────────────────────────────────────────────

func TestPass4_TerminalVendorNames(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"SumUp mixed case", "SumUp *Marta Sampleton Ville Exemple", "Marta Sampleton"},
		{"SUMUP uppercase", "SUMUP *OSCAR SPECIMEN", "OSCAR SPECIMEN"},
		{"Zettle", "ZETTLE_*PROVA ROSANNA VENEZIA", "PROVA ROSANNA"},
		{"Square", "SQ *NORA BIJOUX PARIS", "NORA BIJOUX"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 5 — Article 9 Health data
// ─────────────────────────────────────────────────────────────

func TestPass5_Art9Health(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name    string
		input   string
		keyword string
	}{
		{"French pharmacy", "PAIEMENT PHARMACIE DU CENTRE LILLE 10.00", "PHARMACIE"},
		{"French C.P.A.M.", "C.P.A.M. DE L EXEMPLE 100200300400 10.00", "C.P.A.M."},
		{"English clinic", "CLINIQUE DES LILAS reference 100200", "CLINIQUE"},
		{"Anesthesiology", "ANESTHESIE CLIN EXEMPLE 20.00", "ANESTHESIE"},
		{"German Apotheke", "APOTHEKE AM MARKT BERLIN 12.50", "APOTHEKE"},
		{"Spanish Farmacia", "FARMACIA CENTRAL MADRID 8.90", "FARMACIA"},
		{"Mutual health insurer", "MUTUELLE EXEMPLE 10020030 SOIN 30.00", "MUTUELLE"},
		{"Psychologist", "PSYCHOLOGUE CABINET DR EXEMPLE 40.00", "PSYCHOLOGUE"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.keyword, tc.name)
		if !strings.Contains(out, "[ART9_HEALTH_RECORD]") {
			t.Errorf("[%s] expected [ART9_HEALTH_RECORD] tag in output: %s", tc.name, out)
		}
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 6 — Transfer memo free-text
// ─────────────────────────────────────────────────────────────

func TestPass6_MemoFreeText(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		memo  string
	}{
		{"Divorce proceedings", "VIR INST vers Nora Exemplar Copy divorce papers", "divorce papers"},
		{"Personal note", "VIR INST vers Oscar Otto Spe Museum visit tickets", "Museum visit tickets"},
		// Birthday: WEB MONSIEUR prefix — note 'bday' is word #4 after beneficiary words,
		// captured in the memo tail by the regex
		{"Birthday reference", "VIR INST vers Oscar Spe Nora bday and groceries", "bday"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.memo, tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Pass 7 — Tax reference codes
// ─────────────────────────────────────────────────────────────

func TestPass7_TaxRefs(t *testing.T) {
	sc := newTestScrubber(t)
	cases := []struct {
		name  string
		input string
		pii   string
	}{
		{"French withholding ref", "NNFR72ZZZ1234561A22B3C444444PAS5D", "NNFR72ZZZ1234561A22B3C444444PAS5D"},
	}
	for _, tc := range cases {
		out, err := sc.Prescrub(tc.input)
		if err != nil {
			t.Fatalf("[%s] scrub error: %v", tc.name, err)
		}
		assertRedacted(t, out, tc.pii, tc.name)
	}
}

// ─────────────────────────────────────────────────────────────
// Integration — invented bank statement snippet
// ─────────────────────────────────────────────────────────────

// TestTokensAreHMACKeyedPerDeployment confirms scrubber-minted tokens are
// derived from the deployment's master key (HMAC-SHA256), not a fixed,
// unkeyed hash — the same input PII must tokenize differently under two
// different master keys, matching refinery.Refinery's tokenization guarantee.
func TestTokensAreHMACKeyedPerDeployment(t *testing.T) {
	config.InitDefaults()
	const iban = "FR7630006000011234567890189"

	tokenFor := func(t *testing.T, key []byte) string {
		t.Helper()
		v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
		if err != nil {
			t.Fatalf("vault init: %v", err)
		}
		t.Cleanup(func() { v.Close() })
		sc, err := scrubber.New(v, key)
		if err != nil {
			t.Fatalf("scrubber init: %v", err)
		}
		out, err := sc.Prescrub(iban)
		if err != nil {
			t.Fatalf("prescrub: %v", err)
		}
		return out
	}

	keyA := make([]byte, 32)
	keyB := make([]byte, 32)
	keyB[0] = 0xFF

	tokenA := tokenFor(t, keyA)
	tokenB := tokenFor(t, keyB)
	tokenA2 := tokenFor(t, keyA)

	if tokenA != tokenA2 {
		t.Errorf("same master key should produce identical tokens, got %q vs %q", tokenA, tokenA2)
	}
	if tokenA == tokenB {
		t.Errorf("different master keys must produce different tokens for the same PII value, got identical %q for both", tokenA)
	}
}

func TestIntegration_BankStatement(t *testing.T) {
	sc := newTestScrubber(t)
	input := `
Compte de Dépôt n° 10203040506
VIREMENT EN VOTRE FAVEUR
ACME SPECIMEN LINDQVIST O
: 1,000.00

VIREMENT EMIS
VIR INST vers Marta Sampleton Oscar Specimen Picnic
: 100.00

PRELEVEMENT
C.P.A.M. DE L EXEMPLE 100200300400
: 10.00

VIREMENT EMIS
VIR INST vers Nora Exemplar Copy divorce papers.
: 20.00

PRELEVEMENT
NNFR72ZZZ1234561A22B3C444444PAS5D
FR11ZZZ111111
: 20.00

SUMUP *MARTA SAMPLETON VILLE EXEMPLE
: 5.00

PAIEMENT
LU94ZZZ0000000000000000022
1ABC234DE5FGH
: 30.00
`
	out, err := sc.Prescrub(input)
	if err != nil {
		t.Fatalf("prescrub error: %v", err)
	}

	noLeaks := []struct {
		pii  string
		desc string
	}{
		{"10203040506", "account number"},
		{"Marta Sampleton", "third-party name"},
		{"divorce papers", "sensitive memo"},
		{"100200300400", "health insurance ref"},
		{"NNFR72ZZZ1234561A22B3C444444PAS5D", "tax reference"},
		{"LU94ZZZ0000000000000000022", "creditor ID"},
		// Note: 1ABC234DE5FGH is a 13-char merchant token — not a valid BIC or IBAN,
		// not personally identifiable, acceptable to leave unredacted at scrubber level.
		{"Marta Sampleton", "SumUp vendor name"},
	}

	for _, tc := range noLeaks {
		if strings.Contains(out, tc.pii) {
			t.Errorf("LEAK [%s]: %q still present in output", tc.desc, tc.pii)
		}
	}

	// Art. 9 flag must be present
	if !strings.Contains(out, "[ART9_HEALTH_RECORD]") {
		t.Error("Art. 9 health record tag missing from C.P.A.M. transaction")
	}

	t.Logf("Prescrubbed output:\n%s", out)
}
