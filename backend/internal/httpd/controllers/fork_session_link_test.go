package controllers

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Fork (FORK.md, sync 2026-12-07 pass 2, M6): session links open the local
// desktop app through the fork's scheme, never a hosted orchestrator.inc page.
// The HTTP shape is covered by TestSessionsAPI_URLOpensTheSessionOnThisMachine.
func TestForkSessionLinkURLIsLocal(t *testing.T) {
	for _, tc := range []struct {
		host    string
		project domain.ProjectID
		id      domain.SessionID
		want    string
	}{
		{"h_1", "ao", "ao-1", "icosa-orchestrator://sessions/ao/ao-1?host=h_1"},
		{"", "ao", "ao-1", "icosa-orchestrator://sessions/ao/ao-1"},
		{"h 1", "", "solo 1", "icosa-orchestrator://sessions/__standalone__/solo%201?host=h+1"},
		{"h_1", "a/b", "x", "icosa-orchestrator://sessions/a%2Fb/x?host=h_1"},
	} {
		if got := sessionLinkURL(tc.host, tc.project, tc.id); got != tc.want {
			t.Fatalf("sessionLinkURL(%q, %q, %q) = %q, want %q", tc.host, tc.project, tc.id, got, tc.want)
		}
	}
	// No controller builds a hosted link a later sync could bring back.
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), "orchestrator.inc/open") {
			t.Fatalf("%s builds an orchestrator.inc/open link", file)
		}
	}
}
