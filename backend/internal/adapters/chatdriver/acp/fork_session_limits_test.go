package acp

import (
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/claudelimits"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

func TestHostLimitsComeFromLiveClaudeAgentsOnly(t *testing.T) {
	for _, name := range []string{"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY"} {
		t.Setenv(name, "")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_OAUTH_TOKEN", "host-token")
	previous := claudelimits.Host
	claudelimits.Host = &claudelimits.Store{}
	t.Cleanup(func() { claudelimits.Host = previous })
	claudelimits.Host.Launched("s", nil, "")

	now := time.Now()
	c := &conversation{harness: domain.HarnessClaudeCode, proc: &process{reconnected: true}}
	c.backgroundObserved.SessionID = "s"
	c.observeHostLimits(claudeLimitMeta("seven_day", 0.9, now.Add(time.Hour)))
	if _, ok := claudelimits.Host.Limits(nil, now); ok {
		t.Fatal("a reattached agent's replayed reading counted")
	}
	c.proc.reconnected = false
	c.observeHostLimits(claudeLimitMeta("seven_day", 0.58, now.Add(time.Hour)))
	if limits, ok := claudelimits.Host.Limits(nil, now); !ok || limits.Windows[0].ID != "seven_day" {
		t.Fatalf("limits = %+v, %v", limits, ok)
	}
}
