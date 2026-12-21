package integration

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/ports"
)

// Fork (FORK.md, "Keep sessions on merge"): on a fresh install the saved
// Archive on merge switch is off and a merged worker keeps its session and
// worktree. Only after the user turns the switch on in Settings does a worker
// spawned without its own policy archive once its only PR merges. Both paths
// run the daemon's wiring: lifecycle and spawn read the same saved switch.
func TestForkArchiveOnMergeSwitchAgainstRealGit(t *testing.T) {
	t.Setenv(config.EnvTerminateOnPRMerge, "")
	for name, on := range map[string]bool{"default off keeps the session": false, "switch on archives the worker": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			s := newGitStack(t)
			saved := func(ctx context.Context) bool {
				row, err := s.store.GetAppSettings(ctx)
				return err == nil && row.ArchiveOnMerge
			}
			s.lcm.SetArchiveOnMergeEnabled(saved)
			s.manager.SetArchiveOnMergeDefault(saved)
			if saved(ctx) {
				t.Fatal("fresh install: Archive on merge is on, want the fork default off")
			}
			if on {
				if err := s.store.SetArchiveOnMerge(ctx, true, time.Now()); err != nil {
					t.Fatal(err)
				}
			}

			rec := s.spawnWorker(t, "")
			if rec.TerminateOnPRMerge != on {
				t.Fatalf("spawned worker TerminateOnPRMerge = %v, want %v", rec.TerminateOnPRMerge, on)
			}
			worktree := rec.Metadata.WorkspacePath
			head := s.commit(t, worktree, "README.md", "first change\n")
			writeFile(t, s.repo+"/README.md", "first change\n")
			runGit(t, s.git, s.repo, "commit", "-am", "squashed")
			runGit(t, s.git, s.repo, "push", "origin", "HEAD:main")
			squashed := gitOutput(t, s.git, s.repo, "rev-parse", "HEAD")
			url := "https://github.com/o/r/pull/1"
			at := time.Now()
			if err := s.store.WriteSCMObservation(ctx, domain.PullRequest{
				URL: url, SessionID: rec.ID, Number: 1, Merged: true, HeadSHA: head, MergeCommitSHA: squashed, MergedAtProvider: at, UpdatedAt: at,
			}, nil, nil, nil, nil, ports.ReviewWritePreserve); err != nil {
				t.Fatal(err)
			}
			if err := s.prs.ApplyObservation(ctx, rec.ID, ports.PRObservation{Fetched: true, URL: url, Number: 1, Merged: true}); err != nil {
				t.Fatal(err)
			}

			after, _, err := s.store.GetSession(ctx, rec.ID)
			if err != nil {
				t.Fatal(err)
			}
			if on {
				requireGone(t, worktree)
				if !after.IsTerminated {
					t.Fatal("switch on: merged worker is still open, want it archived")
				}
				return
			}
			if after.IsTerminated {
				t.Fatal("default off: merged worker was archived, want it kept")
			}
			if _, err := os.Stat(worktree); err != nil {
				t.Fatalf("default off: worktree %s: %v, want it kept", worktree, err)
			}
		})
	}
}
