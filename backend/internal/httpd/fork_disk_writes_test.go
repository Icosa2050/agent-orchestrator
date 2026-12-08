package httpd

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	chatsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/chat"
	sessionsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/session"
)

type forkDiskSessions struct{ controllers.SessionService }

func (forkDiskSessions) ListPage(context.Context, sessionsvc.ListFilter) (sessionsvc.ListPage, error) {
	return sessionsvc.ListPage{}, nil
}

type forkDiskConversations struct {
	controllers.ConversationService
}

func (forkDiskConversations) Snapshot(context.Context, domain.SessionID) (chatsvc.Snapshot, error) {
	return chatsvc.Snapshot{}, nil
}

func forkDiskRouter(extensions ...func(chi.Router)) chi.Router {
	return NewRouterWithControl(config.Config{}, discardLogger(), nil, APIDeps{
		Sessions:      forkDiskSessions{},
		Conversations: forkDiskConversations{},
		Extensions:    extensions,
	}, ControlDeps{})
}

// The polled session list and conversation transcripts must never land in
// Chromium's disk cache, on the loopback listener or the LAN listener chain.
func TestForkDiskNoStoreOnPolledAPIResponses(t *testing.T) {
	router := forkDiskRouter()
	handlers := map[string]http.Handler{
		"loopback": router,
		"lan":      lanControlBlock(remoteJSONCompression(router)),
	}
	for name, handler := range handlers {
		for _, path := range []string{"/api/v1/sessions", "/api/v1/sessions/ao-1/conversation"} {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s: status %d %s", name, path, rec.Code, rec.Body)
			}
			if got := rec.Header().Values("Cache-Control"); len(got) != 1 || got[0] != "no-store" {
				t.Errorf("%s %s: Cache-Control = %q, want [no-store]", name, path, got)
			}
		}
	}
}

// Errors from the API (unknown route, unimplemented service) are not cached either.
func TestForkDiskNoStoreOnAPIErrors(t *testing.T) {
	router := NewRouterWithControl(config.Config{}, discardLogger(), nil, APIDeps{}, ControlDeps{})
	for _, path := range []string{"/api/v1/no-such-route", "/api/v1/sessions"} {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code < http.StatusBadRequest {
			t.Fatalf("%s: status %d, want an error", path, rec.Code)
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control = %q, want no-store", path, got)
		}
	}
}

// A handler that chooses its own caching (artifact files, preview pages and
// event streams do) keeps exactly its value.
func TestForkDiskHandlerCacheControlWins(t *testing.T) {
	router := forkDiskRouter(func(r chi.Router) {
		r.Get("/api/v1/fork-disk-own", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("ETag", `"v1"`)
			w.Header().Set("Cache-Control", "private, no-cache")
			_, _ = w.Write([]byte("ok"))
		})
	})
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/fork-disk-own", nil))
	if got := rec.Header().Values("Cache-Control"); len(got) != 1 || got[0] != "private, no-cache" {
		t.Fatalf("Cache-Control = %q, want [private, no-cache]", got)
	}
}

// Only the JSON API is affected: other paths keep whatever they set.
func TestForkDiskLeavesNonAPIPathsAlone(t *testing.T) {
	for _, path := range []string{"/", "/api/v10/x", "/api/v1x", "/preview/x"} {
		if forkIsAPIPath(path) {
			t.Errorf("%s counted as API path", path)
		}
	}
	for _, path := range []string{"/api/v1", "/api/v1/", "/api/v1/sessions"} {
		if !forkIsAPIPath(path) {
			t.Errorf("%s not counted as API path", path)
		}
	}
	rec := httptest.NewRecorder()
	forkDiskRouter().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/no-such-page", nil))
	if got := rec.Header().Get("Cache-Control"); got != "" {
		t.Fatalf("non-API Cache-Control = %q, want none", got)
	}
}

// Successful polls of the quiet routes log below DEBUG, so the daemon's
// DEBUG-level logger drops them; their errors and every other route keep INFO.
func TestForkDiskQuietPollRoutesLogBelowDebug(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	status := http.StatusOK
	handler := requestLoggerWithCapture(log, nil, nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
	}))
	serve := func(method, path string) string {
		buf.Reset()
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, path, nil))
		return buf.String()
	}
	for path := range forkQuietPollPaths {
		if out := serve(http.MethodGet, path); out != "" {
			t.Errorf("GET %s logged by a DEBUG logger: %s", path, out)
		}
	}
	// Upstream (sync 2026-12-07 pass 2) logs every fast successful read at
	// trace, which already covers the fork's quiet polls; writes and errors on
	// any route still log at INFO.
	for _, path := range []string{"/api/v1/sessions", "/api/v1/sessions/ao-1/conversation"} {
		if out := serve(http.MethodGet, path); out != "" {
			t.Errorf("successful GET %s logged by a DEBUG logger: %s", path, out)
		}
		if out := serve(http.MethodPost, path); !strings.Contains(out, "http request") {
			t.Errorf("POST %s not logged at INFO", path)
		}
	}
	if out := serve(http.MethodPost, "/api/v1/awake"); !strings.Contains(out, "http request") {
		t.Error("POST /api/v1/awake not logged at INFO")
	}
	status = http.StatusServiceUnavailable
	if out := serve(http.MethodGet, "/api/v1/mobile/status"); !strings.Contains(out, "http request") {
		t.Error("failed GET /api/v1/mobile/status not logged at INFO")
	}
}

// The reverse-proxied routes keep exactly the proxied app's own caching:
// ReverseProxy adds upstream headers, so a preset no-store would sit beside it.
func TestForkDiskProxiedRoutesKeepUpstreamCacheControl(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		_, _ = w.Write([]byte("asset"))
	}))
	defer upstream.Close()
	target, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := forkAPINoStore(httputil.NewSingleHostReverseProxy(target))
	for _, path := range []string{"/api/v1/sessions/ao-1/preview/app/main.js", "/api/v1/sessions/ao-1/agent-browser/download/x", "/api/v1/sessions/ao-1/device/hub/stream"} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if got := rec.Header().Values("Cache-Control"); len(got) != 1 || got[0] != "public, max-age=31536000, immutable" {
			t.Errorf("%s: Cache-Control = %q, want only the upstream value", path, got)
		}
	}
	for path, want := range map[string]bool{
		"/api/v1/sessions/ao-1/preview/app/":          true,
		"/api/v1/sessions/ao-1/agent-browser/ws/cdp":  true,
		"/api/v1/sessions/ao-1/device/hub/stream":     true,
		"/api/v1/sessions/ao-1/device/screenshot":     false,
		"/api/v1/sessions/ao-1/preview/app":           false,
		"/api/v1/sessions/ao-1/conversation":          false,
		"/api/v1/sessions":                            false,
		"/api/v1/projects/p/sessions/x/preview/app/a": false,
	} {
		if got := forkIsProxiedAPIPath(path); got != want {
			t.Errorf("forkIsProxiedAPIPath(%q) = %t, want %t", path, got, want)
		}
	}
}

// forkIsProxiedAPIPath lists every httputil.ReverseProxy route under /api/v1.
// A new one must be added there, or its app's Cache-Control gets a no-store
// beside it.
func TestForkDiskKnowsEveryAPIReverseProxy(t *testing.T) {
	files, err := filepath.Glob("controllers/*.go")
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		src, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		count += strings.Count(string(src), "httputil.ReverseProxy{") + strings.Count(string(src), "httputil.NewSingleHostReverseProxy(")
	}
	if count != 3 {
		t.Fatalf("controllers construct %d reverse proxies, forkIsProxiedAPIPath knows 3 (previewApp, agentBrowser, device hub): update it", count)
	}
}
