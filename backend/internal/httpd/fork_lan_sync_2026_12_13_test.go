package httpd

import (
	"net/http"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
)

// Fork (FORK.md, sync 2026-12-13): upstream #10515 serves /api/v1/lend on the
// LAN listener and #11233 adds session and project moves. The fork's LAN rule
// must hold for both: agent tokens never pass the LAN listener, even with the
// registry wired, unauthenticated callers are refused, a paired device may
// lend, and a move (which carries a credential for another computer) is
// refused on the LAN listener even for a paired device.
func TestForkLANLendAndMoveKeepTheLANRule(t *testing.T) {
	h := newPairingHost(t)
	lent := 0
	h.lan.SetLender(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		lent++
		w.WriteHeader(http.StatusOK)
	}))
	moved := 0
	move := func(w http.ResponseWriter, _ *http.Request) {
		moved++
		w.WriteHeader(http.StatusAccepted)
	}
	h.router.Post("/api/v1/sessions/{id}/move", move)
	h.router.Post("/api/v1/projects/{id}/move", move)
	_, device := h.pair(h.code(), "fork lender")
	registry, valid := forkAgentRegistry(t)

	check := func(label string) {
		t.Helper()
		for _, bearer := range []string{valid, access.TokenPrefix + "0000000000000000000000000000000000000000000"} {
			if got, body := h.remote(http.MethodGet, lendPath, bearer, nil); got != http.StatusUnauthorized || body["code"] != "AGENT_TOKEN_LOOPBACK_ONLY" {
				t.Fatalf("%s: agent token on %s: %d %v", label, lendPath, got, body)
			}
		}
		if got, _ := h.remote(http.MethodGet, lendPath, "", nil); got != http.StatusUnauthorized {
			t.Fatalf("%s: no credential on %s: %d", label, lendPath, got)
		}
		if got, _ := h.remote(http.MethodGet, lendPath, device, nil); got != http.StatusOK {
			t.Fatalf("%s: paired device on %s: %d", label, lendPath, got)
		}
		for _, path := range []string{"/api/v1/sessions/s-1/move", "/api/v1/projects/p-1/move", "/api/v1/sessions/s-1/move/"} {
			for _, bearer := range []string{device, valid, "secret12"} {
				if got, _ := h.remote(http.MethodPost, path, bearer, map[string]any{}); got == http.StatusAccepted || got == http.StatusOK {
					t.Fatalf("%s: POST %s reached the move handler over LAN: %d", label, path, got)
				}
			}
		}
	}
	check("no registry")
	h.lan.UseAgentTokens(registry)
	check("registry wired")
	if lent != 2 {
		t.Fatalf("lend handler ran %d times, want only the two paired-device calls", lent)
	}
	if moved != 0 {
		t.Fatalf("move handler ran %d times over LAN, want 0", moved)
	}
}
