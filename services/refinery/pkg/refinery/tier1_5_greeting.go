package refinery

import (
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Building blocks for the name patterns below.
const (
	// sameLineGap is white space that does not leave the line.
	sameLineGap = `[\t\f\v \x{00A0}\x{202F}]+`
	// wrapGap is white space with at most one line break: never a blank line.
	wrapGap = `(?:` + sameLineGap + `|[\t\f\v \x{00A0}\x{202F}]*\r?\n[\t\f\v \x{00A0}\x{202F}]*)`

	// nameWord is one capitalised word, in any script that has capitals: "Zoe",
	// "Dupré", "Jean-Loup", "O'Brannigan", "McTavish". It uses \p{Lu} and \p{Ll}
	// because a range such as [A-ZÀ-Ÿ] also contains lowercase accented letters.
	nameWord = `(?:\p{Lu}['’])?\p{Lu}\p{M}*\p{Ll}[\p{Ll}\p{M}]*(?:[-'’]?\p{Lu}\p{M}*\p{Ll}[\p{Ll}\p{M}]*|-\p{Ll}[\p{Ll}\p{M}]*)*`

	// A name stays on one line, so it cannot swallow the line below a signature.
	nameUpTo3  = `(` + nameWord + `(?:` + sameLineGap + nameWord + `){0,2})`
	name2To4   = `(` + nameWord + `(?:` + sameLineGap + nameWord + `){1,3})`
	closing    = `\b(?i:(?:best|kind|warm)` + sameLineGap + `regards|regards|best|cheers|sincerely|cordialement)[,.\-]*`
	blankLines = `[\t\f\v \x{00A0}\x{202F}]*(?:\r?\n[\t\f\v \x{00A0}\x{202F}]*){2,3}`
)

// The trigger words are scoped case-insensitive with (?i:...) rather than a
// blanket leading (?i): a global flag would also fold the capitalised-first-letter
// check in the capture groups, letting any lowercase word after a trigger (e.g.
// "call me at ...", "call the doctor at ...") match as a fake PERSON name.
var personNamePatterns = []*regexp.Regexp{
	// "Bonjour Zoe," — same line only. What follows on the next line is the body.
	regexp.MustCompile(`\b(?i:bonjour|hello|hi|dear)[,.\-]*` + sameLineGap + nameUpTo3),

	// "Regards, Jane" or "Cordialement,\nPaolo Petrov".
	regexp.MustCompile(closing + wrapGap + nameUpTo3),

	// "Cordialement,\n\nPaolo Petrov". After a blank line the next paragraph could
	// be anything, so the name must be alone on its line, or be at least two words
	// followed by a separator ("Paolo Petrov, Responsable qualité").
	regexp.MustCompile(`(?m)` + closing + blankLines + nameUpTo3 + `[\t ]*\r?$`),
	regexp.MustCompile(closing + blankLines + name2To4 + `[\t ]*[,;|–—-]`),

	// Self-introduction: "my name is Jane Doe".
	regexp.MustCompile(`\b(?i:my name is|i am|call me|this is)` + wrapGap + nameUpTo3),

	// Third-party mentions, two or more words: "where does John Galt live",
	// "tell me about Bob Jones", "contact Sarah Lee".
	regexp.MustCompile(`\b(?i:where(?:\s+does)?|who(?:\s+is)?|about|contact|find|email|call|meet)` + wrapGap + name2To4),
}

// nonPersonWords are words that show that a capitalised phrase names a team, a
// role or a department ("Layout Team", "Service Maintenance") and not a person.
// Keep it generic: no product names, and no word that is a common first or last name.
var nonPersonWords = func() map[string]bool {
	words := map[string]bool{}
	for _, w := range strings.Fields(`
		team teams group department division unit staff crew desk helpdesk office committee board
		support service services sales marketing engineering operations maintenance facilities
		security safety quality control customer customers client clients admin administrator
		project review meeting all everyone everybody colleagues
		équipe équipes groupe département direction pôle bureau atelier comité
		technique qualité contrôle sécurité production projet réunion tous toutes collègues
		equipo grupo departamento dirección oficina comité soporte servicio servicios ventas
		mantenimiento seguridad calidad proyecto reunión todos todas compañeros`) {
		words[w] = true
	}
	return words
}()

// span is a half-open byte range in the text it was found in.
type span struct{ start, end int }

// tier15GreetingShield catches names disclosed via salutations ("Regards, John"),
// self-introductions ("My name is Jane"), and third-party name mentions in
// interrogative sentences ("where does John Galt live"). Runs after phone/address
// parsing to avoid false-positive collisions with numeric fields.
func tier15GreetingShield(e *Refinery, refined, actor string) (string, error) {
	var found []span
	for _, re := range personNamePatterns {
		for _, m := range re.FindAllStringSubmatchIndex(refined, -1) {
			if s, ok := trimToPersonName(refined, span{m[2], m[3]}); ok {
				found = append(found, s)
			}
		}
	}
	return e.redactNames(refined, found, actor)
}

// trimToPersonName shortens a candidate to the part that is a person's name.
// ok is false when nothing is left.
func trimToPersonName(text string, s span) (span, bool) {
	// The patterns have no right-hand word boundary, because RE2's \b does not
	// know accented letters. Drop a last word that continues ("Zoe Abc1").
	for s.end > s.start && wordContinues(text, s.end) {
		s.end = s.start + len(dropLastWord(text[s.start:s.end]))
	}
	words := strings.Fields(text[s.start:s.end])
	for i, w := range words {
		if !nonPersonWords[strings.ToLower(w)] {
			continue
		}
		if i < 2 {
			return span{}, false // "Layout Team", "Service Maintenance"
		}
		for range words[i:] { // "Paolo Petrov Support": keep the name
			s.end = s.start + len(dropLastWord(text[s.start:s.end]))
		}
		break
	}
	return s, s.end > s.start
}

func dropLastWord(s string) string {
	i := strings.LastIndexFunc(s, unicode.IsSpace)
	if i < 0 {
		return ""
	}
	return strings.TrimRightFunc(s[:i], unicode.IsSpace)
}

// redactNames replaces the found spans, and every other whole-word occurrence of
// the same names, with PERSON tokens. All positions refer to text as passed in:
// they are collected first and the output is built in one pass, so a replacement
// can never shift the position of a later one.
func (e *Refinery) redactNames(text string, found []span, actor string) (string, error) {
	if len(found) == 0 {
		return text, nil
	}
	claimed := mergeSpans(found)

	names := make([]string, 0, len(claimed))
	for _, s := range claimed {
		names = append(names, text[s.start:s.end])
	}
	sort.SliceStable(names, func(i, j int) bool { return len(names[i]) > len(names[j]) })

	taken := append([]span{}, claimed...)
	for _, t := range tokenPattern.FindAllStringIndex(text, -1) {
		taken = append(taken, span{t[0], t[1]})
	}
	seen := map[string]bool{}
	for _, name := range names {
		if key := strings.ToLower(name); len(name) < 3 || seen[key] {
			continue
		} else {
			seen[key] = true
		}
		re, err := regexp.Compile(`(?i)` + regexp.QuoteMeta(strings.ToValidUTF8(name, "")))
		if err != nil {
			return "", err // fail closed: the name would stay visible
		}
		for _, m := range re.FindAllStringIndex(text, -1) {
			s := span{m[0], m[1]}
			if continuesWord(text, s.start) || wordContinues(text, s.end) || overlapsAny(s, taken) {
				continue
			}
			claimed = append(claimed, s)
			taken = append(taken, s)
		}
	}
	sort.Slice(claimed, func(i, j int) bool { return claimed[i].start < claimed[j].start })

	var out strings.Builder
	last := 0
	for _, s := range claimed {
		token, err := e.getOrSetSecureTokenLoc(text[s.start:s.end], "PERSON", "greeting", s.start, s.end, actor)
		if err != nil {
			return "", err
		}
		out.WriteString(text[last:s.start])
		out.WriteString(token)
		last = s.end
	}
	out.WriteString(text[last:])
	return out.String(), nil
}

// mergeSpans sorts spans and joins those that overlap.
func mergeSpans(spans []span) []span {
	sorted := append([]span{}, spans...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].start < sorted[j].start })
	var merged []span
	for _, s := range sorted {
		if n := len(merged); n > 0 && s.start < merged[n-1].end {
			merged[n-1].end = max(merged[n-1].end, s.end)
			continue
		}
		merged = append(merged, s)
	}
	return merged
}

func overlapsAny(s span, others []span) bool {
	for _, o := range others {
		if s.start < o.end && s.end > o.start {
			return true
		}
	}
	return false
}

// wordContinues reports whether the rune at i belongs to the same word as the
// text before it; continuesWord does the same for the rune just before i. Unlike
// RE2's \b they know accented letters.
func wordContinues(s string, i int) bool {
	r, size := utf8.DecodeRuneInString(s[i:])
	return size > 0 && isNameRune(r)
}

func continuesWord(s string, i int) bool {
	r, size := utf8.DecodeLastRuneInString(s[:i])
	return size > 0 && isNameRune(r)
}

func isNameRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}
