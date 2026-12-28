//go:build !windows

package runtimeselect

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/process"
)

// StopTmuxPanes stops what an older version left running in tmux for dataDir.
func StopTmuxPanes(ctx context.Context, dataDir string, log *slog.Logger) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	out, err := process.CommandContext(ctx, "ps", "-axww", "-o", "pid=,ppid=,pgid=,args=").Output()
	if err != nil {
		log.Warn("could not look for sessions left in tmux", "err", err)
		return
	}
	var wg sync.WaitGroup
	for _, pid := range tmuxPanePIDs(string(out), dataDir) {
		wg.Go(func() {
			if err := process.TerminateGroup(pid, 3*time.Second); err != nil {
				log.Warn("could not stop a session an older version left in tmux", "pid", pid, "err", err)
				return
			}
			log.Info("stopped a session an older version left in tmux", "pid", pid)
		})
	}
	wg.Wait()
	if err := os.RemoveAll(filepath.Join(dataDir, "runtime-env")); err != nil {
		log.Warn("could not remove launch files an older version left", "err", err)
	}
}

func tmuxPanePIDs(ps, dataDir string) []int {
	tmux := map[string]bool{}
	for line := range strings.Lines(ps) {
		if fields := strings.Fields(line); len(fields) >= 4 && strings.HasPrefix(filepath.Base(fields[3]), "tmux") {
			tmux[fields[0]] = true
		}
	}
	var pids []int
	for line := range strings.Lines(ps) {
		fields := strings.Fields(line)
		// Fork: tmux seam (FORK.md): only a pane whose parent is a tmux server.
		if len(fields) < 7 || !tmux[fields[1]] || fields[0] != fields[2] || fields[4] != "-c" || fields[5] != "cd" || !strings.Contains(line, "' || exit; ") {
			continue
		}
		if !strings.Contains(line, " -c cd '"+dataDir+"/") &&
			!strings.Contains(line, " . '"+filepath.Join(dataDir, "runtime-env", "launch-")) &&
			!strings.Contains(line, "; export AO_DATA_DIR='"+dataDir+"'; ") {
			continue
		}
		if pid, err := strconv.Atoi(fields[0]); err == nil {
			pids = append(pids, pid)
		}
	}
	return pids
}
