package refinery

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// Running without Tier 2 must be a visible warning that names the limitation.
func TestLogTier2Off_WarnsAboutNames(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	LogTier2Off("SLM_ADAPTER=none")

	for _, want := range []string{`"level":"WARN"`, "Tier 2", "names", "SLM_ADAPTER=none"} {
		if !strings.Contains(buf.String(), want) {
			t.Errorf("want %q in the startup warning, got %q", want, buf.String())
		}
	}
}
