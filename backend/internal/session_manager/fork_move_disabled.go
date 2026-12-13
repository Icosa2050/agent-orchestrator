package sessionmanager

import (
	"context"
	"os"
	"path/filepath"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
)

// Fork: move disabled (FORK.md, "Move disabled"). Upstream replays an
// interrupted move's cleanup at startup (retryTransferCleanup ->
// CommitTransfer), outside the daemon's HTTP gate. That replay skips a failed
// pre-removal step and force-removes the worktree, ignored files included.
// While moving is off it does not run: the cleanup marker and the worktree
// stay as they are, and one line is logged when a transfer folder exists.
func (m *Manager) forkRetryTransferCleanup(ctx context.Context) {
	if forkmove.Allowed() {
		m.retryTransferCleanup(ctx)
		return
	}
	if m.dataDir == "" {
		return
	}
	if entries, err := os.ReadDir(filepath.Join(m.dataDir, "transfers")); err == nil && len(entries) > 0 {
		m.logger.Info("transfer: startup cleanup skipped; moving is off in this build, transfer folders and worktrees are kept", "folders", len(entries))
	}
}
