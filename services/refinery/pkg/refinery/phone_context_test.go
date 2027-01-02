package refinery

import (
	"strings"
	"testing"
)

func foundPhones(s string) []string {
	var out []string
	for _, m := range ParseAndReplacePhonesRaw(s) {
		out = append(out, s[m[0]:m[1]])
	}
	return out
}

// A clearly written, valid phone number is found whatever words appear earlier.
func TestPhones_ClearNumberIsFoundDespiteEarlierWords(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"standard", "Standard maintenance was done. Ring 415-555-0311.", "415-555-0311"},
		{"SEM", "SEM image attached (zoe@example.com, 415-555-0311)", "415-555-0311"},
		{"first name Sam", "Sam Okoro (sam@example.com, 415-555-0311)", "415-555-0311"},
		{"Rangel is not rang", "Lina Rangel, 415-555-0311", "415-555-0311"},
		{"Ibanez is not iban", "Lina Ibanez, 415-555-0311", "415-555-0311"},
		{"account manager", "Your account manager is Zoe, 415-555-0311.", "415-555-0311"},
		{"dots", "Reference WF-2301. Cell 415.555.0311", "415.555.0311"},
		{"country code", "Composite panel. +1 415 555 0311", "+1 415 555 0311"},
		{"leading 1", "Standard line 1-415-555-0311", "1-415-555-0311"},
		{"spaces after a cue", "Standard part. Phone: 415 555 0311", "415 555 0311"},
		{"French, standard means switchboard", "Standard : 01 42 68 53 00", "01 42 68 53 00"},
		{"French, vitesse", "Vitesse irrégulière. Joignable au 06 12 34 56 78.", "06 12 34 56 78"},
		{"French, compte rendu", "Compte rendu : moteur remplacé. 06.12.34.56.78", "06.12.34.56.78"},
		{"French, no separators", "Note de service, rappeler 0612345678", "0612345678"},
		{"French, country code", "Note : portable +33 6 12 34 56 78.", "+33 6 12 34 56 78"},
		{"French, country code, unallocated range", "Note : portable +33 6 39 98 00 00.", "+33 6 39 98 00 00"},
		{"plural is not the guard word", "Notes: 612 345 678", "612 345 678"},
		{"British", "Standard delivery. 020 7946 0958", "020 7946 0958"},
		{"Spanish after a cue", "Nota estándar. Standard. Móvil: 612 345 678", "612 345 678"},
		{"after a VAT number", "TVA FR 12 345 678 901. Tél. 01 42 68 53 00", "01 42 68 53 00"},
		{"after an IBAN label", "IBAN reçu. Contact : 06 12 34 56 78", "06 12 34 56 78"},
		{"CSV, no space after the comma", "Zoe,415-555-0311,75001", "415-555-0311"},
		{"HTML", "<td>415-555-0311</td>", "415-555-0311"},
		{"before an address in angle brackets", "Zoe 415-555-0311 <zoe@example.com>", "415-555-0311"},
		{"space then hyphen", "Ring 415 555-0311", "415 555-0311"},
		{"room number before it", "Standard room 204 415-555-0311", "415-555-0311"},
		{"postcode after it", "Note : 06 12 34 56 78 75001 Paris", "06 12 34 56 78"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := foundPhones(c.text)
			for _, g := range got {
				if g == c.want {
					return
				}
			}
			t.Errorf("want %q found in %q, got %q", c.want, c.text, got)
		})
	}
}

// An identifier label right next to the number, or a table of scores, still wins.
func TestPhones_IdentifiersAndTablesAreLeftAlone(t *testing.T) {
	cases := []struct{ name, text string }{
		{"SIRET", "SIRET 732 829 320 00074"},
		{"SIREN label on a phone-like number", "SIREN : 0612345678"},
		{"VAT", "No de TVA intracommunautaire : 01 23 45 67 89"},
		{"IBAN groups", "IBAN: DE89 3704 0044 0532 0130 00"},
		{"account with qualifier", "Compte bancaire n° 0612345678"},
		{"account of 13 digits", "compte 0612345678901"},
		{"fibre reference", "Référence prise fibre : 0123456789012"},
		{"subscriber", "Identifiant abonné : 0123456789"},
		{"English account number", "Account number: 415-555-0311"},
		{"ISO date", "Event on 2026-02-27 10 15 and after"},
		{"confidence interval", "Indice 93 114-127"},
		{"ratio with a decimal comma", "Quotient 12 34 56 78,12"},
		{"threshold", "Percentile 38 50 62 9.93 ≤25%"},
		{"clinical table", "Indice  Note composite  Rang percentile  Intervalle\n" +
			"Compréhension verbale 112 79 105 118\n" +
			"Raisonnement fluide 98 45 91 105\n" +
			"Mémoire de travail 103 58 96 109\n" +
			"Vitesse de traitement 95 37 87 104\n"},
		{"clinical table, English", "Subtest  Composite  Percentile  Interval\n" +
			"Verbal 108 70 101 114\nFluid 97 42 90 104\nSpeed 92 30 84 102\n"},
		{"table of two-digit scores", "Rang brut 01 12 23 34 45 56 67"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := foundPhones(c.text); len(got) != 0 {
				t.Errorf("misread as phone numbers: %q in %q", got, c.text)
			}
		})
	}
}

// Whole pipeline: the cases reported from real use.
func TestRefineString_PhoneAfterEverydayWord(t *testing.T) {
	for _, input := range []string{
		"Sam Okoro (sam@example.com, 415-555-0311)",
		"Standard SEM check done by Lina Rangel (lina@example.com, 415-555-0311)",
	} {
		out, err := newTestRefinery(&SpyScanner{}).RefineString(input, "test", nil)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(out, "0311") || !strings.Contains(out, "[PHONE_") {
			t.Errorf("phone number still visible: %q", out)
		}
	}
}
