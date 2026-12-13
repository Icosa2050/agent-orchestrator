package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
)

// Upstream's move tests (session_move_test.go) keep testing upstream's move
// code; the fork guard below turns the bypass off to test the refusal.
func init() { forkMoveTestBypass = true }

// Fork: move disabled (FORK.md, "Move disabled"). `ao session move` and
// `ao project move` refuse with MOVE_DISABLED_IN_FORK and exit code 5 before
// they resolve a host or send any request; --status still reads the move.
func TestForkMoveDisabledCLI(t *testing.T) {
	if forkmove.Enabled {
		t.Fatal("forkmove.Enabled is true: moving was turned back on; update FORK.md (Move disabled) and these guard tests")
	}
	forkMoveTestBypass = false
	t.Cleanup(func() { forkMoveTestBypass = true })

	for _, args := range [][]string{
		{"session", "move", "web-1", "--to", "build box"},
		{"session", "move", "web-1", "--to", "build box", "--stop-turn"},
		{"project", "move", "web", "--to", "build box"},
	} {
		d := &moveDaemons{there: `{"projects":[{"id":"web-b","repoKey":"github.com/acme/web"}]}`}
		d.start(t)
		_, err := d.exec(t, args...)
		if ExitCode(err) != exitRefused || err == nil || !strings.Contains(err.Error(), forkmove.Code) || !strings.Contains(err.Error(), forkmove.Message) {
			t.Fatalf("ao %s: exit %d (%v), want %d with %s", strings.Join(args, " "), ExitCode(err), err, exitRefused, forkmove.Code)
		}
		if d.started != nil {
			t.Fatalf("ao %s started a move: %v", strings.Join(args, " "), d.started)
		}
	}

	d := &moveDaemons{}
	d.start(t)
	if _, err := d.exec(t, "session", "move", "web-1", "--status"); err != nil || d.polls != 1 {
		t.Fatalf("--status: err %v, polls %d; reading a move must still work", err, d.polls)
	}
}

// Only this test file may turn the bypass on.
func TestForkMoveDisabledBypassIsTestOnly(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(src), "forkMoveTestBypass =") {
			t.Fatalf("%s assigns forkMoveTestBypass; only fork_move_disabled_test.go may", f)
		}
	}
	for _, f := range []string{"session_move.go", "project_move.go"} {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(src), "if err := forkRefuseMove(); err != nil { // Fork: move disabled") {
			t.Fatalf("%s no longer refuses moves (Fork: move disabled seam)", f)
		}
	}
}
