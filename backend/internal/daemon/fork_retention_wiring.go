package daemon

import (
	"context"
	"log/slog"
	"sync"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkretention"
	"github.com/aoagents/agent-orchestrator/backend/internal/observe/sentryobs"
)

// startForkRetention starts the fork-only (Icosa2050, FORK.md "Provider event
// retention") daily job that deletes the provider-event archive of sessions
// terminated more than provider_event_retention_days ago (default 7, 0 keeps
// all; $AO_DATA_DIR/fork-retention.json). It plugs in through the
// `Fork: retention seam` marker in daemon.go only. The returned stop ends
// the job and waits for it.
func startForkRetention(ctx context.Context, dataDir string, store forkretention.Store, log *slog.Logger) (stop func()) {
	return runForkRetention(ctx, forkretention.New(forkretention.Config{DataDir: dataDir, Store: store, Logger: log}))
}

func runForkRetention(ctx context.Context, svc *forkretention.Service) (stop func()) {
	runCtx, cancel := context.WithCancel(ctx)
	var wg sync.WaitGroup
	wg.Go(func() {
		defer sentryobs.RecoverBackground()
		svc.Run(runCtx)
	})
	return func() {
		cancel()
		wg.Wait()
	}
}
