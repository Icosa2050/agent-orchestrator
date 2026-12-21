package sessionmanager

import (
	"context"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Fork (FORK.md, "Keep sessions on merge"): with Archive on merge turned on in
// Settings, a worker spawned without any policy archives when its PR merges;
// with it off (the fork default) it stays open. Explicit, project and daemon
// policies still win, and orchestrators never archive.
func TestForkNewWorkersFollowTheArchiveOnMergeSwitch(t *testing.T) {
	t.Setenv(config.EnvTerminateOnPRMerge, "")
	now := time.Unix(0, 0)
	worker := ports.SpawnConfig{ProjectID: "p", Kind: domain.KindWorker}
	switchOn := func(on bool) func(context.Context) bool { return func(context.Context) bool { return on } }

	m := &Manager{}
	if m.seedRecord(worker, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("unwired switch: worker archives on merge, want the fork default off")
	}
	m.SetArchiveOnMergeDefault(switchOn(false))
	if m.seedRecord(worker, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch off: worker archives on merge")
	}
	m.SetArchiveOnMergeDefault(switchOn(true))
	if !m.seedRecord(worker, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch on: worker spawned without a policy keeps its session open after merge")
	}
	if m.seedRecord(ports.SpawnConfig{ProjectID: "p", Kind: domain.KindOrchestrator}, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch on: orchestrator archives on merge")
	}
	off := false
	if m.seedRecord(ports.SpawnConfig{ProjectID: "p", Kind: domain.KindWorker, TerminateOnPRMerge: &off}, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch on: explicit per-session off ignored")
	}
	if m.seedRecord(worker, domain.ProjectConfig{TerminateOnPRMerge: &off}, now).TerminateOnPRMerge {
		t.Fatal("switch on: project policy off ignored")
	}
	daemonDefault := &Manager{terminateOnPRMergeDefault: &off}
	daemonDefault.SetArchiveOnMergeDefault(switchOn(true))
	if daemonDefault.seedRecord(worker, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch on: daemon default off ignored")
	}
	t.Setenv(config.EnvTerminateOnPRMerge, "false")
	if m.seedRecord(worker, domain.ProjectConfig{}, now).TerminateOnPRMerge {
		t.Fatal("switch on: AO_TERMINATE_ON_PR_MERGE=false ignored")
	}
}
