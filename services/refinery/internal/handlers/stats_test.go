package handlers

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The endpoint used to return invented numbers, so it must stay gone until
// there are real measurements behind it.
func TestSystemMetricsRouteRemoved(t *testing.T) {
	mux := http.NewServeMux()
	newTestHandler(t).RegisterRoutes(mux)
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/system/metrics", nil))
	if w.Code != http.StatusNotFound {
		t.Errorf("want 404, got %d: %s", w.Code, w.Body.String())
	}
}

func TestHandleVaultStats_OnlyMeasuredValues(t *testing.T) {
	h := newTestHandler(t)
	if _, err := h.Eng.RefineString("Contact alice@example.com", "test", nil); err != nil {
		t.Fatalf("RefineString: %v", err)
	}
	w := httptest.NewRecorder()
	h.HandleVaultStats(w, httptest.NewRequest(http.MethodGet, "/api/vault/stats", nil))

	var got map[string]interface{}
	if err := json.NewDecoder(w.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if want := float64(h.Eng.VaultCount.Load()); got["total_tokens"] != want {
		t.Errorf("total_tokens: want %v, got %v", want, got["total_tokens"])
	}
	for _, k := range []string{"vault_size", "unique_entities"} {
		if v, ok := got[k]; ok {
			t.Errorf("%s is not measured and must not be reported, got %v", k, v)
		}
	}
}
