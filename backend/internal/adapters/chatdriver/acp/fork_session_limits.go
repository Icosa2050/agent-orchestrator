package acp

import (
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/claudelimits"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// observeHostLimits passes a Claude reply's limits on to the host login's
// account row. A reattached agent replays earlier frames, whose arrival time
// and login are not known, so it adds none.
func (c *conversation) observeHostLimits(meta map[string]any) {
	if c.harness != domain.HarnessClaudeCode || c.proc == nil || c.proc.reconnected {
		return
	}
	claudelimits.Host.Observe(domain.SessionID(c.backgroundObserved.SessionID), meta, time.Now())
}
