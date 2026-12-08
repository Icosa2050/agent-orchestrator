package httpd

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/access"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/requestscope"
	"github.com/aoagents/agent-orchestrator/backend/internal/mobilebridge"
	preview "github.com/aoagents/agent-orchestrator/backend/internal/preview"
)

// Fork: auth seam (FORK.md, sync 2026-12-07 pass 2, M1). Agent tokens
// (aot_, upstream #8921) are loopback-only: the :3011 LAN listener refuses
// them on every route, even if a registry is wired in, and the device-grade
// routes (agent accounts, usage, loopback tunnel, hooks, remote computer use)
// admit only a paired device or the account token.

func forkAgentRegistry(t *testing.T) (*access.Registry, string) {
	t.Helper()
	registry, err := access.LoadRegistry(access.TokensPath(t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	grant, err := access.NewGrant(access.LevelManage, nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	_, secret, err := registry.Create("fork-lan-probe", grant, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return registry, secret
}

func TestForkAgentTokenRefusedOnLANListener(t *testing.T) {
	h := newPairingHost(t)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	h.router.HandleFunc("/api/v1/agents/accounts", ok)
	h.router.HandleFunc("/api/v1/agents/accounts/*", ok)
	h.router.HandleFunc("/api/v1/usage/*", ok)
	h.router.HandleFunc("/api/v1/projects", ok)
	_, device := h.pair(h.code(), "fork phone")
	registry, valid := forkAgentRegistry(t)

	deviceGrade := []string{"/api/v1/agents/accounts", "/api/v1/agents/accounts/usage", "/api/v1/usage/limit-windows", "/api/v1/usage/fork/providers"}
	ordinary := []string{"/api/v1/sessions", "/api/v1/projects"}

	check := func(label string) {
		t.Helper()
		for _, tc := range []struct{ name, bearer string }{
			{"unregistered aot_", access.TokenPrefix + "0000000000000000000000000000000000000000000"},
			{"registered aot_", valid},
		} {
			for _, path := range deviceGrade {
				got, body := h.remote(http.MethodGet, path, tc.bearer, nil)
				if got != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
					t.Fatalf("%s: %s on %s: %d %v", label, tc.name, path, got, body)
				}
				if pw, pwBody := h.remote(http.MethodGet, path, "secret12", nil); pw != http.StatusUnauthorized || pwBody["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
					t.Fatalf("%s: shared password on %s: %d %v", label, path, pw, pwBody)
				}
				if got, _ := h.remote(http.MethodGet, path, device, nil); got != http.StatusOK {
					t.Fatalf("%s: paired device on %s: %d", label, path, got)
				}
			}
			for _, path := range ordinary {
				got, body := h.remote(http.MethodGet, path, tc.bearer, nil)
				if got != http.StatusUnauthorized || body["code"] != "AGENT_TOKEN_LOOPBACK_ONLY" {
					t.Fatalf("%s: %s on %s: %d %v", label, tc.name, path, got, body)
				}
				if got, _ := h.remote(http.MethodGet, path, device, nil); got != http.StatusOK {
					t.Fatalf("%s: paired device on %s: %d", label, path, got)
				}
			}
		}
	}
	// The daemon never wires the registry into the LAN listener (daemon.go).
	raw, err := os.ReadFile(filepath.Join("..", "daemon", "daemon.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i, line := range strings.Split(string(raw), "\n") {
		if code, _, _ := strings.Cut(line, "//"); strings.Contains(code, "UseAgentTokens(") {
			t.Fatalf("daemon.go:%d wires agent tokens into the LAN listener: %s", i+1, strings.TrimSpace(line))
		}
	}
	check("no registry")
	// Even if a later sync wires it back in, the listener still refuses aot_.
	h.lan.UseAgentTokens(registry)
	check("registry wired")
	// A refused agent token does not count toward the lockout: the device still works.
	if got := h.sessions(device); got != http.StatusOK {
		t.Fatalf("paired device after refusals: %d", got)
	}
}

// Every credential kind the request scope knows is either explicitly
// device-grade (device, account) or refused on device-grade routes. Parsing the
// source makes a kind upstream adds later fail closed and show up here.
func TestForkDeviceCredentialKindAllowlist(t *testing.T) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, filepath.Join("requestscope", "scope.go"), nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []requestscope.CredentialKind
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			value := spec.(*ast.ValueSpec)
			ident, ok := value.Type.(*ast.Ident)
			if !ok || ident.Name != "CredentialKind" {
				continue
			}
			for _, v := range value.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok {
					t.Fatalf("CredentialKind const is not a literal: %#v", v)
				}
				s, _ := strconv.Unquote(lit.Value)
				kinds = append(kinds, requestscope.CredentialKind(s))
			}
		}
	}
	if len(kinds) < 5 {
		t.Fatalf("found only %d credential kinds: %v", len(kinds), kinds)
	}
	allowed := map[requestscope.CredentialKind]bool{requestscope.CredentialDevice: true, requestscope.CredentialAccount: true}
	for _, kind := range append(kinds, "future-kind") {
		if got := forkDeviceGradeCredential(kind); got != allowed[kind] {
			t.Fatalf("forkDeviceGradeCredential(%q) = %v, want %v", kind, got, allowed[kind])
		}
	}
	for _, path := range []string{"/api/v1/agents/accounts", "/api/v1/agents/accounts/usage", "/api/v1/usage/fork/providers", loopbackTunnelPath} {
		if !requiresDeviceCredential(path) {
			t.Fatalf("%s is not device-grade", path)
		}
	}
}

// On loopback the access gate still honours an agent token within its grant
// (upstream #8921 behaviour the fork keeps) and refuses beyond it.
func TestForkAgentTokenWorksOnLoopbackWithinGrant(t *testing.T) {
	f := newGateFixture(t)
	read := f.token("fork-reader", access.LevelRead)
	if status, _, _ := f.do(gateCall{method: http.MethodGet, path: "/api/v1/sessions", token: read}); status != http.StatusOK {
		t.Fatalf("read token reading sessions on loopback: %d", status)
	}
	if status, _, _ := f.do(gateCall{method: http.MethodDelete, path: "/api/v1/projects/api", token: read}); status != http.StatusForbidden {
		t.Fatalf("read token deleting a project on loopback: %d", status)
	}
}

// G3: the outbound event webhook (upstream #9855) points a send path at any
// HTTPS host, so over the LAN listener only a paired device or the account
// token may read or change it; loopback is unchanged.
func TestForkWebhookRequiresDeviceCredential(t *testing.T) {
	h := newPairingHost(t)
	ok := func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }
	h.router.HandleFunc("/api/v1/webhook", ok)
	h.router.HandleFunc("/api/v1/webhook/*", ok)
	h.router.HandleFunc("/api/v1/webhooks", ok)
	_, device := h.pair(h.code(), "fork phone")
	h.lan.SetAccountTokenHash(mobilebridge.HashPassword("account-secret"))
	for _, path := range []string{"/api/v1/webhook", "/api/v1/webhook/test"} {
		for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodPost, http.MethodDelete} {
			if got, body := h.remote(method, path, "secret12", nil); got != http.StatusUnauthorized || body["code"] != "DEVICE_CREDENTIAL_REQUIRED" {
				t.Fatalf("shared password %s %s: %d %v", method, path, got, body)
			}
			for name, credential := range map[string]string{"device": device, "account": "account-secret"} {
				if got, _ := h.remote(method, path, credential, nil); got != http.StatusOK {
					t.Fatalf("%s %s %s: %d", name, method, path, got)
				}
			}
			if got, _ := h.local(method, path, nil); got != http.StatusOK {
				t.Fatalf("loopback %s %s: %d", method, path, got)
			}
		}
	}
	if got, _ := h.remote(http.MethodGet, "/api/v1/webhooks", "secret12", nil); got != http.StatusOK {
		t.Fatalf("sibling route with shared password: %d", got)
	}
}

// The unauthenticated identity probe never reaches a preview origin: the
// shared router dispatches preview hosts by Host before routing, so a probe
// with a preview Host is treated like any other request and needs a credential.
func TestForkIdentityProbeIgnoresPreviewHost(t *testing.T) {
	h := newPairingHost(t)
	link, err := preview.FileURL("http://127.0.0.1:3001", "ao-1", "index.html")
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(link)
	if err != nil {
		t.Fatal(err)
	}
	if !isPreviewHost(u.Host) {
		t.Fatalf("%s is not a preview host", u.Host)
	}
	probe := func(host string) int {
		req, _ := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", h.port, identityProbePath), nil)
		req.Host = host
		resp, err := (&http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if got := probe(u.Host); got != http.StatusUnauthorized {
		t.Fatalf("identity probe with preview Host %s: %d, want 401", u.Host, got)
	}
	if got := probe(fmt.Sprintf("127.0.0.1:%d", h.port)); got == http.StatusUnauthorized {
		t.Fatalf("plain identity probe now needs a credential: %d", got)
	}
}
