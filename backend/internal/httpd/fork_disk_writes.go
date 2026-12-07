package httpd

import (
	"log/slog"
	"net/http"
	"strings"
	"time"
)

// Fork: disk seam (FORK.md). Keeps the desktop app from wearing out the SSD.
//
// The daemon's JSON API answered without any Cache-Control, so Chromium's
// network process stored every polled response (a 4.6 MB session list every
// ~11 s, full conversation transcripts) in ~/.ao/electron/Cache and evicted it
// again as the cache hit its cap: ~100 GB of writes a day on the owner's
// machine. API responses are live state; nothing ever reads them back from
// that cache.

// forkAPINoStore marks every /api/v1 response as not storable unless the
// handler sets its own Cache-Control. Handlers write their headers after this
// runs, so a handler's own value (an ETag-validated "private, no-cache" on
// artifact files and preview pages, "no-cache" on event streams) replaces the
// default. The router serves the loopback and the LAN listener alike, and the
// desktop remote proxy forwards response headers unchanged.
//
// The three reverse proxies under /api/v1 are left alone: httputil.ReverseProxy
// adds the upstream app's headers to these, so a preset no-store would sit next
// to the proxied app's own Cache-Control and override it.
func forkAPINoStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if forkIsAPIPath(r.URL.Path) && !forkIsProxiedAPIPath(r.URL.Path) && w.Header().Get("Cache-Control") == "" {
			w.Header().Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func forkIsAPIPath(path string) bool {
	return path == "/api/v1" || strings.HasPrefix(path, "/api/v1/")
}

// forkIsProxiedAPIPath matches /api/v1/sessions/{sessionId}/preview/app/*,
// /api/v1/sessions/{sessionId}/agent-browser/* and
// /api/v1/sessions/{sessionId}/device/hub/*, the routes served by
// httputil.ReverseProxy (controllers.SessionsController previewApp and
// agentBrowser, controllers.DevicesController's device hub, upstream sync
// 2026-11-29).
func forkIsProxiedAPIPath(path string) bool {
	rest, ok := strings.CutPrefix(path, "/api/v1/sessions/")
	if !ok {
		return false
	}
	_, tail, ok := strings.Cut(rest, "/")
	return ok && (strings.HasPrefix(tail, "preview/app/") || strings.HasPrefix(tail, "agent-browser/") || strings.HasPrefix(tail, "device/hub/"))
}

// forkQuietPollPaths are read-only routes the renderer polls every few
// seconds; together they made up most of the ~66,000 access-log lines a day.
// The daemon's logger runs at DEBUG (daemon.newDaemonLogger), so DEBUG alone
// would still write them: a successful poll logs at forkLevelTrace, below
// DEBUG, which that logger drops. Errors and every other route stay at INFO.
var forkQuietPollPaths = map[string]bool{
	"/api/v1/awake":                   true,
	"/api/v1/awake/observations":      true,
	"/api/v1/mobile/status":           true,
	"/api/v1/mobile/devices":          true,
	"/api/v1/side-chats/launch/state": true,
	"/api/v1/browser/chrome":          true,
}

// forkLevelTrace sits below slog.LevelDebug.
const forkLevelTrace = slog.LevelDebug - 4

// forkRequestLogLevel is the access-log level for one finished request. A slow
// poll is worth a line, as upstream's routineRequest has it (sync 2026-12-07
// pass 2), so the quiet list only covers polls under routineRequestMaxDuration.
func forkRequestLogLevel(r *http.Request, status int, took time.Duration) slog.Level {
	if r.Method == http.MethodGet && status < http.StatusBadRequest && took < routineRequestMaxDuration && forkQuietPollPaths[r.URL.Path] {
		return forkLevelTrace
	}
	return slog.LevelInfo
}
