package refinery

import (
	"regexp"
	"sort"
	"strings"

	"github.com/nyaruka/phonenumbers"
)

// A number written the way people write phone numbers is redacted whatever words
// appear earlier in the text. Only evidence right next to it can veto it: an
// identifier label directly before it, or more digits attached to it.
// Everything less clear goes through the cautious 600-byte guard in phone_parser.go.

var (
	// 415-555-0311, 415.555.0311, (415) 555-0311, 415 555-0311, 1-415-555-0311.
	// All-space groups (415 555 0311) also occur in tables, so they need a cue.
	clearNorthAmericanRe = regexp.MustCompile(`(?:\b1[ .\-]?)?(?:\(\d{3}\) ?|\b\d{3}[ .\-])\d{3}[.\-]\d{4}\b`)
	// 06 12 34 56 78, 06.12.34.56.78, 06-12-34-56-78, 0612345678, +33 6 12 34 56 78.
	clearFrenchRe = regexp.MustCompile(`(?:\b0|(?:\+|\b00)33 ?(?:\(0\) ?)?)[1-9](?:(?: \d{2}){4}|(?:\.\d{2}){4}|(?:-\d{2}){4}|\d{8})\b`)
	// 020 7946 0958, 0161 496 0000, 07700 900123.
	clearBritishRe = regexp.MustCompile(`\b0(?:\d{2} \d{4} \d{4}|\d{3} \d{3} \d{4}|\d{4} \d{6})\b`)
	// +33 6 12 34 56 78, 0033 6 12 34 56 78, +1 415 555 0311, +33 (0)4 ...
	clearInternationalRe = regexp.MustCompile(`(?:\+|\b00) ?[1-9](?:[ .\-()]*\d){7,14}`)

	// Digits or letters attached to the candidate: it is part of something longer.
	attachedBeforeRe = regexp.MustCompile(`(?:\d[.\-/]?|[\p{L}_]-?)$`)
	attachedAfterRe  = regexp.MustCompile(`^(?:[.\-/]?\d|[\p{L}_]|\s*[%≤≥])`)
	// A sixth two-digit group: a row of numbers, not a French phone number.
	pairBeforeRe = regexp.MustCompile(`(?:^|\D)\d{2}[ .\-]$`)
	pairAfterRe  = regexp.MustCompile(`^[ .\-]\d{2}(?:\D|$)`)

	// An identifier label directly before the candidate, with at most a few known
	// qualifiers in between: "Compte bancaire n° ", "Account number: ", "SIREN : ".
	identifierLabelRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` +
		`tva|vat|siret|siren|iban|fibre|fiber|r[eé]f[eé]rence|identifiant|abonn[eé]|account|compte|` +
		`rang|percentile|brut|quotient|composite|subtest` +
		`)(?:\s+(?:n[°ºo]|no|num[eé]ro|number|num|id|is|est|de|du|la|le|client|bancaire|bank|` +
		`intracommunautaire|prise|fibre|fiber|abonn[eé]|commande|dossier|facture|pi[eè]ce|brut)\.?)*\s*[:#=]?\s*$`)

	// A word that announces a phone number, with no digit between it and the candidate.
	phoneAnnouncedRe = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` +
		`t[eé]l|(?:t[eé]l[eé])?phone|tel[eé]fono|telefon|mobile|m[oó]vil|portable|cell|gsm|fax|` +
		`joignable|joindre|rappeler|appeler|appelez|contact|contacter|call|llamar` +
		`)(?:[^\p{L}\p{N}][^\d\n]{0,24})?$`)
)

// clearPhoneSpans returns the clearly written phone numbers in input, in order.
func clearPhoneSpans(input string) [][]int {
	var spans [][]int
	add := func(re *regexp.Regexp, accept func(start, end int) int) {
		for _, m := range re.FindAllStringIndex(input, -1) {
			end := accept(m[0], m[1])
			if end == 0 || attachedAfterRe.MatchString(input[end:]) ||
				identifierLabelRe.MatchString(lineBefore(input, m[0])) {
				continue
			}
			spans = append(spans, []int{m[0], end})
		}
	}
	add(clearNorthAmericanRe, func(start, end int) int {
		if attachedBeforeRe.MatchString(lineBefore(input, start)) || !isValidPhone(input[start:end], "US") {
			return 0
		}
		return end
	})
	// The format alone is enough here, as libphonenumber rejects ranges that are
	// not allocated yet, and a missed number is worse than a masked one.
	add(clearFrenchRe, func(start, end int) int {
		before := lineBefore(input, start)
		if attachedBeforeRe.MatchString(before) || pairBeforeRe.MatchString(before) || pairAfterRe.MatchString(input[end:]) {
			return 0
		}
		return end
	})
	add(clearBritishRe, func(start, end int) int {
		if attachedBeforeRe.MatchString(lineBefore(input, start)) || !isValidPhone(input[start:end], "GB") {
			return 0
		}
		return end
	})
	add(clearInternationalRe, func(start, end int) int {
		if input[start] == '0' && strings.TrimRight(lineBefore(input, start), " 0123456789") != strings.TrimRight(lineBefore(input, start), " ") {
			return 0 // "00" inside a row of digit groups
		}
		return validPhoneEnd(input, start, end, "")
	})
	return joinSpans(spans)
}

// lineBefore returns up to 80 bytes of the current line before pos.
func lineBefore(input string, pos int) string {
	before := input[max(0, pos-80):pos]
	return before[strings.LastIndexByte(before, '\n')+1:]
}

func isValidPhone(s string, regions ...string) bool {
	normalized := trunkPrefixRe.ReplaceAllString(s, "")
	if strings.HasPrefix(normalized, "00") {
		normalized = "+" + strings.TrimLeft(normalized[2:], " ")
	}
	for _, region := range regions {
		if num, err := phonenumbers.Parse(normalized, region); err == nil && phonenumbers.IsValidNumber(num) {
			return true
		}
	}
	return false
}

// validPhoneEnd drops trailing digit groups, such as a postcode after the number,
// until the rest is valid. It returns 0 when nothing valid is left.
func validPhoneEnd(input string, start, end int, regions ...string) int {
	for end > start {
		if isValidPhone(input[start:end], regions...) {
			return end
		}
		cut := strings.LastIndexAny(input[start:end], " .-()")
		if cut <= 0 {
			return 0
		}
		end = start + len(strings.TrimRight(input[start:start+cut], " .-()"))
	}
	return 0
}

// joinSpans sorts spans and joins those that overlap.
func joinSpans(spans [][]int) [][]int {
	sort.Slice(spans, func(i, j int) bool { return spans[i][0] < spans[j][0] })
	var out [][]int
	for _, s := range spans {
		if n := len(out); n > 0 && s[0] < out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], s[1])
			continue
		}
		out = append(out, []int{s[0], s[1]})
	}
	return out
}
