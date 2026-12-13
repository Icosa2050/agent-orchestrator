package gitworktree

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// Fork: PR #67 review (Codex P1). An edit to a tracked file marked
// assume-unchanged is invisible to `git status`. When it is the only change,
// StashUncommitted must still preserve it, or a move sends only HEAD and
// removes the source worktree with the edit in it.
func TestForkStashKeepsAnAssumeUnchangedOnlyEdit(t *testing.T) {
	git, _, _, repoB, wsA, wsB, info := transferPair(t, "feature/hidden-edit")
	runGit(t, git, info.Path, "update-index", "--assume-unchanged", "README.md")
	writeFile(t, info.Path, "README.md", "only edit\n")
	if got := gitOutput(t, git, info.Path, "status", "--porcelain"); got != "" {
		t.Fatalf("precondition: status should hide the edit, got %q", got)
	}

	ref, err := wsA.StashUncommitted(context.Background(), info)
	if err != nil {
		t.Fatalf("stash: %v", err)
	}
	if ref == "" {
		t.Fatal("StashUncommitted reported a clean worktree and would drop the assume-unchanged edit")
	}
	runGit(t, git, info.Path, "update-ref", "-d", ref)

	moved := moveToB(t, wsA, wsB, repoB, info, "refs/ao/preserved/tr12345678")
	if got, err := os.ReadFile(filepath.Join(moved.Path, "README.md")); err != nil || string(got) != "only edit\n" {
		t.Fatalf("moved README.md = %q, %v; want the edit", got, err)
	}
}

// A worktree whose assume-unchanged files are untouched stays clean: no ref.
func TestForkStashAssumeUnchangedWithoutEditIsClean(t *testing.T) {
	git, _, _, _, wsA, _, info := transferPair(t, "feature/hidden-clean")
	runGit(t, git, info.Path, "update-index", "--assume-unchanged", "README.md")
	ref, err := wsA.StashUncommitted(context.Background(), info)
	if err != nil || ref != "" {
		t.Fatalf("StashUncommitted = %q, %v; want a clean worktree", ref, err)
	}
}
