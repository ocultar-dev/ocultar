package refinery

import (
	"bytes"
	"encoding/json"
	"regexp"
	"strings"

	"github.com/ocultar-dev/ocultar/vault"
)

// tokenRe matches OCULTAR vault tokens: the standard hash-based form
// [TYPE_hexhash16] (e.g. [PERSON_ab3c12ef1234abcd], [EMAIL_00fa9b12cc334455])
// and the Entity Registry's canonical form [TYPE_N] (e.g. [PERSON_1]), which
// DecryptToken resolves via the entity registry rather than AES decryption.
var tokenRe = regexp.MustCompile(`\[[A-Z_]+_(?:[0-9a-f]{16}|[0-9]+)\]`)

// RehydrateString scans s for vault tokens and replaces each with the
// original PII recovered from the vault. Tokens not found in the vault
// are left unchanged (safe fallback — they simply stay as redacted stubs).
//
// Lives here (not in pkg/proxy, where it originated) because it's a pure
// vault/crypto primitive built directly on DecryptToken, used by both
// apps/proxy and apps/sombra — pkg/gateway.Service wraps this for both.
func RehydrateString(v vault.Provider, masterKey []byte, s string) (string, error) {
	var firstErr error
	out := tokenRe.ReplaceAllStringFunc(s, func(tok string) string {
		plain, err := DecryptToken(v, masterKey, tok)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return tok
		}
		return plain
	})
	return out, firstErr
}

// RehydrateStringJSONEscaped is RehydrateString for text that is the *inside* of
// a JSON string literal, such as a streamed tool-call `function.arguments`
// fragment. Each decrypted value is JSON-escaped (quotes, backslashes, control
// characters) before substitution, so `{"org":"[ORG_x]"}` stays valid JSON
// when the original value is `Acme "North" \ Labs`.
func RehydrateStringJSONEscaped(v vault.Provider, masterKey []byte, s string) (string, error) {
	var firstErr error
	out := tokenRe.ReplaceAllStringFunc(s, func(tok string) string {
		plain, err := DecryptToken(v, masterKey, tok)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return tok
		}
		return jsonEscapeString(plain)
	})
	return out, firstErr
}

// jsonEscapeString returns s encoded as JSON string contents, without the
// surrounding quotes. HTML characters are left as-is (no \u003c noise).
func jsonEscapeString(s string) string {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s) // encoding a string cannot fail
	b := bytes.TrimSuffix(buf.Bytes(), []byte("\n"))
	return string(b[1 : len(b)-1])
}

// RehydrateInterface recursively walks a decoded JSON structure (as returned
// by json.Unmarshal into an interface{}) and re-hydrates every string value.
func RehydrateInterface(v vault.Provider, masterKey []byte, val interface{}) (interface{}, error) {
	switch typed := val.(type) {
	case string:
		return RehydrateString(v, masterKey, typed)
	case map[string]interface{}:
		out := make(map[string]interface{}, len(typed))
		for k, item := range typed {
			rehydrated, err := RehydrateInterface(v, masterKey, item)
			if err != nil {
				return nil, err
			}
			out[k] = rehydrated
		}
		return out, nil
	case []interface{}:
		out := make([]interface{}, len(typed))
		for i, item := range typed {
			rehydrated, err := RehydrateInterface(v, masterKey, item)
			if err != nil {
				return nil, err
			}
			out[i] = rehydrated
		}
		return out, nil
	default:
		return val, nil
	}
}

// ContainsTokens reports whether s contains at least one OCULTAR token.
func ContainsTokens(s string) bool {
	return tokenRe.MatchString(s)
}

// ContainsTokensInBody reports whether a raw byte slice contains any tokens,
// using a fast string search before invoking the full regex.
func ContainsTokensInBody(body []byte) bool {
	return strings.Contains(string(body), "[") && tokenRe.Match(body)
}
