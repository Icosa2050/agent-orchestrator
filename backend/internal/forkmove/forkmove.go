// Package forkmove is the fork's single switch for moving sessions and
// projects between computers (upstream #11233 and its project move).
//
// Fork: move disabled (FORK.md, "Move disabled"). Upstream's move code has
// known data-loss and double-run issues (PR #67 review), so the fork turns
// every entry point off instead of patching upstream's move internals: the
// daemon routes that prepare, send, receive, commit or start a move
// (httpd/fork_move_disabled.go), `ao session move` and `ao project move`
// (cli/fork_move_disabled.go), and the desktop IPC
// (frontend/src/shared/fork-move.ts). To turn moving back on, set Enabled to
// true here and FORK_MOVE_ENABLED in fork-move.ts, then update the guard tests
// (TestForkMoveDisabled*, fork-move-disabled.test.ts).
package forkmove

// Enabled reports whether session and project moves may run in this build.
const Enabled = false

// Code is the stable error code every refused move entry point returns.
const Code = "MOVE_DISABLED_IN_FORK"

// Message is the user-facing refusal for every move entry point.
const Message = "Moving sessions between computers is turned off in this build until upstream fixes known data-loss issues"

// testBypass lets upstream's own move tests keep exercising the move code
// while moving is off. Only *_test.go files may turn it on (AllowInTests);
// TestForkMoveDisabledBypassIsTestOnly checks that.
var testBypass bool

// AllowInTests turns the test-only bypass on or off. Production code must
// never call it.
func AllowInTests(on bool) { testBypass = on }

// Allowed reports whether a move entry point may run: moving is on, or a test
// of upstream's move code turned the bypass on.
func Allowed() bool { return Enabled || testBypass }
