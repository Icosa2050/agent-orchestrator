package daemon

import (
	"context"
	"log/slog"

	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
)

// Fork: cloud seam (FORK.md, sync 2026-12-07 pass 2, Codex #3). Upstream's
// remote-host directory publisher sends this machine's remote address and
// account-token digest to the AO Cloud control plane whenever an
// AccountTokenHash is persisted. The local build never publishes there, even
// with a hash left over from an old sign-in: daemon.go starts this instead of
// runRemoteHostAddressPublisher. Phones still reach the daemon directly
// (pairing, device tokens), which never needed the directory.
func forkRemoteHostAddressPublisher(_ context.Context, _ *controllers.BridgeService, _ string, log *slog.Logger) {
	log.Debug("remote host directory publisher is disabled in this local build")
}
