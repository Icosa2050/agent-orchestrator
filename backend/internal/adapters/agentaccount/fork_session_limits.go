package agentaccount

import (
	"context"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/claudelimits"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// DeviceSessionLimits are the limits the computer's own login last reported
// through its sessions, when that login is a CLAUDE_CODE_OAUTH_TOKEN.
func (c *Claude) DeviceSessionLimits(ctx context.Context, now time.Time) (domain.AgentAccountLimits, bool) {
	var env map[string]string
	if c.DeviceEnv != nil {
		env = c.DeviceEnv(ctx)
	}
	return claudelimits.Host.Limits(env, now)
}
