package handlers

import (
	"encoding/json"
	"net/http"
	"time"
)

// HandleSystemStatus reports basic liveness/version/uptime info.
func (h *Handler) HandleSystemStatus(w http.ResponseWriter, r *http.Request) {
	setStandardCORS(w, r)
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]interface{}{
		"system_status": "online",
		"version":       h.Version,
		"uptime":        time.Since(h.StartTime).String(),
	})
}

// HandleHealth reports vault and SLM sidecar health.
func (h *Handler) HandleHealth(w http.ResponseWriter, r *http.Request) {
	setStandardCORS(w, r)
	w.Header().Set("Content-Type", "application/json")

	vaultStatus := "offline"
	if h.Eng.Vault != nil {
		vaultStatus = "online"
	}

	slmStatus := "offline"
	slmCircuit := "closed"
	if h.Eng.AIScanner != nil {
		if h.Eng.AIScanner.IsAvailable() {
			slmStatus = "online"
		}
		slmCircuit = h.Eng.AIScanner.CircuitStateName()
	}

	json.NewEncoder(w).Encode(map[string]interface{}{
		"status":  "healthy",
		"vault":   map[string]string{"status": vaultStatus},
		"slm":     map[string]string{"status": slmStatus, "circuit": slmCircuit},
		"version": h.Version,
	})
}
