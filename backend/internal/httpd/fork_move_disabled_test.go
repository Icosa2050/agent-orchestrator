package httpd

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/aoagents/agent-orchestrator/backend/internal/config"
	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/forkmove"
	"github.com/aoagents/agent-orchestrator/backend/internal/httpd/controllers"
	sessionsvc "github.com/aoagents/agent-orchestrator/backend/internal/service/session"
)

// Fork: move disabled (FORK.md, "Move disabled"). forkMoveSessions counts
// every call into the move, transfer and move-request services, so a refused
// route provably reaches no transfer row, archive or worktree.
type forkMoveSessions struct {
	controllers.SessionService
	calls *[]string
}

func (s forkMoveSessions) hit(name string) { *s.calls = append(*s.calls, name) }

func (s forkMoveSessions) PrepareTransfer(context.Context, domain.SessionID, string, string, domain.SessionTransferDestination, bool) (domain.SessionTransfer, error) {
	s.hit("PrepareTransfer")
	return domain.SessionTransfer{}, nil
}
func (s forkMoveSessions) CancelReceive(context.Context, string) error {
	s.hit("CancelReceive")
	return nil
}
func (s forkMoveSessions) CancelTransfer(context.Context, domain.SessionID, string) error {
	s.hit("CancelTransfer")
	return nil
}
func (s forkMoveSessions) TransferArchivePath(domain.SessionID, string) (string, error) {
	s.hit("TransferArchivePath")
	return os.DevNull, nil
}
func (s forkMoveSessions) StoreTransferArchive(string, io.Reader) error {
	s.hit("StoreTransferArchive")
	return nil
}
func (s forkMoveSessions) ReceiveTransfer(context.Context, domain.ProjectID, domain.SessionTransfer) (domain.Session, bool, []string, error) {
	s.hit("ReceiveTransfer")
	return domain.Session{}, false, nil, nil
}
func (s forkMoveSessions) CommitTransfer(context.Context, domain.SessionID, string, domain.SessionTransferDestination) (domain.SessionMovedTo, error) {
	s.hit("CommitTransfer")
	return domain.SessionMovedTo{}, nil
}
func (s forkMoveSessions) SessionMovedTo(context.Context, domain.SessionID) (domain.SessionMovedTo, bool, error) {
	s.hit("SessionMovedTo")
	return domain.SessionMovedTo{}, false, nil
}
func (s forkMoveSessions) StartHostMove(context.Context, domain.SessionID, sessionsvc.HostMoveRequest) (sessionsvc.HostMoveStatus, error) {
	s.hit("StartHostMove")
	return sessionsvc.HostMoveStatus{}, nil
}
func (s forkMoveSessions) HostMove(domain.SessionID) (sessionsvc.HostMoveStatus, bool) {
	s.hit("HostMove")
	return sessionsvc.HostMoveStatus{}, false
}
func (s forkMoveSessions) CancelHostMove(context.Context, domain.SessionID, string) error {
	s.hit("CancelHostMove")
	return nil
}
func (s forkMoveSessions) StartProjectMove(context.Context, domain.ProjectID, sessionsvc.ProjectMoveRequest) (sessionsvc.ProjectMoveStatus, error) {
	s.hit("StartProjectMove")
	return sessionsvc.ProjectMoveStatus{}, nil
}
func (s forkMoveSessions) ProjectMove(domain.ProjectID) (sessionsvc.ProjectMoveStatus, bool) {
	s.hit("ProjectMove")
	return sessionsvc.ProjectMoveStatus{}, false
}
func (s forkMoveSessions) RequestMove(context.Context, domain.SessionID, sessionsvc.MoveRequest) (sessionsvc.MoveRequest, error) {
	s.hit("RequestMove")
	return sessionsvc.MoveRequest{}, nil
}
func (s forkMoveSessions) PendingMoveRequest(domain.SessionID) (sessionsvc.MoveRequest, bool) {
	s.hit("PendingMoveRequest")
	return sessionsvc.MoveRequest{}, false
}
func (s forkMoveSessions) ClearMoveRequest(domain.SessionID) { s.hit("ClearMoveRequest") }

func forkMoveRouterChains(calls *[]string) map[string]http.Handler {
	router := NewRouterWithControl(config.Config{}, discardLogger(), nil, APIDeps{Sessions: forkMoveSessions{calls: calls}}, ControlDeps{})
	return map[string]http.Handler{
		"loopback": router,
		"lan":      lanControlBlock(remoteJSONCompression(router)),
	}
}

// Every route that prepares, sends, receives, commits, starts or cancels a
// session or project move refuses with MOVE_DISABLED_IN_FORK before any move service runs,
// on loopback and through the LAN listener chain, including an id with an
// encoded slash and a trailing slash.
func TestForkMoveDisabledRefusesEveryMoveEntryRoute(t *testing.T) {
	if forkmove.Enabled {
		t.Fatal("forkmove.Enabled is true: moving was turned back on; update FORK.md (Move disabled) and these guard tests")
	}
	gated := []struct{ method, path string }{
		{http.MethodPost, "/api/v1/sessions/s-1/transfer/prepare"},
		{http.MethodGet, "/api/v1/sessions/s-1/transfer/t-1/archive"},
		{http.MethodPut, "/api/v1/sessions/transfer/t-1/archive"},
		{http.MethodPost, "/api/v1/sessions/transfer/receive"},
		{http.MethodPost, "/api/v1/sessions/s-1/transfer/commit"},
		{http.MethodPost, "/api/v1/sessions/s-1/move"},
		{http.MethodPost, "/api/v1/sessions/s-1/move/"},
		{http.MethodPost, "/api/v1/sessions/a%2Fb/move"},
		{http.MethodPost, "/api/v1/sessions/s-1/move-request"},
		{http.MethodPost, "/api/v1/projects/p-1/move"},
		{http.MethodPost, "/api/v1/sessions/s-1/transfer/cancel"},
		{http.MethodPost, "/api/v1/sessions/transfer/t-1/cancel"},
		{http.MethodDelete, "/api/v1/sessions/s-1/move"},
	}
	var calls []string
	for name, handler := range forkMoveRouterChains(&calls) {
		for _, route := range gated {
			req := httptest.NewRequest(route.method, route.path, strings.NewReader(`{"projectId":"p-1","destination":{"address":"http://192.0.2.1:3011","token":"x"}}`))
			req.Header.Set("Content-Type", "application/json")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			var body map[string]any
			_ = json.Unmarshal(rec.Body.Bytes(), &body)
			// The fork's LAN control block already hides the start-move routes
			// (404 ROUTE_NOT_FOUND) before this gate; either refusal is fine
			// there, and no move service may run either way.
			if name == "lan" && rec.Code == http.StatusNotFound && body["code"] == "ROUTE_NOT_FOUND" {
				continue
			}
			if rec.Code != http.StatusForbidden || body["code"] != forkmove.Code || body["message"] != forkmove.Message {
				t.Errorf("%s %s %s: %d %v, want 403 %s", name, route.method, route.path, rec.Code, body, forkmove.Code)
			}
		}
	}
	if len(calls) != 0 {
		t.Fatalf("refused move routes reached the move services: %v", calls)
	}
}

// Reads of move state and clearing an agent's move request stay open; this
// also proves the fake above is wired, so the zero-call check in the refusal
// test is meaningful.
func TestForkMoveDisabledKeepsStateReadsOpen(t *testing.T) {
	open := []struct{ method, path, call string }{
		{http.MethodGet, "/api/v1/sessions/s-1/move", "HostMove"},
		{http.MethodGet, "/api/v1/projects/p-1/move", "ProjectMove"},
		{http.MethodGet, "/api/v1/sessions/s-1/move-request", "PendingMoveRequest"},
		{http.MethodDelete, "/api/v1/sessions/s-1/move-request", "ClearMoveRequest"},
	}
	for _, route := range open {
		var calls []string
		handler := forkMoveRouterChains(&calls)["loopback"]
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest(route.method, route.path, nil))
		if strings.Contains(rec.Body.String(), forkmove.Code) {
			t.Errorf("%s %s was refused as a move: %d %s", route.method, route.path, rec.Code, rec.Body.String())
		}
		if len(calls) != 1 || calls[0] != route.call {
			t.Errorf("%s %s reached %v, want [%s]", route.method, route.path, calls, route.call)
		}
	}
}

// The gate is mounted on the API router itself, so every listener that serves
// it (loopback and LAN) refuses moves.
func TestForkMoveDisabledIsMountedOnTheRouter(t *testing.T) {
	src, err := os.ReadFile("router.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(src), "r.Use(forkMoveDisabled) // Fork: move disabled") {
		t.Fatal("router.go no longer mounts forkMoveDisabled (Fork: move disabled seam)")
	}
}
