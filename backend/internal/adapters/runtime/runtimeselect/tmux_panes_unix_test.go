//go:build !windows

package runtimeselect

import (
	"slices"
	"strings"
	"testing"
)

const tmuxPanesPS = `    1     0     1 /sbin/launchd
   50     1    50 tmux new-session -d -s ao
  100    50   100 /bin/zsh -c cd '/w/a' || exit; . '/home/me/.ao/data/runtime-env/launch-1.env'; exec claude
  200    50   200 /bin/bash -c cd '/w/b' || exit; export AO_DATA_DIR='/home/me/.ao/data'; export AO_SESSION_ID='b'; codex
  201   200   200 codex
  300    50   300 /bin/zsh -c cd '/w/c' || exit; . '/home/me/.ao/dev/lab/data/runtime-env/launch-2.env'; exec claude
  400    50   400 /bin/zsh -c cd '/w/d' || exit; export AO_DATA_DIR='/home/me/.ao/data-2'; codex
  500    50   500 /bin/zsh -c cd /home/me/.ao/data && grep AO_DATA_DIR='/home/me/.ao/data' notes
  601    50   600 /bin/zsh -c cd '/w/e' || exit; . '/home/me/.ao/data/runtime-env/launch-3.env'; exec claude
  700    50   700 /bin/bash -c cd '/home/me/.ao/data/worktrees/p/s-1' || exit; unset NO_COLOR; '/bin/bash'; exec "${SHELL:-/bin/sh}" -i
  800    50   800 /bin/bash -c cd '/home/me/.ao/data-2/worktrees/p/s-1' || exit; '/bin/bash'; exec "${SHELL:-/bin/sh}" -i
  900    50   900 /bin/sh -c cd '/home/me/.ao/data/worktrees/p/s-2' && npm run dev
  710    50   710 /bin/zsh -c cd '/home/me/.ao/data/worktrees/p/s-3' || exit; '/bin/zsh'; if [ -n "${SHELL:-}" ]; then exec "$SHELL" -i; else exec '/bin/zsh' -i; fi
  960    50   960 /bin/sh -c cd '/home/me/.ao/data/worktrees/p/s-1' || exit; make build; echo done
  950     1   950 /bin/sh -c cd '/home/me/.ao/data/worktrees/p/s-1' || exit; make build; echo done
`

func TestTmuxPanePIDsFindsOnlyThisDataDirsPanes(t *testing.T) {
	if got, want := tmuxPanePIDs(tmuxPanesPS, "/home/me/.ao/data"), []int{100, 200, 700, 710}; !slices.Equal(got, want) {
		t.Fatalf("pids = %v, want %v", got, want)
	}
}

// Fork: tmux seam (FORK.md).
func TestForkTmuxPanePIDsNeedATmuxParent(t *testing.T) {
	noTmux := strings.Replace(tmuxPanesPS, "tmux new-session -d -s ao", "/usr/sbin/sshd -D", 1)
	if got := tmuxPanePIDs(noTmux, "/home/me/.ao/data"); len(got) != 0 {
		t.Fatalf("pids = %v without a tmux server, want none", got)
	}
	if got := tmuxPanePIDs(tmuxPanesPS, "/home/me/.ao/data"); slices.Contains(got, 960) || slices.Contains(got, 950) {
		t.Fatalf("pids = %v, want no user command that only runs in a worktree", got)
	}
}
