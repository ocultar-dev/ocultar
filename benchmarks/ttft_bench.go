// Standalone benchmark tool measuring added Time-To-First-Token (TTFT)
// for SSE streaming through Ocultar Sombra (OpenAIAdapter.SendStream +
// StreamRehydrator + HandleV1ChatCompletions) against a local mock SSE server.
//
// Run: CGO_ENABLED=1 go run ./benchmarks/ttft_bench.go -runs 30
package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/ocultar-dev/ocultar/apps/sombra/pkg/handler"
	"github.com/ocultar-dev/ocultar/apps/sombra/pkg/router"
	"github.com/ocultar-dev/ocultar/pkg/config"
	"github.com/ocultar-dev/ocultar/pkg/refinery"
	"github.com/ocultar-dev/ocultar/vault"
)

type ttftResult struct {
	Runs         int     `json:"runs"`
	DirectP50Ms  float64 `json:"direct_p50_ms"`
	DirectP95Ms  float64 `json:"direct_p95_ms"`
	ProxiedP50Ms float64 `json:"proxied_p50_ms"`
	ProxiedP95Ms float64 `json:"proxied_p95_ms"`
	AddedP50Ms   float64 `json:"added_p50_ms"`
	AddedP95Ms   float64 `json:"added_p95_ms"`
	RehydratedOK bool    `json:"rehydrated_ok"`
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func measureTTFT(client *http.Client, url string, authHeader string, body []byte) (float64, string, error) {
	req, err := http.NewRequest("POST", url, bytes.NewReader(body))
	if err != nil {
		return 0, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return 0, "", fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	var ttftMs float64 = -1
	var full strings.Builder
	for scanner.Scan() {
		line := scanner.Text()
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		payload := strings.TrimPrefix(line, "data: ")
		if payload == "[DONE]" {
			break
		}
		var chunk struct {
			Choices []struct {
				Delta struct {
					Content string `json:"content"`
				} `json:"delta"`
			} `json:"choices"`
		}
		if json.Unmarshal([]byte(payload), &chunk) == nil && len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			if ttftMs < 0 {
				ttftMs = float64(time.Since(start).Microseconds()) / 1000.0
			}
			full.WriteString(chunk.Choices[0].Delta.Content)
		}
	}
	if err := scanner.Err(); err != nil {
		return 0, "", err
	}
	return ttftMs, full.String(), nil
}

func main() {
	runs := flag.Int("runs", 30, "Number of streaming requests to measure")
	flag.Parse()

	config.InitDefaults()
	v, err := vault.New(config.Settings{VaultBackend: "duckdb"}, "")
	if err != nil {
		fmt.Fprintf(os.Stderr, "vault.New: %v\n", err)
		os.Exit(1)
	}
	defer v.Close()

	masterKey := []byte("01234567890123456789012345678901")
	eng, err := refinery.NewRefinery(v, masterKey)
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewRefinery: %v\n", err)
		os.Exit(1)
	}

	// Mock upstream OpenAI-compatible SSE server that echoes back the redacted
	// user prompt split across multiple SSE chunks (including mid-token split).
	mockUpstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		text := "Confirmed."
		if len(req.Messages) > 0 {
			text = "Confirmed for " + req.Messages[len(req.Messages)-1].Content
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)

		// Emit in small 10-byte slices so vault tokens are guaranteed to split across chunks.
		for i := 0; i < len(text); i += 10 {
			end := i + 10
			if end > len(text) {
				end = len(text)
			}
			chunk, _ := json.Marshal(map[string]interface{}{
				"id":      "chatcmpl-mock",
				"object":  "chat.completion.chunk",
				"choices": []map[string]interface{}{{"index": 0, "delta": map[string]interface{}{"content": text[i:end]}}},
			})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		fmt.Fprintf(w, "data: [DONE]\n\n")
		if flusher != nil {
			flusher.Flush()
		}
	}))
	defer mockUpstream.Close()

	os.Setenv("BENCH_MOCK_OPENAI_KEY", "sk-bench-synthetic")
	rt := router.New("mock-gpt", []string{"127.0.0.1"})
	rt.Register(router.NewOpenAI("mock-gpt", mockUpstream.URL, "BENCH_MOCK_OPENAI_KEY"))

	gw, err := handler.NewGateway(eng, v, masterKey, rt, nil)
	if err != nil {
		fmt.Fprintf(os.Stderr, "NewGateway: %v\n", err)
		os.Exit(1)
	}

	sombraSrv := httptest.NewServer(http.HandlerFunc(gw.HandleV1ChatCompletions))
	defer sombraSrv.Close()

	reqBody, _ := json.Marshal(map[string]interface{}{
		"model":  "mock-gpt",
		"stream": true,
		"messages": []map[string]string{
			{"role": "user", "content": "Email elena.vance@northstar-labs.example regarding SSN 123-45-6789."},
		},
	})

	client := &http.Client{Timeout: 30 * time.Second}

	// Warmup
	for i := 0; i < 3; i++ {
		_, _, _ = measureTTFT(client, mockUpstream.URL+"/chat/completions", "", reqBody)
		_, _, _ = measureTTFT(client, sombraSrv.URL, "Bearer bench-actor", reqBody)
	}

	direct := make([]float64, 0, *runs)
	proxied := make([]float64, 0, *runs)
	rehydratedOK := true

	for i := 0; i < *runs; i++ {
		dMs, _, err := measureTTFT(client, mockUpstream.URL+"/chat/completions", "", reqBody)
		if err != nil {
			fmt.Fprintf(os.Stderr, "direct run %d failed: %v\n", i, err)
			os.Exit(1)
		}
		direct = append(direct, dMs)

		pMs, full, err := measureTTFT(client, sombraSrv.URL, "Bearer bench-actor", reqBody)
		if err != nil {
			fmt.Fprintf(os.Stderr, "proxied run %d failed: %v\n", i, err)
			os.Exit(1)
		}
		proxied = append(proxied, pMs)
		if !strings.Contains(full, "elena.vance@northstar-labs.example") || !strings.Contains(full, "123-45-6789") {
			rehydratedOK = false
		}
	}

	sort.Float64s(direct)
	sort.Float64s(proxied)

	res := ttftResult{
		Runs:         *runs,
		DirectP50Ms:  percentile(direct, 0.50),
		DirectP95Ms:  percentile(direct, 0.95),
		ProxiedP50Ms: percentile(proxied, 0.50),
		ProxiedP95Ms: percentile(proxied, 0.95),
		AddedP50Ms:   percentile(proxied, 0.50) - percentile(direct, 0.50),
		AddedP95Ms:   percentile(proxied, 0.95) - percentile(direct, 0.95),
		RehydratedOK: rehydratedOK,
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(res)
}
