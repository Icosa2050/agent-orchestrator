package sessionmanager

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
)

// forkCommittedTransferWithFailedCleanup leaves what an earlier build could:
// a committed move whose pre-removal step (closing the shell) failed, so its
// cleanup.json marker and the source worktree remain.
func forkCommittedTransferWithFailedCleanup(t *testing.T) (*Manager, *moveWorkspace, string, *fakeShellTerminalCloser) {
	t.Helper()
	m, store, ws, _ := newMoveManager(t)
	rec := store.sessions["mer-1"]
	worktree := t.TempDir()
	if err := os.WriteFile(filepath.Join(worktree, "ignored.env"), []byte("KEEP=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec.Metadata.WorkspacePath = worktree
	store.sessions[rec.ID] = rec
	if _, err := m.PrepareTransfer(ctx, rec.ID, "trforkoff", toB, false); err != nil {
		t.Fatal(err)
	}
	closer := &fakeShellTerminalCloser{err: errors.New("shell still running")}
	m.SetShellTerminalCloser(closer)
	done := toB
	done.SessionID = "web-9"
	if _, err := m.CommitTransfer(ctx, rec.ID, "trforkoff", done); err == nil {
		t.Fatal("commit with a failing pre-removal step succeeded; the fixture needs a pending cleanup")
	}
	dir, err := m.transferDir("trforkoff")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "cleanup.json")); err != nil {
		t.Fatalf("fixture has no cleanup marker: %v", err)
	}
	closer.err = nil // a replay would now get past the failed step
	return m, ws, worktree, closer
}

// Fork: move disabled (FORK.md, "Move disabled"). With moving off, startup
// does not replay an interrupted move's cleanup: the worktree (ignored files
// included), the cleanup marker and the transfer folder survive.
func TestForkMoveDisabledStartupKeepsPendingTransferCleanup(t *testing.T) {
	if forkmove.Enabled {
		t.Fatal("forkmove.Enabled is true: moving was turned back on; update FORK.md (Move disabled) and these guard tests")
	}
	m, ws, worktree, _ := forkCommittedTransferWithFailedCleanup(t)
	if err := m.ReconcileBackground(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ws.released) != 0 || slices.ContainsFunc(ws.calls, func(call string) bool { return strings.HasPrefix(call, "ForceDestroy:") }) {
		t.Fatalf("startup removed the worktree with moving off: calls %v, released %v", ws.calls, ws.released)
	}
	if _, err := os.Stat(filepath.Join(worktree, "ignored.env")); err != nil {
		t.Fatalf("worktree file gone: %v", err)
	}
	if !transferLeft(t, m, "trforkoff") {
		t.Fatal("startup removed the transfer folder with moving off")
	}
	dir, _ := m.transferDir("trforkoff")
	if _, err := os.Stat(filepath.Join(dir, "cleanup.json")); err != nil {
		t.Fatalf("cleanup marker gone: %v", err)
	}

	// The same fixture is cleaned up when moves are allowed, so the checks above are meaningful.
	forkmove.AllowInTests(true)
	t.Cleanup(func() { forkmove.AllowInTests(false) })
	m.forkRetryTransferCleanup(ctx)
	if !slices.Contains(ws.calls, "ForceDestroy:mer-1") || transferLeft(t, m, "trforkoff") {
		t.Fatalf("with moves allowed the replay did not run: %v", ws.calls)
	}
}

// ReconcileBackground reaches the transfer replay only through the fork gate.
func TestForkMoveDisabledStartupCleanupIsGated(t *testing.T) {
	src, err := os.ReadFile("manager.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "m.forkRetryTransferCleanup(ctx) // Fork: move disabled") || strings.Contains(string(src), "\tm.retryTransferCleanup(ctx)") {
		t.Fatal("manager.go calls retryTransferCleanup outside the fork move gate")
	}
}
