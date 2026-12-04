package daemon

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Fork (Icosa2050, FORK.md "Provider event retention"): the daemon seam starts
// the job with production defaults, which wait at least 15 minutes before the
// first run, and its stop returns promptly.
func TestForkRetentionWiringStartsAndStops(t *testing.T) {
	store := sqlitetest.MustOpen(t)
	stop := startForkRetention(context.Background(), t.TempDir(), store, slog.New(slog.NewTextHandler(io.Discard, nil)))
	done := make(chan struct{})
	go func() { stop(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("stop did not return")
	}
}
