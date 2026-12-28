package cli

// Fork (FORK.md, sync 2026-12-07 pass 2): the CLI host model stays local.
// TestRemoteHost* keep the protected `ao remote-host` capability (now upstream's
// hidden alias of `ao remote`) covered; TestFork* pin the seams in
// fork_account_cli.go, fork_remote.go and fleet.go.

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/caller"
	"github.com/aoagents/agent-orchestrator/backend/internal/runfile"
)

// forkListenerDaemon is a loopback daemon that answers the mobile control
// routes and records every request it gets.
type forkListenerDaemon struct {
	mu       sync.Mutex
	requests []string
	enabled  bool
}

func (d *forkListenerDaemon) seen() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]string(nil), d.requests...)
}

func newForkListenerDaemon(t *testing.T) *forkListenerDaemon {
	t.Helper()
	cfg := setConfigEnv(t)
	t.Setenv("AO_HOST", "")
	d := &forkListenerDaemon{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		if !strings.HasPrefix(r.URL.Path, "/internal/") { // the CLI's own loopback telemetry hook
			d.requests = append(d.requests, r.Method+" "+r.URL.Path)
		}
		enabled := d.enabled
		d.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		status := func(on bool) string {
			if !on {
				return `{"enabled":false,"hostId":"host-a"}`
			}
			return `{"enabled":true,"hostId":"host-a","endpoints":[{"kind":"lan","host":"192.168.1.10","port":3011,"secure":false}],"password":"pairing-secret"}`
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /api/v1/mobile/enable-lan-only":
			d.mu.Lock()
			d.enabled = true
			d.mu.Unlock()
			_, _ = io.WriteString(w, status(true))
		case "POST /api/v1/mobile/remote-access", "POST /api/v1/mobile/enable-tunnel-only":
			_, _ = io.WriteString(w, `{"enabled":true,"hostId":"host-a","password":"pairing-secret","endpoints":[{"kind":"lan","host":"192.168.1.10","port":3011}],"tunnel":{"supported":true,"running":true}}`)
		case "GET /api/v1/mobile/status":
			_, _ = io.WriteString(w, status(enabled))
		case "POST /api/v1/mobile/disable":
			d.mu.Lock()
			d.enabled = false
			d.mu.Unlock()
			_, _ = io.WriteString(w, status(false))
		case "POST /api/v1/mobile/pairing-code":
			_, _ = io.WriteString(w, `{"code":"ABCD-1234","expiresAt":"2026-12-07T12:10:00Z","hostId":"host-a","endpoints":[{"kind":"lan","host":"192.168.1.10","port":3011}]}`)
		case "GET /api/v1/mobile/devices":
			_, _ = io.WriteString(w, `{"devices":[{"id":"dev-1","kind":"device","deviceName":"iPhone","platform":"ios"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	writeRunFileFor(t, cfg, srv)
	return d
}

// forkOffLoopbackTransport fails the test on any request that leaves loopback,
// so account sign-in, the Cloud control plane or WorkOS can never be reached.
func forkOffLoopbackTransport(t *testing.T) *http.Client {
	return &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		host := r.URL.Hostname()
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			t.Errorf("request left this machine: %s %s", r.Method, r.URL)
			return nil, errors.New("off-loopback request")
		}
		return http.DefaultTransport.RoundTrip(r)
	})}
}

func forkListenerDeps(t *testing.T) Deps {
	return Deps{ProcessAlive: func(int) bool { return true }, HTTPClient: forkOffLoopbackTransport(t)}
}

func TestRemoteHostEnableIsLANOnlyWithoutAccount(t *testing.T) {
	d := newForkListenerDaemon(t)
	out, errOut, err := executeCLI(t, forkListenerDeps(t), "remote-host", "enable")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.seen(), ","); got != "POST /api/v1/mobile/enable-lan-only,POST /api/v1/mobile/pairing-code" {
		t.Fatalf("requests = %s", got)
	}
	if !strings.Contains(out, "http://192.168.1.10:3011") || !strings.Contains(errOut, "ao remote on --lan-only") {
		t.Fatalf("out %q err %q", out, errOut)
	}
}

func TestRemoteHostStatusReadsTheLocalListener(t *testing.T) {
	d := newForkListenerDaemon(t)
	out, errOut, err := executeCLI(t, forkListenerDeps(t), "remote-host", "status")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.seen(), ","); got != "GET /api/v1/mobile/status" {
		t.Fatalf("requests = %s", got)
	}
	if !strings.Contains(out, "Remote access is off.") || !strings.Contains(errOut, "is now `ao remote`") {
		t.Fatalf("out %q err %q", out, errOut)
	}
}

func TestRemoteHostDisableTurnsTheListenerOff(t *testing.T) {
	d := newForkListenerDaemon(t)
	out, _, err := executeCLI(t, forkListenerDeps(t), "remote-host", "disable")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.seen(), ","); got != "POST /api/v1/mobile/disable" || !strings.Contains(out, "Remote access is off.") {
		t.Fatalf("requests = %s, out %q", got, out)
	}
}

func TestRemoteHostEnableTunnelOnlyNeedsNoAccount(t *testing.T) {
	d := newForkListenerDaemon(t)
	if _, _, err := executeCLI(t, forkListenerDeps(t), "remote-host", "enable", "--tunnel-only"); err != nil {
		t.Fatal(err)
	}
	for _, request := range d.seen() {
		if strings.Contains(request, "/settings") || strings.Contains(request, "account-token") {
			t.Fatalf("tunnel-only enable looked up an account: %v", d.seen())
		}
	}
}

func TestRemoteHostLinkRefusesBeforeAnyRequest(t *testing.T) {
	d := newForkListenerDaemon(t)
	_, _, err := executeCLI(t, forkListenerDeps(t), "remote-host", "link")
	if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "not available in this local build") {
		t.Fatalf("err = %v (exit %d)", err, ExitCode(err))
	}
	if len(d.seen()) != 0 {
		t.Fatalf("requests = %v", d.seen())
	}
}

func TestRemoteHostPairPrintsAOneTimeCode(t *testing.T) {
	d := newForkListenerDaemon(t)
	d.enabled = true
	out, _, err := executeCLI(t, forkListenerDeps(t), "remote-host", "pair")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ABCD-1234") {
		t.Fatalf("out = %q", out)
	}
}

func TestRemoteHostDevicesListsPairedDevices(t *testing.T) {
	newForkListenerDaemon(t)
	out, _, err := executeCLI(t, forkListenerDeps(t), "remote-host", "devices")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "iPhone") {
		t.Fatalf("out = %q", out)
	}
}

func TestRemoteHostVerbsRefuseHostFlag(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	before := len(host.seen())
	for _, args := range [][]string{{"remote-host", "disable"}, {"remote", "off"}, {"remote", "on"}, {"remote"}} {
		_, err := env.run(t, append([]string{"--host", "mini"}, args...)...)
		if ExitCode(err) != 2 {
			t.Fatalf("%v --host: err = %v (exit %d), want a usage refusal", args, err, ExitCode(err))
		}
	}
	if len(host.seen()) != before {
		t.Fatalf("remote got %v", host.seen()[before:])
	}
}

func TestForkRemoteVerbsCoexist(t *testing.T) {
	root := NewRootCommand(Deps{})
	remote, _, err := root.Find([]string{"remote"})
	if err != nil {
		t.Fatal(err)
	}
	have := map[string]bool{}
	for _, child := range remote.Commands() {
		have[child.Name()] = true
	}
	for _, name := range []string{"on", "off", "pair", "devices", "add", "ls", "rm"} {
		if !have[name] {
			t.Fatalf("`ao remote %s` missing; have %v", name, have)
		}
	}
	for _, name := range []string{"add", "ls", "rm"} {
		cmd, _, _ := root.Find([]string{"remote", name})
		if mode, _ := remoteMode(cmd); mode != remoteAnnotationLocalOnly {
			t.Fatalf("`ao remote %s` mode = %q, want local-only", name, mode)
		}
	}
	for _, name := range []string{"on", "off", "pair", "devices"} {
		cmd, _, _ := root.Find([]string{"remote", name})
		if mode, _ := remoteMode(cmd); mode != "" {
			t.Fatalf("`ao remote %s` mode = %q, want unannotated (refused under --host)", name, mode)
		}
	}
	// Upstream's per-command --host and --org are not registered; the root's is.
	for _, path := range [][]string{{"session", "ls"}, {"task", "start"}, {"send"}} {
		cmd, _, _ := root.Find(path)
		if cmd.Flags().Lookup("org") != nil || cmd.LocalFlags().Lookup("host") != nil {
			t.Fatalf("%v registers upstream's --host/--org", path)
		}
		if cmd.Flags().Lookup("dry-run") == nil {
			t.Fatalf("%v lost --dry-run", path)
		}
	}
	if root.PersistentFlags().Lookup("host") == nil {
		t.Fatal("root --host missing")
	}
}

func TestForkRemoteOnMakesNoCloudRequest(t *testing.T) {
	d := newForkListenerDaemon(t)
	out, _, err := executeCLI(t, forkListenerDeps(t), "remote", "on")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(d.seen(), ","); got != "POST /api/v1/mobile/enable-lan-only,POST /api/v1/mobile/pairing-code" {
		t.Fatalf("requests = %s", got)
	}
	if !strings.Contains(out, "ABCD-1234") {
		t.Fatalf("out = %q", out)
	}
	_, _, err = executeCLI(t, forkListenerDeps(t), "remote", "on", "--lan")
	if err != nil {
		t.Fatal(err)
	}
	for _, request := range d.seen() {
		if strings.Contains(request, "/settings") || strings.Contains(request, "account-token") {
			t.Fatalf("`ao remote on --lan` looked up an account: %v", d.seen())
		}
	}
	_, _, err = executeCLI(t, forkListenerDeps(t), "remote", "on", "--label", "box")
	if ExitCode(err) != 2 {
		t.Fatalf("--label: err = %v (exit %d)", err, ExitCode(err))
	}
}

func TestForkLoginAndHostsRefuse(t *testing.T) {
	d := newForkListenerDaemon(t)
	t.Setenv("HOME", t.TempDir())
	for _, verb := range []string{"login", "hosts"} {
		_, _, err := executeCLI(t, forkListenerDeps(t), verb)
		if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "local build") {
			t.Fatalf("ao %s: err = %v (exit %d)", verb, err, ExitCode(err))
		}
	}
	_, _, err := executeCLI(t, forkListenerDeps(t), "cloud", "advise", "--json")
	if ExitCode(err) != exitRefused {
		t.Fatalf("ao cloud advise: err = %v (exit %d)", err, ExitCode(err))
	}
	if len(d.seen()) != 0 {
		t.Fatalf("requests = %v", d.seen())
	}
	out, _, err := executeCLI(t, forkListenerDeps(t), "logout")
	if err != nil || !strings.Contains(out, "Signed out") {
		t.Fatalf("logout: %q %v", out, err)
	}
}

func TestForkHostCloudRefused(t *testing.T) {
	d := newForkListenerDaemon(t)
	for _, args := range [][]string{
		{"--host", "cloud", "session", "ls"},
		{"--host", "Cloud", "task", "start", "brief"},
		{"--host", "cloud", "remote", "ls"},
	} {
		_, _, err := executeCLI(t, forkListenerDeps(t), args...)
		if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "Orchestrator Cloud is unavailable") {
			t.Fatalf("%v: err = %v (exit %d)", args, err, ExitCode(err))
		}
	}
	// ao token's own --host (upstream Cloud API keys) refuses any value.
	for _, args := range [][]string{
		{"token", "create", "bot", "--host", "cloud"},
		{"token", "ls", "--host", "cloud", "--org", "acme"},
		{"token", "revoke", "bot", "--host", "mini"},
	} {
		deps := forkListenerDeps(t)
		deps.HTTPClient = forkOffLoopbackTransport(t)
		_, _, err := executeCLI(t, deps, args...)
		if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "this machine only") {
			t.Fatalf("%v: err = %v (exit %d)", args, err, ExitCode(err))
		}
	}
	t.Setenv("AO_HOST", "cloud")
	_, _, err := executeCLI(t, forkListenerDeps(t), "status")
	if ExitCode(err) != exitRefused {
		t.Fatalf("AO_HOST=cloud: err = %v (exit %d)", err, ExitCode(err))
	}
	if len(d.seen()) != 0 {
		t.Fatalf("requests = %v", d.seen())
	}
}

func TestForkRemoteNameCloudReserved(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	for _, name := range []string{"cloud", "CLOUD"} {
		_, err := env.run(t, "remote", "add", name, host.srv.URL, "--code", "CODE1234")
		if ExitCode(err) != 2 || !strings.Contains(err.Error(), "reserved") {
			t.Fatalf("remote add %s: err = %v (exit %d)", name, err, ExitCode(err))
		}
	}
	if len(host.seen()) != 0 {
		t.Fatalf("a reserved name reached the host: %v", host.seen())
	}
}

func TestForkHostResolvesLocalStoreOnly(t *testing.T) {
	env := newRemoteTestEnv(t)
	env.deps.HTTPClient = forkOffLoopbackTransport(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	_, err := env.run(t, "--host", "box", "session", "ls")
	if ExitCode(err) != 2 || !strings.Contains(err.Error(), "no saved remote") {
		t.Fatalf("unknown host: err = %v (exit %d)", err, ExitCode(err))
	}
	out, err := env.run(t, "--host", "mini", "session", "ls", "--json")
	if err != nil {
		t.Fatalf("saved host: %v", err)
	}
	if !strings.Contains(out, "remote-1") {
		t.Fatalf("out = %q", out)
	}
}

// Upstream #9846, scoped to callers outside a session: nebrivo's dispatch
// helper runs `ao usage limits --host <name>` from inside an Orchestrator
// session, and must keep working even if AO_TOKEN leaked into its env.
func TestForkHostWithAgentTokenOnlyRefusedOutsideASession(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	t.Setenv("AO_TOKEN", "aot_example")
	t.Setenv("AO_SESSION_ID", "")
	before := len(host.seen())
	_, err := env.run(t, "--host", "mini", "usage", "limits")
	if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "AO_TOKEN") {
		t.Fatalf("outside a session: err = %v (exit %d)", err, ExitCode(err))
	}
	if len(host.seen()) != before {
		t.Fatalf("refused call reached the host: %v", host.seen()[before:])
	}
	t.Setenv("AO_SESSION_ID", "nebrivo-7")
	out, err := env.run(t, "--host", "mini", "usage", "limits")
	if err != nil || !strings.Contains(out, "codex host-r@example.com") {
		t.Fatalf("inside a session: %q %v", out, err)
	}
}

// The same rule covers --fleet (PR #65 review): it reads every saved remote
// with its device token, so an AO_TOKEN caller outside a session is refused
// before any remote is probed; inside a session the fleet read still works.
func TestForkHostFleetWithAgentTokenOnlyRefusedOutsideASession(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	t.Setenv("AO_TOKEN", "aot_example")
	t.Setenv("AO_SESSION_ID", "")
	before := len(host.seen())
	for _, args := range [][]string{{"session", "ls", "--fleet", "--json"}, {"usage", "limits", "--fleet"}} {
		_, err := env.run(t, args...)
		if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "AO_TOKEN") {
			t.Fatalf("%v outside a session: err = %v (exit %d)", args, err, ExitCode(err))
		}
	}
	if len(host.seen()) != before {
		t.Fatalf("refused fleet read reached the host: %v", host.seen()[before:])
	}
	t.Setenv("AO_SESSION_ID", "nebrivo-7")
	out, err := env.run(t, "session", "ls", "--fleet", "--json")
	if err != nil || !strings.Contains(out, "remote-1") {
		t.Fatalf("inside a session: %q %v", out, err)
	}
}

// A session's user terminal tab (AO_SHELL_TERMINAL) presents AO_TOKEN like any
// outside caller (callerSession), so the remote rule applies there too (PR #65 review).
func TestForkHostAgentTokenInSessionTerminalTabRefused(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	t.Setenv("AO_TOKEN", "aot_example")
	t.Setenv("AO_SESSION_ID", "nebrivo-7")
	t.Setenv(caller.ShellTerminalEnv, "1")
	before := len(host.seen())
	for _, args := range [][]string{{"--host", "mini", "usage", "limits"}, {"session", "ls", "--fleet", "--json"}} {
		_, err := env.run(t, args...)
		if ExitCode(err) != exitRefused || !strings.Contains(err.Error(), "AO_TOKEN") {
			t.Fatalf("%v from a session's terminal tab: err = %v (exit %d)", args, err, ExitCode(err))
		}
	}
	if len(host.seen()) != before {
		t.Fatalf("refused call reached the host: %v", host.seen()[before:])
	}
}

func TestForkDryRunRefusedWithHost(t *testing.T) {
	env := newRemoteTestEnv(t)
	host := newFakeRemoteHost(t, "host-r")
	env.add(t, "mini", host)
	before := len(host.seen())
	_, err := env.run(t, "--host", "mini", "session", "ls", "--dry-run")
	if ExitCode(err) != 2 || !strings.Contains(err.Error(), "--dry-run") {
		t.Fatalf("err = %v (exit %d)", err, ExitCode(err))
	}
	if len(host.seen()) != before {
		t.Fatalf("refused call reached the host: %v", host.seen()[before:])
	}
}

// An explicit empty --host (an unset shell variable) is a usage error, never
// a silent local run.
func TestForkHostEmptyValueRefused(t *testing.T) {
	d := newForkListenerDaemon(t)
	for _, args := range [][]string{
		{"--host", "", "session", "ls"},
		{"--host", "  ", "status"},
		{"session", "kill", "s1", "--host="},
	} {
		_, _, err := executeCLI(t, forkListenerDeps(t), args...)
		if ExitCode(err) != 2 || !strings.Contains(err.Error(), "--host needs a saved remote name") {
			t.Fatalf("%v: err = %v (exit %d)", args, err, ExitCode(err))
		}
	}
	if len(d.seen()) != 0 {
		t.Fatalf("requests = %v", d.seen())
	}
}

// Upstream #12706/#12827 pass --host to a daemon whose run file says it is
// hosted. The fork's --host names a saved remote only, so a hosted run file
// must not turn send, spawn or claim-pr into an X-AO-Host call or any write.
func TestForkHostedRunFileKeepsHostOffTheDaemon(t *testing.T) {
	clearCallerEnv(t)
	cfg := setConfigEnv(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.Method+" "+r.URL.Path+" host="+r.Header.Get("X-AO-Host"))
		mu.Unlock()
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	if err := runfile.Write(cfg.runFile, runfile.Info{PID: os.Getpid(), Port: serverPort(t, srv.URL), StartedAt: time.Unix(100, 0).UTC(), Hosted: true}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"send", "demo-1", "hello", "--host", "build"},
		{"spawn", "--host", "build", "--name", "w", "--project", "p", "--prompt", "x"},
		{"session", "claim-pr", "m-1", "https://github.com/o/r/pull/9", "--host", "build"},
		{"send", "demo-1", "hello", "--host", "cloud"},
	} {
		if _, _, err := executeCLI(t, Deps{ProcessAlive: func(int) bool { return true }}, args...); err == nil {
			t.Fatalf("%v: ran against a hosted daemon", args)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	for _, r := range seen {
		if !strings.HasSuffix(r, "host=") || !strings.HasPrefix(r, "GET ") && !strings.HasPrefix(r, "POST /internal/telemetry/cli-invoked ") {
			t.Fatalf("request reached the daemon: %v", seen)
		}
	}
}
