package httpd

import (
	"net/http"
	"testing"
)

// Fork (FORK.md, sync 2026-12-28): upstream #12207 adds POST /api/v1/cloud-spawns,
// where a Cloud agent starts a session on this computer. The fork has no Cloud,
// so the LAN listener refuses it even for a paired device, while the same
// device still reaches an ordinary LAN route.
func TestForkLANRefusesCloudSpawns(t *testing.T) {
	h := newPairingHost(t)
	spawned, listed := 0, 0
	h.router.Post("/api/v1/cloud-spawns", func(w http.ResponseWriter, _ *http.Request) {
		spawned++
		w.WriteHeader(http.StatusCreated)
	})
	h.router.Get("/api/v1/fork-control", func(w http.ResponseWriter, _ *http.Request) {
		listed++
		w.WriteHeader(http.StatusOK)
	})
	_, device := h.pair(h.code(), "fork cloud spawn")
	for _, path := range []string{"/api/v1/cloud-spawns", "/api/v1/cloud-spawns/"} {
		for _, bearer := range []string{device, "secret12", ""} {
			if got, _ := h.remote(http.MethodPost, path, bearer, map[string]any{"projectId": "p", "origin": map[string]any{"sessionId": "c"}}); got == http.StatusCreated || got == http.StatusOK {
				t.Fatalf("POST %s reached the cloud spawn handler over LAN: %d", path, got)
			}
		}
	}
	if got, _ := h.remote(http.MethodGet, "/api/v1/fork-control", device, nil); got != http.StatusOK {
		t.Fatalf("paired device on an ordinary route: %d (test would pass vacuously)", got)
	}
	if spawned != 0 || listed != 1 {
		t.Fatalf("cloud spawn handler ran %d times over LAN (want 0), control %d (want 1)", spawned, listed)
	}
}
