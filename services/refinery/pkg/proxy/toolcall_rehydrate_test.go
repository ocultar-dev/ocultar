package proxy

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"testing"

	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/pkg/refinery"
	"github.com/ocultar-dev/ocultar/vault"
)

func seedVaultToken(t *testing.T, v vault.Provider, masterKey []byte, entityType, plaintext string) string {
	t.Helper()
	hmacKey, err := refinery.DeriveHMACKey(masterKey)
	if err != nil {
		t.Fatalf("DeriveHMACKey: %v", err)
	}
	mac := hmac.New(sha256.New, hmacKey)
	mac.Write([]byte(plaintext))
	hash := hex.EncodeToString(mac.Sum(nil))
	tok := fmt.Sprintf("[%s_%s]", entityType, hash[:16])

	ct, err := refinery.Encrypt([]byte(plaintext), masterKey)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if _, err := v.StoreToken(hash, tok, ct); err != nil {
		t.Fatalf("StoreToken: %v", err)
	}
	return tok
}

// TestProxy_RehydrateBufferedToolCallArguments_JSONValidity proves whether
// apps/proxy's buffered JSON response re-hydrator (streamRehydrateJSON) preserves
// valid inner JSON inside OpenAI tool_calls[].function.arguments.
func TestProxy_RehydrateBufferedToolCallArguments_JSONValidity(t *testing.T) {
	config.InitDefaults()
	v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
	if err != nil {
		t.Fatalf("vault.New: %v", err)
	}
	t.Cleanup(func() { v.Close() })

	masterKey := []byte("01234567890123456789012345678901")
	eng, err := refinery.NewRefinery(v, masterKey)
	if err != nil {
		t.Fatalf("NewRefinery: %v", err)
	}
	h, err := NewHandler(eng, v, masterKey, "https://api.openai.com")
	if err != nil {
		t.Fatalf("NewHandler: %v", err)
	}

	plainTok := seedVaultToken(t, v, masterKey, "EMAIL", "jane.roe@example.com")
	quotedTok := seedVaultToken(t, v, masterKey, "ORGANIZATION", `Acme "North" \ Labs`)
	newlineTok := seedVaultToken(t, v, masterKey, "ADDRESS", "742 Evergreen Terrace\nApt 4B")

	cases := []struct {
		name      string
		innerArgs string
		wantKey   string
		wantVal   string
	}{
		{
			name:      "plain ASCII email inside tool_call function.arguments",
			innerArgs: fmt.Sprintf(`{"email":%q}`, plainTok),
			wantKey:   "email",
			wantVal:   "jane.roe@example.com",
		},
		{
			name:      "double quotes and backslash inside tool_call function.arguments",
			innerArgs: fmt.Sprintf(`{"org":%q}`, quotedTok),
			wantKey:   "org",
			wantVal:   `Acme "North" \ Labs`,
		},
		{
			name:      "newline inside tool_call function.arguments",
			innerArgs: fmt.Sprintf(`{"addr":%q}`, newlineTok),
			wantKey:   "addr",
			wantVal:   "742 Evergreen Terrace\nApt 4B",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			respObj := map[string]interface{}{
				"id":     "chatcmpl-test",
				"object": "chat.completion",
				"choices": []map[string]interface{}{{
					"index": 0,
					"message": map[string]interface{}{
						"role":    "assistant",
						"content": nil,
						"tool_calls": []map[string]interface{}{{
							"id":   "call_1",
							"type": "function",
							"function": map[string]interface{}{
								"name":      "lookup",
								"arguments": tc.innerArgs,
							},
						}},
					},
					"finish_reason": "tool_calls",
				}},
			}
			rawResp, err := json.Marshal(respObj)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}

			out, _, err := h.rehydrateBody(rawResp, "application/json")
			if err != nil {
				t.Fatalf("rehydrateBody: %v", err)
			}
			if !json.Valid(out) {
				t.Fatalf("outer HTTP response JSON is invalid: %s", string(out))
			}

			var decoded struct {
				Choices []struct {
					Message struct {
						ToolCalls []struct {
							Function struct {
								Arguments string `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
			}
			if err := json.Unmarshal(out, &decoded); err != nil {
				t.Fatalf("outer json.Unmarshal: %v", err)
			}
			inner := decoded.Choices[0].Message.ToolCalls[0].Function.Arguments
			if !json.Valid([]byte(inner)) {
				t.Fatalf("PROVEN GAP: inner function.arguments JSON became INVALID after rehydration: %s", inner)
			}
			var args map[string]string
			if err := json.Unmarshal([]byte(inner), &args); err != nil {
				t.Fatalf("inner json.Unmarshal(%q): %v", inner, err)
			}
			if args[tc.wantKey] != tc.wantVal {
				t.Errorf("%s = %q, want %q", tc.wantKey, args[tc.wantKey], tc.wantVal)
			}
		})
	}
}
