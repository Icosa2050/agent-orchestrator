package sessionmanager

import (
	"context"
	"os"
	"strings"
	"sync"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
)

// Fork: retention seam (FORK.md, "Keep sessions on merge"). Upstream seeds new
// workers from a default that is on; the fork's is off. When the user turns
// Archive on merge on in Settings, a worker spawned without an explicit,
// project, role, daemon or environment policy takes the saved switch instead,
// so it archives when its PR merges. Existing sessions keep their stored flag.
type forkArchiveOnMergeDefault struct {
	mu      sync.Mutex
	enabled func(context.Context) bool
}

// SetArchiveOnMergeDefault wires the saved Archive on merge switch as the last
// fallback for new workers.
func (m *Manager) SetArchiveOnMergeDefault(enabled func(context.Context) bool) {
	m.forkArchiveDefault.mu.Lock()
	defer m.forkArchiveDefault.mu.Unlock()
	m.forkArchiveDefault.enabled = enabled
}

// forkArchiveOnMergeFallback returns the saved switch as a policy, or nil when
// a daemon or environment default applies or nothing is wired.
func (m *Manager) forkArchiveOnMergeFallback(ctx context.Context) *bool {
	if m.terminateOnPRMergeDefault != nil {
		return nil
	}
	if raw, present := os.LookupEnv(config.EnvTerminateOnPRMerge); present && strings.TrimSpace(raw) != "" {
		return nil
	}
	m.forkArchiveDefault.mu.Lock()
	enabled := m.forkArchiveDefault.enabled
	m.forkArchiveDefault.mu.Unlock()
	if enabled == nil {
		return nil
	}
	on := enabled(ctx)
	return &on
}
