package httpd

import (
	"net/http"
	"strings"

	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/envelope"
)

// Fork: move disabled (FORK.md, "Move disabled"). These routes prepare, send,
// receive, commit or start a session or project move between computers
// (upstream #11233). While forkmove.Enabled is false they refuse before
// routing, so no transfer row, archive or worktree change happens, on loopback
// and on the LAN listener alike. The cancel routes are gated as well, since
// they can delete transfer files; reads of move state and clearing an agent's
// move request stay open.
// "*" matches one path segment (a session, project or transfer id).
var forkMoveGatedRoutes = []struct{ method, pattern string }{
	{http.MethodPost, "/api/v1/sessions/*/transfer/prepare"},
	{http.MethodGet, "/api/v1/sessions/*/transfer/*/archive"},
	{http.MethodPut, "/api/v1/sessions/transfer/*/archive"},
	{http.MethodPost, "/api/v1/sessions/transfer/receive"},
	{http.MethodPost, "/api/v1/sessions/*/transfer/commit"},
	{http.MethodPost, "/api/v1/sessions/*/move"},
	{http.MethodPost, "/api/v1/sessions/*/move-request"},
	{http.MethodPost, "/api/v1/projects/*/move"},
	// The cancels can delete transfer files (CancelTransfer, CancelReceive)
	// or reach them (CancelHostMove), so they are off too.
	{http.MethodPost, "/api/v1/sessions/*/transfer/cancel"},
	{http.MethodPost, "/api/v1/sessions/transfer/*/cancel"},
	{http.MethodDelete, "/api/v1/sessions/*/move"},
}

func forkMoveDisabled(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Match the path chi routes on: the escaped form when there is one, so
		// an id with an encoded slash cannot reach a move handler unmatched.
		path := r.URL.RawPath
		if path == "" {
			path = r.URL.Path
		}
		if !forkmove.Allowed() && forkIsGatedMoveRoute(r.Method, path) {
			envelope.WriteAPIError(w, r, http.StatusForbidden, "forbidden", forkmove.Code, forkmove.Message, nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func forkIsGatedMoveRoute(method, path string) bool {
	got := strings.Split(strings.TrimSuffix(path, "/"), "/")
	for _, route := range forkMoveGatedRoutes {
		if method != route.method {
			continue
		}
		want := strings.Split(route.pattern, "/")
		if len(got) != len(want) {
			continue
		}
		match := true
		for i := range want {
			if want[i] == "*" {
				if got[i] == "" {
					match = false
					break
				}
				continue
			}
			if got[i] != want[i] {
				match = false
				break
			}
		}
		if match {
			return true
		}
	}
	return false
}
