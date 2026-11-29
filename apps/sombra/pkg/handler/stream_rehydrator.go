package handler

import (
	"regexp"
	"strings"

	"github.com/ocultar-dev/ocultar/pkg/refinery"
	"github.com/ocultar-dev/ocultar/vault"
)

// Vault tokens have the form [TYPE_16hexchars], e.g. [PERSON_ab3c12ef4d5e6f70],
// or the Entity Registry's canonical form [TYPE_N], e.g. [PERSON_1]. Both
// regexes below are anchored to the start of the string for efficient use
// against the tail of the accumulated buffer.
var (
	// completeToken matches a fully-formed vault token at the start of a string.
	completeToken = regexp.MustCompile(`^\[[A-Z_]+_(?:[0-9a-f]{16}|[0-9]+)\]`)

	// incompleteToken matches text that looks like the opening of a vault token
	// but is not yet complete. Used to detect where to hold the buffer.
	// Matches: "[", "[PERSON", "[PERSON_", "[PERSON_ab3c12ef4d5e6f", "[PERSON_1"
	// Does NOT match: "[markdown text]", "[1234]" (no TYPE_ prefix after bracket)
	incompleteToken = regexp.MustCompile(`^\[[A-Z_]*(_(?:[0-9a-f]{0,16}|[0-9]+))?$`)
)

// SplitAtTokenBoundary splits s into:
//   - safe: text that contains no incomplete vault token — safe to rehydrate and emit
//   - hold: text at the end that might be the opening of a vault token spanning the
//     next chunk — must be held until more data arrives
//
// Exported for testing.
func SplitAtTokenBoundary(s string) (safe, hold string) {
	last := strings.LastIndex(s, "[")
	if last == -1 {
		return s, ""
	}
	tail := s[last:]

	// If the last '[' starts a COMPLETE token, everything is safe.
	if completeToken.MatchString(tail) {
		return s, ""
	}

	// If the tail looks like the opening of a vault token, hold it.
	if incompleteToken.MatchString(tail) {
		return s[:last], tail
	}

	// '[' is present but doesn't match vault token syntax (e.g. markdown).
	return s, ""
}

// StreamRehydrator accumulates upstream SSE text deltas and emits rehydrated
// text that is safe to forward to the client without exposing vault token syntax.
//
// Problem: a vault token like [PERSON_ab3c12ef4d5e6f70] may arrive split across
// multiple upstream chunks ("[PERSON_ab3c12" in one chunk, "ef4d5e6f70]" in the
// next). Emitting either half would expose raw vault syntax to the client.
//
// Solution: after each Push(), the largest safe prefix — everything up to the
// last '[' that could be the start of an incomplete token — is rehydrated and
// returned. The remainder is buffered until the next Push() or Flush().
type StreamRehydrator struct {
	vault      vault.Provider
	masterKey  []byte
	buf        strings.Builder
	jsonEscape bool
}

// NewStreamRehydrator creates a StreamRehydrator for plain-text deltas
// (`delta.content`). Exported for testing.
func NewStreamRehydrator(v vault.Provider, masterKey []byte) *StreamRehydrator {
	return &StreamRehydrator{vault: v, masterKey: masterKey}
}

// NewJSONArgumentsRehydrator creates a StreamRehydrator for deltas that are
// fragments of a JSON document, such as `delta.tool_calls[i].function.arguments`.
// Decrypted values are JSON-escaped so the reassembled arguments stay valid
// JSON even when the original PII contains quotes, backslashes or newlines.
// Use one instance per tool-call index.
func NewJSONArgumentsRehydrator(v vault.Provider, masterKey []byte) *StreamRehydrator {
	return &StreamRehydrator{vault: v, masterKey: masterKey, jsonEscape: true}
}

func (r *StreamRehydrator) rehydrate(s string) (string, error) {
	if r.jsonEscape {
		return refinery.RehydrateStringJSONEscaped(r.vault, r.masterKey, s)
	}
	return refinery.RehydrateString(r.vault, r.masterKey, s)
}

// newStreamRehydrator is the unexported alias used within the handler package.
func newStreamRehydrator(v vault.Provider, masterKey []byte) *StreamRehydrator {
	return NewStreamRehydrator(v, masterKey)
}

// Push accepts the next upstream delta. It returns the rehydrated text that is
// safe to emit now. Any incomplete vault token tail is held internally.
func (r *StreamRehydrator) Push(delta string) (string, error) {
	r.buf.WriteString(delta)
	safe, hold := SplitAtTokenBoundary(r.buf.String())
	r.buf.Reset()
	r.buf.WriteString(hold)
	if safe == "" {
		return "", nil
	}
	if r.vault == nil {
		return safe, nil // test/noop mode
	}
	return r.rehydrate(safe)
}

// Flush drains any remaining buffer at end-of-stream.
func (r *StreamRehydrator) Flush() (string, error) {
	remaining := r.buf.String()
	r.buf.Reset()
	if remaining == "" {
		return "", nil
	}
	if r.vault == nil {
		return remaining, nil // test/noop mode
	}
	return r.rehydrate(remaining)
}
