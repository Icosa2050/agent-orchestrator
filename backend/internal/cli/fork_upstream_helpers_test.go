package cli

import (
	"strings"
	"testing"
	"time"
)

// Fork (FORK.md): upstream defines these test helpers in login_test.go, which
// the fork removes with its account/Cloud CLI tests. Upstream tests that still
// use them (session_move_test.go, #11233) get them here.

// fakeClock advances only when the command sleeps, so waits and expiry
// run instantly.
type fakeClock struct{ now time.Time }

func (c *fakeClock) deps() Deps {
	c.now = time.Unix(1_000_000, 0)
	return Deps{Now: func() time.Time { return c.now }, Sleep: func(d time.Duration) { c.now = c.now.Add(d) }}
}

func wantOutput(t *testing.T, out string, parts ...string) {
	t.Helper()
	for _, part := range parts {
		if !strings.Contains(out, part) {
			t.Fatalf("output %q missing %q", out, part)
		}
	}
}
