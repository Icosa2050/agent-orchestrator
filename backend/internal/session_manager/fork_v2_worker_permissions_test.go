package sessionmanager

import (
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Fork (FORK.md, "No permission bypass"): the fork keeps a V2 orchestrator's
// chosen permissions, so a worker it starts never runs looser than that choice.
// Without a project setting the worker runs at the stricter of the
// orchestrator's mode and Auto; asking for more is refused.
func TestForkV2WorkerKeepsTheOrchestratorsStricterMode(t *testing.T) {
	const ask, edits, auto, bypass = domain.PermissionModeDefault, domain.PermissionModeAcceptEdits, domain.PermissionModeAuto, domain.PermissionModeBypassPermissions
	for _, tc := range []struct {
		name      string
		parent    domain.PermissionMode
		requested domain.PermissionMode
		want      domain.PermissionMode // "" means refused
	}{
		{"Ask orchestrator, nothing requested", ask, "", ask},
		{"Accept edits orchestrator, nothing requested", edits, "", edits},
		{"Accept edits orchestrator, Auto requested", edits, auto, ""},
		{"Ask orchestrator, bypass requested", ask, bypass, ""},
		{"Ask orchestrator, same mode requested", ask, ask, ask},
		{"Auto orchestrator, nothing requested", auto, "", auto},
		{"bypassed orchestrator still caps at Auto", bypass, "", auto},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, st, rt := v2SpawnManager(t, domain.OrchestratorModeV2)
			parent := st.sessions["mer-0"]
			parent.Metadata.Permissions = tc.parent
			st.sessions["mer-0"] = parent
			conv := st.conversations["mer-0"]
			conv.Settings.ApprovalMode = tc.parent
			st.conversations["mer-0"] = conv
			_, _, _, err := m.Spawn(ctx, ports.SpawnConfig{
				ProjectID: "mer", Kind: domain.KindWorker, ParentSessionID: "mer-0", Harness: domain.HarnessClaudeCode,
				AgentConfig: ports.AgentConfig{Permissions: tc.requested},
			})
			if tc.want == "" {
				if !errors.Is(err, ErrSpawnPermissionExceedsPolicy) {
					t.Fatalf("spawn error = %v, want permission ceiling refusal", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got := rt.lastCfg.Env[EnvPermissionMode]; got != string(tc.want) {
				t.Fatalf("worker permission = %q, want %q", got, tc.want)
			}
		})
	}
}
