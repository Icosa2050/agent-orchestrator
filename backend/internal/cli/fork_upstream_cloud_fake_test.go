package cli

// Fork: upstream keeps these Cloud fakes in cloud_host_test.go, whose tests the
// fork drops (no account commands); artifact_share_test.go still uses them.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type cloudFakeEvent struct {
	Sequence  int64          `json:"sequence"`
	Type      string         `json:"type"`
	Payload   map[string]any `json:"payload"`
	CreatedAt string         `json:"createdAt"`
}

type cloudFakeRequest struct {
	method, path, key string
	body              map[string]any
}

type cloudFake struct {
	mu        sync.Mutex
	url       string
	me        string
	sessions  map[string]map[string]any
	events    map[string][]cloudFakeEvent
	projects  []map[string]any
	providers string
	files     map[string]string
	keys      []map[string]any
	refresh   string
	access    string
	refreshes int
	reject401 int
	forward   bool
	requests  []cloudFakeRequest
	extra     func(w http.ResponseWriter, r *http.Request, path string, body map[string]any) bool
}

func newCloudFake(t *testing.T) *cloudFake {
	t.Helper()
	setConfigEnv(t)
	for _, name := range []string{cloudKeyEnv, "AO_CLOUD_CONTROL_PLANE_URL"} {
		t.Setenv(name, "")
		_ = os.Unsetenv(name)
	}
	f := &cloudFake{
		me:        `{"organizations":[{"id":"org_personal","offering":{"kind":"b2c"}},{"id":"org_team","offering":{"kind":"b2b"}}]}`,
		sessions:  map[string]map[string]any{},
		events:    map[string][]cloudFakeEvent{},
		providers: `{"providerConnections":[{"provider":"codex","label":"default","validationState":"invalid"},{"provider":"claude-code","label":"default","validationState":"valid"}]}`,
		files:     map[string]string{},
		refresh:   "refresh-1",
		projects: []map[string]any{{
			"id": "p1", "displayName": "Web app", "repositoryUrl": "https://github.com/acme/web", "defaultBranch": "main",
			"config": map[string]any{"sessionPrefix": "web", "worker": map[string]any{"agent": "claude-code", "agentConfig": map[string]any{"model": "opus", "effort": "high"}}, "agentRules": map[string]any{"text": "x"}},
		}},
	}
	cloud := httptest.NewServer(http.HandlerFunc(f.cloud))
	t.Cleanup(cloud.Close)
	f.url = cloud.URL
	workos := httptest.NewServer(http.HandlerFunc(f.workos))
	t.Cleanup(workos.Close)
	previous := workOSAPIBase
	workOSAPIBase = workos.URL
	t.Cleanup(func() { workOSAPIBase = previous })
	if err := writeCLILogin(&cliLogin{CloudURL: cloud.URL + "/", ClientID: defaultWorkOSClientID, RefreshToken: "refresh-1", UserID: "user_1", Email: "me@example.com"}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *cloudFake) workos(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_ = r.ParseForm()
	if r.Form.Get("grant_type") != "refresh_token" || r.Form.Get("refresh_token") != f.refresh {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error":"invalid_grant"}`)
		return
	}
	f.refreshes++
	f.refresh = "refresh-" + strconv.Itoa(f.refreshes+1)
	f.access = "access-" + strconv.Itoa(f.refreshes)
	_, _ = io.WriteString(w, `{"access_token":"`+f.access+`","refresh_token":"`+f.refresh+`","user":{"id":"user_1","email":"me@example.com"}}`)
}

func (f *cloudFake) cloud(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if rest, ok := strings.CutPrefix(r.URL.EscapedPath(), "/files/tok-secret/"); ok {
		name, _ := url.PathUnescape(rest)
		content, found := f.files[name]
		if !found || rest != (&url.URL{Path: name}).EscapedPath() {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"code":"not_found","message":"no such artifact file"}`)
			return
		}
		_, _ = io.WriteString(w, content)
		return
	}
	byKey := r.Header.Get("Authorization") == "Bearer aok_test"
	if !byKey && r.Header.Get("Authorization") != "Bearer "+f.access {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/cloud/v1")
	if path != "/me" && f.reject401 > 0 {
		f.reject401--
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = io.WriteString(w, `{"code":"unauthorized","message":"token expired"}`)
		return
	}
	req := cloudFakeRequest{method: r.Method, path: path, key: r.Header.Get("Idempotency-Key")}
	_ = json.NewDecoder(r.Body).Decode(&req.body)
	f.requests = append(f.requests, req)
	if f.extra != nil && f.extra(w, r, path, req.body) {
		return
	}
	write := func(v any) { _ = json.NewEncoder(w).Encode(v) }
	orgPath, inOrg := strings.CutPrefix(path, "/orgs/org_team")
	parts := strings.Split(strings.Trim(orgPath, "/"), "/")
	switch {
	case path == "/me":
		_, _ = io.WriteString(w, f.me)
	case path == "/me/providers":
		_, _ = io.WriteString(w, f.providers)
	case !inOrg:
		w.WriteHeader(http.StatusForbidden)
	case byKey && (parts[0] == "service-keys" || r.Method != http.MethodGet):
		w.WriteHeader(http.StatusForbidden)
		_, _ = io.WriteString(w, `{"code":"SERVICE_KEY_FORBIDDEN","message":"This key cannot do that."}`)
	case r.Method == http.MethodGet && orgPath == "/service-keys":
		write(map[string]any{"keys": f.keys})
	case r.Method == http.MethodPost && orgPath == "/service-keys":
		write(map[string]any{"key": map[string]any{"id": "k2", "name": req.body["name"], "level": req.body["level"], "last4": "new1", "createdAt": "2026-12-05T10:00:00Z", "expiresAt": nil}, "secret": "aok_new"})
	case r.Method == http.MethodDelete && len(parts) == 2 && parts[0] == "service-keys":
		for _, key := range f.keys {
			if key["id"] == parts[1] && key["revokedAt"] == nil {
				key["revokedAt"] = "2026-12-05T11:00:00Z"
			}
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodGet && orgPath == "/projects":
		write(map[string]any{"items": f.projects, "page": map[string]any{"hasMore": false}})
	case r.Method == http.MethodGet && len(parts) == 2 && parts[0] == "projects":
		for _, p := range f.projects {
			if p["id"] == parts[1] {
				write(map[string]any{"project": p})
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
	case r.Method == http.MethodGet && orgPath == "/sessions":
		cursor, _ := strconv.Atoi(r.URL.Query().Get("cursor"))
		var ids []string
		for id, s := range f.sessions {
			if project := r.URL.Query().Get("projectId"); project == "" || s["projectId"] == project {
				ids = append(ids, id)
			}
		}
		slices.Sort(ids)
		page := map[string]any{"hasMore": false}
		if cursor == 0 && len(ids) > 1 {
			ids, page = ids[:1], map[string]any{"hasMore": true, "nextCursor": "1"}
		} else if cursor == 1 {
			ids = ids[1:]
		}
		items := []map[string]any{}
		for _, id := range ids {
			items = append(items, f.sessions[id])
		}
		write(map[string]any{"items": items, "page": page})
	case r.Method == http.MethodPost && orgPath == "/sessions":
		id := "new-" + strconv.Itoa(len(f.sessions)+1)
		session := map[string]any{"id": id, "projectId": req.body["projectId"], "kind": req.body["kind"], "harness": req.body["harness"],
			"displayName": req.body["displayName"], "interfaceMode": "chat", "activityState": "idle", "status": "working", "isTerminated": false,
			"createdAt": "2026-12-05T10:00:00Z", "updatedAt": "2026-12-05T10:00:00Z"}
		f.sessions[id] = session
		if req.body["prompt"] != "" {
			f.events[id] = []cloudFakeEvent{
				{1, "chat.user_message", map[string]any{"turnId": "t1", "text": req.body["prompt"]}, "2026-12-05T10:00:01Z"},
				{2, "chat.turn_started", map[string]any{"turnId": "t1"}, "2026-12-05T10:00:02Z"},
			}
		}
		write(map[string]any{"session": session})
	case len(parts) == 2 && parts[0] == "sessions" && r.Method == http.MethodGet:
		if s, ok := f.sessions[parts[1]]; ok {
			write(map[string]any{"session": s})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"code":"not_found","message":"session not found"}`)
	case len(parts) == 3 && parts[2] == "messages" && r.Method == http.MethodPost:
		events := f.events[parts[1]]
		turn := "t" + strconv.Itoa(len(events)+9)
		events = append(events, cloudFakeEvent{int64(len(events) + 1), "chat.user_message", map[string]any{"turnId": turn, "text": req.body["text"]}, "2026-12-05T11:00:00Z"})
		f.events[parts[1]] = events
		write(map[string]any{"event": events[len(events)-1]})
	case len(parts) == 3 && parts[2] == "chat-events":
		write(f.chatEvents(parts[1], r.URL.Query()))
	case len(parts) == 4 && parts[2] == "artifacts" && parts[3] == "access":
		write(map[string]any{"filesPrefix": "/files/tok-secret/", "expiresAt": "2026-12-05T11:10:00Z"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func (f *cloudFake) chatEvents(session string, q url.Values) map[string]any {
	types := strings.Split(q.Get("types"), ",")
	limit, _ := strconv.Atoi(q.Get("limit"))
	var matched []cloudFakeEvent
	for _, e := range f.events[session] {
		if q.Get("types") == "" || slices.Contains(types, e.Type) {
			matched = append(matched, e)
		}
	}
	if before := q.Get("before"); before != "" && !f.forward {
		limitSeq, _ := strconv.ParseInt(before, 10, 64)
		var below []cloudFakeEvent
		for _, e := range matched {
			if e.Sequence < limitSeq {
				below = append(below, e)
			}
		}
		start := max(len(below)-limit, 0)
		page := below[start:]
		out := map[string]any{"events": page, "hasMore": false, "nextAfter": 0, "hasOlder": start > 0}
		if len(page) > 0 {
			out["nextBefore"] = page[0].Sequence
		}
		return out
	}
	after, _ := strconv.ParseInt(q.Get("after"), 10, 64)
	var page []cloudFakeEvent
	for _, e := range matched {
		if e.Sequence > after && len(page) < limit {
			page = append(page, e)
		}
	}
	next := after
	if len(page) > 0 {
		next = page[len(page)-1].Sequence
	}
	return map[string]any{"events": page, "hasMore": len(page) == limit, "nextAfter": next}
}

func (f *cloudFake) run(t *testing.T, args ...string) (string, error) {
	t.Helper()
	out, _, err := executeCLI(t, (&fakeClock{}).deps(), append(args, "--host", "cloud")...)
	if strings.Contains(out, "access-") || strings.Contains(out, "tok-secret") {
		t.Fatalf("output leaks a credential: %q", out)
	}
	return out, err
}

func (f *cloudFake) find(method, path string) []cloudFakeRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []cloudFakeRequest
	for _, req := range f.requests {
		if req.method == method && req.path == path {
			out = append(out, req)
		}
	}
	return out
}

func cloudSessionJSON(id, project, kind string, extra map[string]any) map[string]any {
	s := map[string]any{"id": id, "projectId": project, "kind": kind, "harness": "codex", "displayName": id, "branch": "ao/" + id,
		"model": "gpt-5", "interfaceMode": "chat", "activityState": "idle", "status": "working", "runtimeConnected": true,
		"isTerminated": false, "createdAt": "2026-12-05T09:00:00Z", "updatedAt": "2026-12-05T09:30:00Z"}
	for k, v := range extra {
		s[k] = v
	}
	return s
}
