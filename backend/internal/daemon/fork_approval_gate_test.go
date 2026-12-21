package daemon

import (
	"os"
	"strings"
	"testing"
)

// Fork (FORK.md, "Browser approval gate"): consequential agent browser actions
// wait for the user. Upstream #11025 removed the gate; the fork keeps it, so the
// daemon must still open it, hand it to the browser service, refuse when it
// cannot load, and serve its API.
func TestForkBrowserApprovalGateIsWired(t *testing.T) {
	raw, err := os.ReadFile("daemon.go")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	for _, want := range []string{
		`approval.Open(filepath.Join(cfg.DataDir, "approvals"))`,
		"browserService.ApprovalsUnavailable(err)",
		"browserService.UseApprovals(gate, 0)",
		"Approvals:                approvals,",
		"Fork: approval seam",
	} {
		if !strings.Contains(src, want) {
			t.Errorf("daemon.go no longer has %q; the browser approval gate must stay wired", want)
		}
	}
}
