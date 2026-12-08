package daemon

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	"github.com/aoagents/agent-orchestrator/backend/internal/mobilebridge"
)

// Fork: cloud seam (FORK.md, sync 2026-12-07 pass 2, Codex #3). A persisted
// AccountTokenHash with the LAN listener running and remote access on never
// sends a request to the Cloud host directory.
func TestForkRemoteHostPublisherNeverPublishes(t *testing.T) {
	path := mobilebridge.Path(t.TempDir())
	if err := mobilebridge.Save(path, mobilebridge.State{Enabled: true, Password: "secret12", AccountTokenHash: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		w.WriteHeader(http.StatusNoContent)
	}))
	defer srv.Close()
	none := func() []string { return nil }
	bridge := &controllers.BridgeService{
		LAN: &fakeLAN{started: true, port: 3011}, ConfigPath: path, HostID: "h_test",
		Tunnel: fakeQuickTunnel{}, PickLANHosts: none, PickTailscaleHosts: none,
	}
	// The upstream publisher would send right away for this state.
	if address, hash := accountListingAddress(bridge); address == "" || hash == "" {
		t.Fatalf("fixture would not publish upstream: address=%q hash=%q", address, hash)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		forkRemoteHostAddressPublisher(ctx, bridge, srv.URL, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	if _, err := bridge.StartRemoteAccess(); err != nil {
		t.Fatal(err)
	}
	time.Sleep(300 * time.Millisecond)
	cancel()
	<-done
	if n := requests.Load(); n != 0 {
		t.Fatalf("publisher sent %d request(s) to the Cloud host directory", n)
	}
}

// daemon.go starts only the fork publisher, never upstream's.
func TestForkRemoteHostPublisherIsWiredInDaemon(t *testing.T) {
	raw, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	fork := false
	for i, line := range strings.Split(string(raw), "\n") {
		code, _, _ := strings.Cut(line, "//")
		if strings.Contains(code, "runRemoteHostAddressPublisher(") {
			t.Fatalf("daemon.go:%d starts the Cloud host directory publisher: %s", i+1, strings.TrimSpace(line))
		}
		fork = fork || strings.Contains(code, "forkRemoteHostAddressPublisher(")
	}
	if !fork {
		t.Fatal("daemon.go does not start forkRemoteHostAddressPublisher")
	}
}
