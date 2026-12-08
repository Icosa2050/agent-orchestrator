package httpd

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/mobilebridge"
)

// Fork (FORK.md, sync 2026-12-07 pass 2, G4): upstream #8993's "Use Tailscale"
// (`tailscale serve` on :443) stays off unless the user turns it on. The fleet
// and the owner's phones reach :3011 over Tailscale directly, so neither a
// missing config, an older config nor turning Connect mobile on may enable it.
func TestForkUseTailscaleOffByDefault(t *testing.T) {
	dir := t.TempDir()
	missing, err := mobilebridge.Load(filepath.Join(dir, "none.json"))
	if err != nil || missing.UseTailscale {
		t.Fatalf("missing config: useTailscale=%v err=%v", missing.UseTailscale, err)
	}
	older := filepath.Join(dir, "older.json")
	if err := os.WriteFile(older, []byte(`{"enabled":true,"password":"secret12","securePairing":true,"lastPort":3011}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if st, err := mobilebridge.Load(older); err != nil || st.UseTailscale {
		t.Fatalf("pre-#8993 config: useTailscale=%v err=%v", st.UseTailscale, err)
	}

	h := newPairingHost(t)
	status, body := h.local(http.MethodGet, "/api/v1/mobile/status", nil)
	if status != http.StatusOK {
		t.Fatalf("mobile status: %d %v", status, body)
	}
	if on, _ := body["useTailscale"].(bool); on {
		t.Fatalf("a fresh bridge reports useTailscale on: %v", body)
	}
	if st, err := mobilebridge.Load(h.bridge.ConfigPath); err != nil || st.UseTailscale {
		t.Fatalf("saved bridge config: useTailscale=%v err=%v", st.UseTailscale, err)
	}
}
