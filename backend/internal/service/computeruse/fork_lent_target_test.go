package computeruse

import (
	"context"
	"testing"
)

// Fork: lend seam (FORK.md, "Lent computer use checks the chat's target"). A
// chat set up on Mac A must not drive Mac B's screen when B lends it: the call
// is refused with COMPUTER_USE_TARGET_CHANGED and nothing reaches the lender.
// An empty target and the lending Mac's own host ID still pass.
func TestForkLentCallChecksTheChatTarget(t *testing.T) {
	local := newTestService(t, &fakeDriver{missing: true}, "linux")
	lender := &fakeScreenLender{mac: "MacBook Air", macID: "h_b", on: true}
	lender.value = asJSONValue(t, RemoteCallResult{Tool: "click", Result: map[string]any{"ok": true}})
	local.UseLender(lender)

	_, err := local.Call(context.Background(), CallRequest{Tool: "click", Arguments: map[string]any{"x": 10, "y": 20}, SessionID: "ao-12", Target: "h_a"})
	wantCode(t, err, "COMPUTER_USE_TARGET_CHANGED")
	if len(lender.actions) != 0 {
		t.Fatalf("a call for Mac A reached lender B: %v", lender.actions)
	}

	for _, target := range []string{"", "h_b"} {
		if _, err := local.Call(context.Background(), CallRequest{Tool: "click", SessionID: "ao-12", Target: target}); err != nil {
			t.Fatalf("target %q: Call() error = %v", target, err)
		}
	}
	if len(lender.actions) != 2 {
		t.Fatalf("lender actions = %v, want the empty and the matching target", lender.actions)
	}
}
