package controllers_test

import "github.com/aoagents/agent-orchestrator/backend/internal/forkmove"

// Fork: move disabled (FORK.md, "Move disabled"). Upstream's transfer and
// move controller tests (session_transfer_test.go) serve through the real
// router, whose fork gate refuses moves; they keep testing upstream's
// controllers through the test-only bypass. The gate itself is tested in
// httpd (TestForkMoveDisabled*).
func init() { forkmove.AllowInTests(true) }
