package connector_test

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/ocultar-dev/ocultar/apps/sombra/pkg/handler"
	"github.com/ocultar-dev/ocultar/apps/sombra/pkg/router"
	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/pkg/refinery"
	"github.com/ocultar-dev/ocultar/vault"
)

func newStreamingTestEnv(t *testing.T) (*refinery.Refinery, vault.Provider, []byte) {
	t.Helper()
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
	return eng, v, masterKey
}

// storeVaultTokenDirectly mints and stores a deterministic [TYPE_<16hex>] token
// using the exact same HKDF + AES-256-GCM contract as refinery.Refinery.
func storeVaultTokenDirectly(t *testing.T, v vault.Provider, masterKey []byte, entityType, plaintext string) string {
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

func runThroughRehydrator(t *testing.T, v vault.Provider, masterKey []byte, chunks []string) string {
	t.Helper()
	return drainRehydrator(t, handler.NewStreamRehydrator(v, masterKey), chunks)
}

func drainRehydrator(t *testing.T, rehy *handler.StreamRehydrator, chunks []string) string {
	t.Helper()
	var out strings.Builder
	for _, c := range chunks {
		part, err := rehy.Push(c)
		if err != nil {
			t.Fatalf("Push(%q): %v", c, err)
		}
		out.WriteString(part)
	}
	tail, err := rehy.Flush()
	if err != nil {
		t.Fatalf("Flush: %v", err)
	}
	out.WriteString(tail)
	return out.String()
}

// ── 1. Arbitrary SSE chunk boundaries (exhaustive + random multi-split + fuzz) ──

func TestStreaming_ArbitraryChunkBoundaries_ExhaustiveAndFuzzed(t *testing.T) {
	_, v, masterKey := newStreamingTestEnv(t)

	emailTok := storeVaultTokenDirectly(t, v, masterKey, "EMAIL", "jane.roe@example.com")
	ssnTok := storeVaultTokenDirectly(t, v, masterKey, "SSN", "123-45-6789")
	personTok, err := v.RegisterEntity("PERSON", "Elena Vance", []string{"Elena", "Vance"})
	if err != nil {
		t.Fatalf("RegisterEntity: %v", err)
	}

	tokenized := fmt.Sprintf("Hello %s, we sent receipt to %s for SSN %s [not-a-token].", personTok, emailTok, ssnTok)
	want := "Hello Elena Vance, we sent receipt to jane.roe@example.com for SSN 123-45-6789 [not-a-token]."

	// 1a. Exhaustive 1-byte chunks
	oneByteChunks := make([]string, len(tokenized))
	for i := 0; i < len(tokenized); i++ {
		oneByteChunks[i] = tokenized[i : i+1]
	}
	if got := runThroughRehydrator(t, v, masterKey, oneByteChunks); got != want {
		t.Errorf("1-byte chunks:\n  want: %q\n  got:  %q", want, got)
	}

	// 1b. Every possible single split point
	for split := 0; split <= len(tokenized); split++ {
		got := runThroughRehydrator(t, v, masterKey, []string{tokenized[:split], tokenized[split:]})
		if got != want {
			t.Errorf("single split at %d:\n  want: %q\n  got:  %q", split, want, got)
		}
	}

	// 1c. Deterministic random multi-chunk splits (250 trials, 2..15 chunks each)
	rng := rand.New(rand.NewSource(42)) //nolint:gosec // fixed seed for reproducible split points, not security-sensitive
	for trial := 0; trial < 250; trial++ {
		nSplits := 1 + rng.Intn(14)
		cuts := make([]int, nSplits)
		for i := range cuts {
			cuts[i] = rng.Intn(len(tokenized) + 1)
		}
		// Sort cuts
		for i := 0; i < len(cuts); i++ {
			for j := i + 1; j < len(cuts); j++ {
				if cuts[j] < cuts[i] {
					cuts[i], cuts[j] = cuts[j], cuts[i]
				}
			}
		}
		var chunks []string
		prev := 0
		for _, c := range cuts {
			chunks = append(chunks, tokenized[prev:c])
			prev = c
		}
		chunks = append(chunks, tokenized[prev:])

		if got := runThroughRehydrator(t, v, masterKey, chunks); got != want {
			t.Errorf("trial %d chunks=%q:\n  want: %q\n  got:  %q", trial, chunks, want, got)
		}
	}
}

func TestStreaming_EndToEndSombraSSE_SplitToken(t *testing.T) {
	eng, v, masterKey := newStreamingTestEnv(t)

	// Mock upstream echoes redacted message in 3-byte SSE chunks (splitting every token across many frames)
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		reply := "ACK: " + req.Messages[0].Content
		t.Logf("mockUpstream saw redacted prompt: %q", reply)
		if strings.Contains(reply, "jane.roe@example.com") || strings.Contains(reply, "123-45-6789") {
			t.Errorf("ZERO-EGRESS VIOLATION: upstream saw raw PII: %q", reply)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for i := 0; i < len(reply); i += 3 {
			end := i + 3
			if end > len(reply) {
				end = len(reply)
			}
			frame, _ := json.Marshal(map[string]interface{}{
				"choices": []map[string]interface{}{
					{"index": 0, "delta": map[string]interface{}{"content": reply[i:end]}, "finish_reason": nil},
				},
			})
			fmt.Fprintf(w, "data: %s\n\n", frame)
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer mockUpstream.Close()

	t.Setenv("TEST_OPENAI_KEY", "sk-test-synthetic")
	rt := router.New("gpt-4o", []string{"127.0.0.1"})
	rt.Register(router.NewOpenAI("gpt-4o", mockUpstream.URL, "TEST_OPENAI_KEY"))

	gw, err := handler.NewGateway(eng, v, masterKey, rt, nil)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}

	body, _ := json.Marshal(map[string]interface{}{
		"model":  "gpt-4o",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "Email jane.roe@example.com and SSN 123-45-6789"},
		},
	})
	req := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer test-actor")
	rec := httptest.NewRecorder()
	gw.HandleV1ChatCompletions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body.String())
	}

	var reassembled strings.Builder
	scanner := bufio.NewScanner(rec.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) == nil && len(chunk.Choices) > 0 {
			reassembled.WriteString(chunk.Choices[0].Delta.Content)
		}
	}

	want := "ACK: Email jane.roe@example.com and SSN 123-45-6789"
	if reassembled.String() != want {
		t.Errorf("SSE end-to-end mismatch:\n  want: %q\n  got:  %q\n  raw SSE:\n%s", want, reassembled.String(), rec.Body.String())
	}
}

func FuzzStreamRehydrator_ArbitrarySplits(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5})
	f.Add([]byte{10, 20})
	f.Add([]byte{0, 7, 15, 25, 40})

	f.Fuzz(func(t *testing.T, splitSeed []byte) {
		_, v, masterKey := newStreamingTestEnv(t)
		tok1 := storeVaultTokenDirectly(t, v, masterKey, "EMAIL", "alice@example.org")
		tok2, _ := v.RegisterEntity("PERSON", "François-Xavier Müller", []string{"François"})

		tokenized := fmt.Sprintf("%s -> %s (%s)", tok2, tok1, tok2)
		want := "François-Xavier Müller -> alice@example.org (François-Xavier Müller)"

		if len(splitSeed) == 0 {
			if got := runThroughRehydrator(t, v, masterKey, []string{tokenized}); got != want {
				t.Fatalf("got %q, want %q", got, want)
			}
			return
		}

		// Convert byte seed into sorted rune-safe split points across tokenized
		runes := []rune(tokenized)
		cuts := make([]int, 0, len(splitSeed))
		for _, b := range splitSeed {
			cuts = append(cuts, int(b)%(len(runes)+1))
		}
		for i := 0; i < len(cuts); i++ {
			for j := i + 1; j < len(cuts); j++ {
				if cuts[j] < cuts[i] {
					cuts[i], cuts[j] = cuts[j], cuts[i]
				}
			}
		}
		var chunks []string
		prev := 0
		for _, c := range cuts {
			chunks = append(chunks, string(runes[prev:c]))
			prev = c
		}
		chunks = append(chunks, string(runes[prev:]))

		if got := runThroughRehydrator(t, v, masterKey, chunks); got != want {
			t.Fatalf("chunks=%q got=%q want=%q", chunks, got, want)
		}
	})
}

// ── 2. Multiple tokens per chunk, repeated identical entity, and Unicode names ──

func TestStreaming_MultipleTokensRepeatedAndUnicode(t *testing.T) {
	_, v, masterKey := newStreamingTestEnv(t)

	emailTok := storeVaultTokenDirectly(t, v, masterKey, "EMAIL", "maria.pena@example.es")
	frName := storeVaultTokenDirectly(t, v, masterKey, "PERSON", "François-Xavier Müller")
	esName := storeVaultTokenDirectly(t, v, masterKey, "PERSON", "María José Peña")
	plName := storeVaultTokenDirectly(t, v, masterKey, "PERSON", "Łukasz Żółć")
	jpName := storeVaultTokenDirectly(t, v, masterKey, "PERSON", "山田太郎")

	cases := []struct {
		name   string
		chunks []string
		want   string
	}{
		{
			name:   "multiple adjacent tokens in a single chunk",
			chunks: []string{frName + emailTok + esName},
			want:   "François-Xavier Müllermaria.pena@example.esMaría José Peña",
		},
		{
			name:   "complete token + partial second token in same chunk",
			chunks: []string{"From " + emailTok + " to " + frName[:10], frName[10:] + " & " + emailTok[:8], emailTok[8:] + " done"},
			want:   "From maria.pena@example.es to François-Xavier Müller & maria.pena@example.es done",
		},
		{
			name: "repeated identical entity 3x across split boundaries",
			chunks: []string{
				"1:" + emailTok + " 2:" + emailTok[:5],
				emailTok[5:15],
				emailTok[15:] + " 3:" + emailTok,
			},
			want: "1:maria.pena@example.es 2:maria.pena@example.es 3:maria.pena@example.es",
		},
		{
			name:   "unicode accented, Polish, and CJK names split across chunks",
			chunks: []string{"CC: " + frName[:7], frName[7:] + ", " + esName[:12], esName[12:] + ", " + plName[:9], plName[9:] + ", " + jpName},
			want:   "CC: François-Xavier Müller, María José Peña, Łukasz Żółć, 山田太郎",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := runThroughRehydrator(t, v, masterKey, tc.chunks); got != tc.want {
				t.Errorf("mismatch:\n  want: %q\n  got:  %q", tc.want, got)
			}
		})
	}
}

// ── 3. Streamed JSON tool-call arguments (prove or disprove) ────────────────

// TestStreaming_ToolCalls_EndToEndSombraSSE tests whether Sombra's
// /v1/chat/completions SSE path forwards and re-hydrates streamed OpenAI
// delta.tool_calls[].function.arguments.
func TestStreaming_ToolCalls_EndToEndSombraSSE(t *testing.T) {
	if os.Getenv("OCU_TEST_KNOWN_GAPS") != "1" {
		t.Skip("known gap: Sombra drops delta.tool_calls (router/openai.go SendStream, " +
			"openai_proxy.go HandleV1ChatCompletions). Set OCU_TEST_KNOWN_GAPS=1 to run.")
	}
	eng, v, masterKey := newStreamingTestEnv(t)
	emailTok := storeVaultTokenDirectly(t, v, masterKey, "EMAIL", "jane.roe@example.com")

	// Upstream returns OpenAI-format streamed tool_calls where the token is split
	// across two function.arguments deltas.
	argPart1 := `{"recipient":"` + emailTok[:10]
	argPart2 := emailTok[10:] + `","subject":"Invoice"}`

	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		frames := []map[string]interface{}{
			{
				"choices": []map[string]interface{}{{
					"index": 0,
					"delta": map[string]interface{}{
						"role": "assistant",
						"tool_calls": []map[string]interface{}{{
							"index": 0,
							"id":    "call_1",
							"type":  "function",
							"function": map[string]interface{}{
								"name":      "send_email",
								"arguments": argPart1,
							},
						}},
					},
					"finish_reason": nil,
				}},
			},
			{
				"choices": []map[string]interface{}{{
					"index": 0,
					"delta": map[string]interface{}{
						"tool_calls": []map[string]interface{}{{
							"index": 0,
							"function": map[string]interface{}{
								"arguments": argPart2,
							},
						}},
					},
					"finish_reason": nil,
				}},
			},
			{
				"choices": []map[string]interface{}{{
					"index":         0,
					"delta":         map[string]interface{}{},
					"finish_reason": "tool_calls",
				}},
			},
		}
		for _, f := range frames {
			b, _ := json.Marshal(f)
			fmt.Fprintf(w, "data: %s\n\n", b)
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
	}))
	defer mockUpstream.Close()

	t.Setenv("TEST_OPENAI_KEY", "sk-test-synthetic")
	rt := router.New("gpt-4o", []string{"127.0.0.1"})
	rt.Register(router.NewOpenAI("gpt-4o", mockUpstream.URL, "TEST_OPENAI_KEY"))

	gw, err := handler.NewGateway(eng, v, masterKey, rt, nil)
	if err != nil {
		t.Fatalf("NewGateway: %v", err)
	}

	reqBody, _ := json.Marshal(map[string]interface{}{
		"model":    "gpt-4o",
		"stream":   true,
		"messages": []map[string]string{{"role": "user", "content": "Send invoice to jane.roe@example.com"}},
	})
	req := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer test-actor")
	rec := httptest.NewRecorder()
	gw.HandleV1ChatCompletions(rec, req)

	var assembledArgs strings.Builder
	scanner := bufio.NewScanner(rec.Body)
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		data := strings.TrimPrefix(line, "data: ")
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					ToolCalls []struct {
						Function struct {
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(data), &chunk) == nil && len(chunk.Choices) > 0 {
			for _, tc := range chunk.Choices[0].Delta.ToolCalls {
				assembledArgs.WriteString(tc.Function.Arguments)
			}
		}
	}

	argsStr := assembledArgs.String()
	if argsStr == "" {
		t.Fatalf("PROVEN GAP: Sombra dropped delta.tool_calls completely (assembled arguments empty; raw SSE=%q)", rec.Body.String())
	}
	if !json.Valid([]byte(argsStr)) {
		t.Fatalf("assembled tool_call arguments is not valid JSON: %q", argsStr)
	}
	var parsed map[string]string
	if err := json.Unmarshal([]byte(argsStr), &parsed); err != nil {
		t.Fatalf("unmarshal assembled tool_call arguments: %v", err)
	}
	if parsed["recipient"] != "jane.roe@example.com" {
		t.Errorf("recipient = %q, want %q", parsed["recipient"], "jane.roe@example.com")
	}
}

// TestStreaming_ToolCalls_JSONArgumentsValidity tests StreamRehydrator directly
// on streamed JSON tool-call argument fragments for both plain PII and PII
// containing JSON-special characters (quotes, backslashes, newlines).
func TestStreaming_ToolCalls_JSONArgumentsValidity(t *testing.T) {
	_, v, masterKey := newStreamingTestEnv(t)

	cleanEmailTok := storeVaultTokenDirectly(t, v, masterKey, "EMAIL", "jane.roe@example.com")
	quotedOrgTok := storeVaultTokenDirectly(t, v, masterKey, "ORGANIZATION", `Acme "North" \ Labs`)
	multilineAddrTok := storeVaultTokenDirectly(t, v, masterKey, "ADDRESS", "742 Evergreen Terrace\nApt 4B")

	cases := []struct {
		name      string
		chunks    []string
		wantKey   string
		wantValue string
	}{
		{
			name:      "plain ASCII PII inside split JSON arguments",
			chunks:    []string{`{"email":"` + cleanEmailTok[:9], cleanEmailTok[9:] + `"}`},
			wantKey:   "email",
			wantValue: "jane.roe@example.com",
		},
		{
			name:      "PII containing double quotes and backslash inside JSON arguments",
			chunks:    []string{`{"org":"` + quotedOrgTok[:12], quotedOrgTok[12:] + `"}`},
			wantKey:   "org",
			wantValue: `Acme "North" \ Labs`,
		},
		{
			name:      "PII containing raw newline inside JSON arguments",
			chunks:    []string{`{"addr":"` + multilineAddrTok[:11], multilineAddrTok[11:] + `"}`},
			wantKey:   "addr",
			wantValue: "742 Evergreen Terrace\nApt 4B",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// function.arguments deltas are JSON fragments, so they use the
			// JSON-escaping rehydrator (one per tool-call index).
			got := drainRehydrator(t, handler.NewJSONArgumentsRehydrator(v, masterKey), tc.chunks)
			if !json.Valid([]byte(got)) {
				t.Fatalf("PROVEN GAP: re-hydrated JSON tool-call arguments is INVALID JSON: %s", got)
			}
			var m map[string]string
			if err := json.Unmarshal([]byte(got), &m); err != nil {
				t.Fatalf("json.Unmarshal(%q): %v", got, err)
			}
			if m[tc.wantKey] != tc.wantValue {
				t.Errorf("%s = %q, want %q", tc.wantKey, m[tc.wantKey], tc.wantValue)
			}
		})
	}
}
