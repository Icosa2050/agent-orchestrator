package hostupdate

import (
	"context"
	"errors"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/browserruntime"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

type forkFakeApp struct{ calls int }

func (a *forkFakeApp) Execute(context.Context, domain.SessionID, string, map[string]interface{}) (browserruntime.Result, error) {
	a.calls++
	return browserruntime.Result{}, nil
}

// Fork (FORK.md): a paired computer must not make a fork host fetch and run
// upstream's setup-self-hosted.sh (installerURL), which would install
// upstream's release over the fork; and the local-distribution desktop app
// cannot update itself remotely. Every host reports unsupported.
func TestForkHostUpdateNeverOffersRemoteUpdates(t *testing.T) {
	if forkRemoteHostUpdates {
		t.Fatal("remote host updates are enabled")
	}
	for _, owner := range []string{"", "app"} {
		t.Setenv("AO_OWNER", owner)
		app := &forkFakeApp{}
		u := New("1.2.3", t.TempDir(), app)
		ran := false
		u.run = func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }
		if st := u.Status(context.Background()); st.Supported || st.Method != "" || st.Version != "1.2.3" {
			t.Fatalf("AO_OWNER=%q: Status = %+v, want unsupported with the version and no method", owner, st)
		}
		if err := u.Start(context.Background(), "1.2.4"); !errors.Is(err, ErrUnsupported) {
			t.Fatalf("AO_OWNER=%q: Start = %v, want ErrUnsupported", owner, err)
		}
		if ran || app.calls != 0 {
			t.Fatalf("AO_OWNER=%q: an unsupported host ran a command (%v) or asked its app (%d)", owner, ran, app.calls)
		}
	}
}
