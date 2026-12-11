// Package claudelimits (Icosa fork) keeps the newest usage-limit readings that
// Claude Code sessions reported while running on the host's own
// CLAUDE_CODE_OAUTH_TOKEN login. Such a login cannot read its limits itself,
// but every normal reply carries them.
//
// Readings live in memory only. The daemon's environment token cannot change
// while it runs, so a reading taken by an agent this daemon started on that
// token belongs to the current login. After a restart the token may be another
// one, and telling would mean keeping the token or a hash of it, so the store
// starts empty and fills with the next reply.
package claudelimits

import (
	"encoding/json"
	"errors"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

const tokenEnv = "CLAUDE_CODE_OAUTH_TOKEN" //nolint:gosec // an environment variable name, not a credential

// otherLoginEnv are the variables that make Claude Code use something other
// than the token.
var otherLoginEnv = []string{
	"ANTHROPIC_API_KEY", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_BASE_URL",
	"CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_USE_FOUNDRY",
}

type reading struct {
	usedPercent float64
	resetsAt    time.Time
	readAt      time.Time
}

// Store holds one reading per limit window, and which sessions may add one.
type Store struct {
	mu       sync.Mutex
	sessions map[domain.SessionID]bool
	windows  map[string]reading
}

// Host is the store of this daemon's own login.
var Host = &Store{}

// Launched notes the login a session's agent process is about to start on. env
// is what the launch adds to the daemon's own environment. Only a session
// launched here can add readings: an agent that outlived an earlier daemon may
// still run on an older token.
func (s *Store) Launched(id domain.SessionID, env map[string]string, workspace string) {
	if id == "" {
		return
	}
	onHostLogin := usesHostToken(env, workspace)
	s.mu.Lock()
	defer s.mu.Unlock()
	if !onHostLogin {
		delete(s.sessions, id)
		return
	}
	if s.sessions == nil {
		s.sessions = map[domain.SessionID]bool{}
	}
	s.sessions[id] = true
}

// Observe records the limit windows in a session update's metadata.
func (s *Store) Observe(id domain.SessionID, meta map[string]any, now time.Time) {
	info, ok := meta["_claude/rateLimit"].(map[string]any)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.sessions[id] {
		return
	}
	unified, _ := info["unifiedWindows"].(map[string]any)
	seen := false
	kind, _ := info["rateLimitType"].(string)
	for name, raw := range unified {
		if window, ok := raw.(map[string]any); ok {
			s.foldLocked(name, window, now)
			seen = seen || name == kind
		}
	}
	// Older Claude Code versions name one window with top-level fields.
	if !seen {
		s.foldLocked(kind, info, now)
	}
}

func (s *Store) foldLocked(kind string, window map[string]any, now time.Time) {
	if kind != "five_hour" && kind != "seven_day" && !strings.HasPrefix(kind, "seven_day_") {
		return
	}
	seconds, ok := window["resetsAt"].(float64)
	if !ok || seconds <= 0 {
		return // without a reset nothing would ever age the reading out
	}
	resetsAt := time.Unix(int64(seconds), 0).UTC()
	utilization, ok := window["utilization"].(float64)
	if !ok || math.IsNaN(utilization) || math.IsInf(utilization, 0) {
		// A new window whose level is not known replaces the old one's level.
		if old, known := s.windows[kind]; known && !old.resetsAt.Equal(resetsAt) {
			delete(s.windows, kind)
		}
		return
	}
	if s.windows == nil {
		s.windows = map[string]reading{}
	}
	s.windows[kind] = reading{usedPercent: min(max(utilization*100, 0), 100), resetsAt: resetsAt, readAt: now.UTC()}
}

// Limits are the readings whose window has not reset yet, under the ids and
// labels Claude's own usage read gives them. ok is false without one, or when
// the daemon's login is not its environment token. env is what the host's own
// account check adds to the daemon's environment.
func (s *Store) Limits(env map[string]string, now time.Time) (limits domain.AgentAccountLimits, ok bool) {
	if !usesHostToken(env, "") {
		return limits, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	kinds := make([]string, 0, len(s.windows))
	for kind, r := range s.windows {
		if r.resetsAt.After(now) {
			kinds = append(kinds, kind)
		}
	}
	sort.Strings(kinds) // five_hour, seven_day, then the model windows
	for _, kind := range kinds {
		r := s.windows[kind]
		window := domain.AgentAccountLimitWindow{ID: kind, Label: "Weekly", UsedPercent: r.usedPercent, DurationMinutes: 7 * 24 * 60, ResetsAt: &r.resetsAt, ReadAt: &r.readAt}
		switch scope := strings.TrimPrefix(kind, "seven_day_"); {
		case kind == "five_hour":
			window.Label, window.DurationMinutes = "Session (5h)", 5*60
		case scope != kind:
			name := strings.ReplaceAll(scope, "_", " ")
			window.Label, window.Scope = "Weekly · "+strings.ToUpper(name[:1])+name[1:], scope
		}
		limits.Windows = append(limits.Windows, window)
		if r.readAt.After(limits.FetchedAt) {
			limits.FetchedAt = r.readAt
		}
	}
	return limits, len(limits.Windows) > 0
}

// usesHostToken reports whether Claude Code started with env on top of the
// daemon's environment signs in with the daemon's own token.
func usesHostToken(env map[string]string, workspace string) bool {
	value := func(name string) string {
		if v, ok := env[name]; ok {
			return strings.TrimSpace(v)
		}
		return strings.TrimSpace(os.Getenv(name))
	}
	token := strings.TrimSpace(os.Getenv(tokenEnv))
	if token == "" || value(tokenEnv) != token {
		return false
	}
	for _, name := range otherLoginEnv {
		if value(name) != "" {
			return false
		}
	}
	// A saved account launches from its own folder.
	configDir := value("CLAUDE_CONFIG_DIR")
	if configDir != strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")) {
		return false
	}
	if configDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return false
		}
		configDir = filepath.Join(home, ".claude")
	}
	files := []string{filepath.Join(configDir, "settings.json")}
	if workspace != "" {
		files = append(files, filepath.Join(workspace, ".claude", "settings.json"), filepath.Join(workspace, ".claude", "settings.local.json"))
	}
	for _, file := range files {
		if picksLogin(file) {
			return false
		}
	}
	return true
}

// picksLogin reports whether a Claude settings file chooses a login or a
// provider itself, or cannot be read to tell.
func picksLogin(file string) bool {
	data, err := os.ReadFile(file) //nolint:gosec // Claude's own settings files
	if err != nil {
		return !errors.Is(err, fs.ErrNotExist)
	}
	var settings struct {
		APIKeyHelper string         `json:"apiKeyHelper"`
		Env          map[string]any `json:"env"`
	}
	if json.Unmarshal(data, &settings) != nil {
		return true
	}
	for _, name := range append([]string{tokenEnv}, otherLoginEnv...) {
		if v, ok := settings.Env[name]; ok && v != "" {
			return true
		}
	}
	return strings.TrimSpace(settings.APIKeyHelper) != ""
}
