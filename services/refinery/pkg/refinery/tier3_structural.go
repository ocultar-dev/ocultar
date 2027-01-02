package refinery

import (
	"regexp"
	"strings"
)

// Generalized Multilingual Heuristics (Phase 1)
var conjunctionRegex = regexp.MustCompile(`(?i)\b(ET|AND|Y|UND|CON|WITH|&)\b`)
var profTitleRegex = regexp.MustCompile(`(?i)\b(DR|DOCTEUR|PROF|MME|MLLE|SR|SRA|HR|FR|MAÎTRE|AVOCAT)\b`)
var capitalizedWordRegex = regexp.MustCompile(`\b[A-ZÀ-Ÿ][A-ZÀ-Ÿa-zà-ÿ\-]{1,20}\b`)
var possessiveRegex = regexp.MustCompile(`(?i)\b[A-ZÀ-Ÿ][a-zà-ÿ\-]{1,20}['’]s\b`)
var semanticTriggerRegex = regexp.MustCompile(`(?i)\b(DIVORCE|MARIAGE|WEDDING|AVOCAT|LAWYER|HOSPITAL|CLINIQUE|TREATMENT|TRAITEMENT|CAMPAIGN|POLITICAL|CAMPAGNE|PEA)\b`)

// expandableTokenTypes are the free-form, name-like entity classes whose spans
// can be split across adjacent words ("[PERSON_x] et Muller"). Structured
// identifiers (EMAIL, SSN, IBAN, PHONE, CREDIT_CARD, secrets...) are
// self-delimiting, so greedy expansion would only swallow unrelated words
// ("[EMAIL_x] and SSN") into the token.
var expandableTokenTypes = map[string]bool{
	"PERSON": true, "PERSON_VIP": true, "PERSON_FOUNDER": true,
	"HEALTH_ENTITY": true, "PROTECTED_ENTITY": true,
	"ORGANIZATION": true, "ORG": true, "LOCATION": true, "ADDRESS": true,
}

// tokenEntityType returns the full entity type of a vault token, e.g.
// "[PERSON_VIP_0123456789abcdef]" -> "PERSON_VIP", "[PERSON_1]" -> "PERSON".
func tokenEntityType(token string) string {
	inner := strings.Trim(token, "[]")
	if i := strings.LastIndex(inner, "_"); i > 0 {
		return inner[:i]
	}
	return inner
}

// redactTitledNames replaces "[TITLE] [CAPITALIZED_NAME]..." with one token that
// covers the title and the name. Each title is paired with the words that follow
// it on its own line, by position and not by searching for the title's text.
func (e *Refinery) redactTitledNames(input, actor string) (string, error) {
	var out strings.Builder
	last := 0
	for _, m := range profTitleRegex.FindAllStringIndex(input, -1) {
		if m[0] < last {
			continue // already covered by the previous name
		}
		line := input[m[1]:]
		if i := strings.IndexAny(line, "\r\n"); i >= 0 {
			line = line[:i]
		}
		end, offset := m[1], 0
		for _, word := range strings.Fields(line) {
			if !capitalizedWordRegex.MatchString(word) {
				break
			}
			offset += strings.Index(line[offset:], word) + len(word)
			end = m[1] + len(strings.TrimRight(line[:offset], ".,;:!?"))
		}
		if end == m[1] {
			continue // a title without a name
		}
		token, err := e.getOrSetSecureToken(input[m[0]:end], "HEALTH_ENTITY", "structural", actor)
		if err != nil {
			return "", err
		}
		out.WriteString(input[last:m[0]])
		out.WriteString(token)
		last = end
	}
	out.WriteString(input[last:])
	return out.String(), nil
}

// applyStructuralHeuristics executes generalized rules for entity expansion and linkages.
func (e *Refinery) applyStructuralHeuristics(input string, actor string) (string, error) {
	refined := input

	// 1. Semantic Scrubbing: [TRIGGER] [SUBJECT]
	// Done first to ensure it runs even if no tokens are present.
	refined, _ = replaceAllStringFuncErr(semanticTriggerRegex, refined, func(match string) (string, error) {
		// Redact the trigger itself to hide the sensitive category
		return e.getOrSetSecureToken(match, "SENSITIVE_EVENT", "structural", actor)
	})

	// 2. Professional Shield: [TITLE] [CAPITALIZED_NAME]
	refined, err := e.redactTitledNames(refined, actor)
	if err != nil {
		return "", err
	}

	// 3. Possessive Catch: [CAPITALIZED_WORD]'s
	refined, _ = replaceAllStringFuncErr(possessiveRegex, refined, func(match string) (string, error) {
		return e.getOrSetSecureToken(match, "PERSON", "structural", actor)
	})

	// 4. Greedy Neighborhood & Conjunctions: [TOKEN] [CONJUNCTION] [CAPITALIZED_NAME]
	tokens := tokenPattern.FindAllStringIndex(refined, -1)
	if len(tokens) == 0 {
		return refined, nil
	}

	var out strings.Builder
	lastPos := 0
	for i := 0; i < len(tokens); i++ {
		t := tokens[i]
		start, end := t[0], t[1]
		if start < lastPos {
			continue // Already processed in an expanded token
		}

		out.WriteString(refined[lastPos:start])

		currentToken := refined[start:end]
		lookaheadEnd := end

		// Iterative Greedy Expansion (name-like entities only)
		for expandableTokenTypes[tokenEntityType(currentToken)] {
			remaining := refined[lookaheadEnd:]
			words := strings.Fields(remaining)
			if len(words) == 0 {
				break
			}

			firstWord := words[0]
			// strings.Fields treats a newline as just another space, so without this
			// check the expansion happily jumps across a blank line and merges the
			// entity with the NEXT paragraph's first capitalized word (e.g. a name at
			// the end of a page footer swallowing "Copyright" from the boilerplate two
			// lines down). A real multi-word name or "[TOKEN] ET SURNAME" conjunction
			// always sits on the same physical line, so any newline in the gap means
			// this is a different, unrelated line — stop instead of expanding into it.
			if strings.Contains(remaining[:strings.Index(remaining, firstWord)], "\n") {
				break
			}
			expandedThisTurn := false

			// Case A: Conjunction linkage (e.g. [TOKEN] ET MULLER)
			if conjunctionRegex.MatchString(firstWord) && len(words) > 1 && capitalizedWordRegex.MatchString(words[1]) && !isBlockedSLMLabel(words[1]) {
				lookaheadEnd += strings.Index(remaining, words[1]) + len(words[1])
				expandedThisTurn = true
			} else if (capitalizedWordRegex.MatchString(firstWord) || possessiveRegex.MatchString(firstWord)) && !isBlockedSLMLabel(firstWord) {
				// Case B: Direct surname proximity or possessive. Structural labels
				// (Date, Note, Total...) are capitalized just like a real surname when
				// they sit right after a name with no punctuation between them (e.g.
				// flattened PDF form layout: "Marta Sampleton Date d'administration") —
				// without this guard the label gets swallowed into the entity span and
				// disappears from the output instead of staying as visible structure.
				lookaheadEnd += strings.Index(remaining, firstWord) + len(firstWord)
				expandedThisTurn = true
			}

			if !expandedThisTurn {
				break
			}
		}

		if lookaheadEnd > end {
			// Expansion occurred
			expandedPII := refined[start:lookaheadEnd]
			// The span still contains the inner token. Vault its plaintext instead,
			// otherwise re-hydration returns "[PERSON_x] et Muller" and leaks a raw
			// token. If an inner token can't be resolved (e.g. token-shaped text the
			// caller typed), keep the span as-is: it is still fully redacted.
			if plain, derr := RehydrateString(e.Vault, e.MasterKey, expandedPII); derr == nil {
				expandedPII = plain
			}
			piiType := strings.Split(strings.Trim(currentToken, "[]"), "_")[0]
			newToken, err := e.getOrSetSecureToken(expandedPII, piiType, "structural", actor)
			if err != nil {
				return "", err
			}
			out.WriteString(newToken)
			lastPos = lookaheadEnd
		} else {
			out.WriteString(currentToken)
			lastPos = end
		}
	}
	out.WriteString(refined[lastPos:])
	return out.String(), nil
}
