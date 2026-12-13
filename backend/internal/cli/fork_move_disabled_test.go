package cli

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
)

// Upstream's move tests (session_move_test.go) keep testing upstream's move
// code; the fork guard below turns the bypass off to test the refusal.
func init() { forkmove.AllowInTests(true) }

// Fork: move disabled (FORK.md, "Move disabled"). `ao session move` and
// `ao project move` refuse with MOVE_DISABLED_IN_FORK and exit code 5 before
// they resolve a host or send any request; --status still reads the move.
func TestForkMoveDisabledCLI(t *testing.T) {
	if forkmove.Enabled {
		t.Fatal("forkmove.Enabled is true: moving was turned back on; update FORK.md (Move disabled) and these guard tests")
	}
	forkmove.AllowInTests(false)
	t.Cleanup(func() { forkmove.AllowInTests(true) })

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

// Only test files may turn the bypass on, and both CLI move commands keep
// their refusal seam.
func TestForkMoveDisabledBypassIsTestOnly(t *testing.T) {
	root := filepath.Join("..")
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || filepath.ToSlash(path) == "../forkmove/forkmove.go" {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if strings.Contains(string(src), "AllowInTests(") {
			t.Errorf("%s calls forkmove.AllowInTests; only test files may", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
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
