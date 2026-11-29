package hostupdate

import (
	"context"
	"errors"
	"testing"
)

// Fork (FORK.md): a paired computer must not make a fork host fetch and run
// upstream's setup-self-hosted.sh (installerURL), which would install
// upstream's release over the fork.
func TestForkHostUpdateNeverPicksSelfHostedService(t *testing.T) {
	if forkSelfHostedServiceUpdates {
		t.Fatal("self-hosted service updates are enabled; they run upstream's installer")
	}
	t.Setenv("AO_OWNER", "")
	u := New("1.2.3", t.TempDir(), nil)
	ran := false
	u.run = func(context.Context, string, ...string) ([]byte, error) { ran = true; return nil, nil }
	if st := u.Status(context.Background()); st.Supported || st.Method != "" {
		t.Fatalf("Status = %+v, want unsupported with no method", st)
	}
	if err := u.Start(context.Background(), ""); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("Start = %v, want ErrUnsupported", err)
	}
	if ran {
		t.Fatal("Start ran a command on an unsupported host")
	}
}
