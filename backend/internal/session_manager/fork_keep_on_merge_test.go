package sessionmanager

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Fork (FORK.md, "Keep sessions on merge"): worker sessions stay open after
// their pull requests merge unless the user, the project or the session asks
// for archiving. Upstream #11127 (open as of 2026-12-13) turns archiving on by
// default: the resolver's last fallback becomes true, a migration flips live
// workers to terminate_on_pr_merge = 1 and app_settings gains archive_on_merge
// DEFAULT 1. The sync that brings it must fail here until the fork default is
// restored to off.

func TestForkKeepSessionsOnMergeByDefault(t *testing.T) {
	t.Setenv(config.EnvTerminateOnPRMerge, "")
	for _, kind := range []domain.SessionKind{domain.KindWorker, domain.KindOrchestrator, domain.KindBot, ""} {
		if resolveTerminateOnPRMerge(ports.SpawnConfig{Kind: kind}, domain.ProjectConfig{}, nil) {
			t.Fatalf("a %q session with no explicit choice archives on merge; the fork keeps it open", kind)
		}
		record := seedRecordWithDefault(ports.SpawnConfig{Kind: kind}, domain.ProjectConfig{}, nil, time.Time{})
		if record.TerminateOnPRMerge {
			t.Fatalf("a new %q session record archives on merge by default", kind)
		}
	}
	// An explicit choice is still honoured, so users who want archiving keep it.
	on := true
	if !resolveTerminateOnPRMerge(ports.SpawnConfig{Kind: domain.KindWorker, TerminateOnPRMerge: &on}, domain.ProjectConfig{}, nil) {
		t.Fatal("an explicit per-session archive-on-merge choice is ignored")
	}
	if !resolveTerminateOnPRMerge(ports.SpawnConfig{Kind: domain.KindWorker}, domain.ProjectConfig{}, &on) {
		t.Fatal("an explicit daemon-wide archive-on-merge default is ignored")
	}
}

// No embedded migration may switch existing sessions to archive on merge or add
// an archive-on-merge setting that defaults to on.
func TestForkKeepSessionsOnMergeMigrations(t *testing.T) {
	dir := filepath.Join("..", "storage", "sqlite", "migrations")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	flipsSessions := regexp.MustCompile(`(?is)set\s+terminate_on_pr_merge\s*=\s*1`)
	archiveDefaultOn := regexp.MustCompile(`(?is)archive_on_merge\b[^;]*default\s+(1|true)`)
	scanned := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			t.Fatal(err)
		}
		scanned++
		up, _, _ := strings.Cut(string(raw), "-- +goose Down")
		if flipsSessions.MatchString(up) {
			t.Errorf("%s switches existing sessions to archive on merge; the fork keeps them open (FORK.md)", entry.Name())
		}
		if archiveDefaultOn.MatchString(up) {
			t.Errorf("%s adds an archive-on-merge setting that defaults to on; the fork default is off (FORK.md)", entry.Name())
		}
	}
	if scanned < 50 {
		t.Fatalf("scanned %d migrations in %s, want the embedded set", scanned, dir)
	}
}
