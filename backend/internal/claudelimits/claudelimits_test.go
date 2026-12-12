package claudelimits

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The payload a setup token's reply carried.
const tokenEvent = `{"_claude/rateLimit":{"status":"allowed","resetsAt":1797386400,"rateLimitType":"seven_day","overageStatus":"rejected","unifiedWindows":{"seven_day":{"utilization":0.58,"resetsAt":1797386400,"status":"allowed"}}}}`

var (
	reset = time.Unix(1797386400, 0).UTC()
	now   = reset.Add(-48 * time.Hour)
)

func meta(t *testing.T, raw string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// tokenHost makes this process a daemon signed in by token, in an empty
// Claude config folder it returns.
func tokenHost(t *testing.T) string {
	t.Helper()
	for _, name := range otherLoginEnv {
		t.Setenv(name, "")
	}
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv(tokenEnv, "host-token")
	return dir
}

func TestTokenLoginShowsItsSessionsReading(t *testing.T) {
	tokenHost(t)
	s := &Store{}
	s.Launched("s", nil, t.TempDir())
	s.Observe("s", meta(t, tokenEvent), now)
	limits, ok := s.Limits(nil, now.Add(time.Hour))
	if !ok || len(limits.Windows) != 1 || !limits.FetchedAt.Equal(now) {
		t.Fatalf("limits = %+v, %v", limits, ok)
	}
	if w := limits.Windows[0]; w.ID != "seven_day" || w.Label != "Weekly" || w.UsedPercent < 57.9 || w.UsedPercent > 58.1 || !w.ResetsAt.Equal(reset) || !w.ReadAt.Equal(now) {
		t.Fatalf("window = %+v", w)
	}
	if _, ok := s.Limits(nil, reset); ok {
		t.Fatal("a window that has reset is still shown")
	}
}

func TestWindowsKeepTheirKind(t *testing.T) {
	tokenHost(t)
	s := &Store{}
	s.Launched("s", nil, "")
	s.Observe("s", meta(t, tokenEvent), now)
	// A full model window must never read as the overall weekly one.
	s.Observe("s", meta(t, `{"_claude/rateLimit":{"unifiedWindows":{
		"five_hour":{"utilization":0.1,"resetsAt":1797386400},
		"seven_day_overage_included":{"utilization":1,"resetsAt":1797386400},
		"seven_day_opus":{"utilization":0.99,"resetsAt":1797386400},
		"overage":{"utilization":1,"resetsAt":1797386400},
		"seven_day_nan":{"resetsAt":1797386400}}}}`), now.Add(time.Minute))
	limits, _ := s.Limits(nil, now)
	got := map[string]string{}
	for _, w := range limits.Windows {
		got[w.ID] = w.Label
		if w.ID == "seven_day" && (w.UsedPercent > 59 || !w.ReadAt.Equal(now)) {
			t.Fatalf("weekly = %+v", w)
		}
	}
	want := map[string]string{"five_hour": "Session (5h)", "seven_day": "Weekly", "seven_day_opus": "Weekly · Opus", "seven_day_overage_included": "Weekly · Overage included"}
	if len(got) != len(want) {
		t.Fatalf("windows = %v", got)
	}
	for id, label := range want {
		if got[id] != label {
			t.Fatalf("%s = %q, want %q", id, got[id], label)
		}
	}
	// A new window whose level is unknown drops the old window's level.
	s.Observe("s", meta(t, `{"_claude/rateLimit":{"rateLimitType":"seven_day_opus","resetsAt":1797986400}}`), now)
	limits, _ = s.Limits(nil, now)
	for _, w := range limits.Windows {
		if w.ID == "seven_day_opus" {
			t.Fatalf("old level survived: %+v", w)
		}
	}
}

func TestOnlySessionsOnTheHostTokenCount(t *testing.T) {
	workspace := func(t *testing.T, name, body string) string {
		dir := t.TempDir()
		if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".claude", name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	for name, env := range map[string]map[string]string{
		"saved account":    {"CLAUDE_CONFIG_DIR": "/accounts/a", tokenEnv: ""},
		"another token":    {tokenEnv: "other-token"},
		"custom endpoint":  {"ANTHROPIC_BASE_URL": "https://gateway.example", tokenEnv: ""},
		"base url only":    {"ANTHROPIC_BASE_URL": "https://gateway.example"},
		"api key":          {"ANTHROPIC_API_KEY": "key"},
		"bedrock":          {"CLAUDE_CODE_USE_BEDROCK": "1"},
		"token turned off": {tokenEnv: ""},
	} {
		t.Run(name, func(t *testing.T) {
			tokenHost(t)
			s := &Store{}
			s.Launched("s", nil, "")
			s.Launched("s", env, "") // the same session, moved
			s.Observe("s", meta(t, tokenEvent), now)
			if limits, ok := s.Limits(nil, now); ok {
				t.Fatalf("limits = %+v", limits)
			}
		})
	}
	for name, dir := range map[string]string{
		"project token":    workspace(t, "settings.local.json", `{"env":{"CLAUDE_CODE_OAUTH_TOKEN":"x"}}`),
		"project endpoint": workspace(t, "settings.json", `{"env":{"ANTHROPIC_BASE_URL":"https://x"}}`),
		"key helper":       workspace(t, "settings.json", `{"apiKeyHelper":"x"}`),
		"unreadable":       workspace(t, "settings.json", `{`),
	} {
		t.Run(name, func(t *testing.T) {
			tokenHost(t)
			s := &Store{}
			s.Launched("s", nil, dir)
			s.Observe("s", meta(t, tokenEvent), now)
			if limits, ok := s.Limits(nil, now); ok {
				t.Fatalf("limits = %+v", limits)
			}
		})
	}
	t.Run("held-back key and plain project settings", func(t *testing.T) {
		tokenHost(t)
		t.Setenv("ANTHROPIC_API_KEY", "exported by AO")
		s := &Store{}
		held := map[string]string{"ANTHROPIC_API_KEY": ""}
		s.Launched("s", held, workspace(t, "settings.json", `{"env":{"FOO":"1"},"model":"opus"}`))
		s.Observe("s", meta(t, tokenEvent), now)
		if _, ok := s.Limits(held, now); !ok {
			t.Fatal("no limits")
		}
	})
	t.Run("not launched here", func(t *testing.T) {
		tokenHost(t)
		s := &Store{}
		s.Observe("s", meta(t, tokenEvent), now)
		if _, ok := s.Limits(nil, now); ok {
			t.Fatal("a session this daemon did not launch counted")
		}
	})
}

func TestReadingsHideOnceTheHostLoginChanges(t *testing.T) {
	dir := tokenHost(t)
	s := &Store{}
	s.Launched("s", nil, "")
	s.Observe("s", meta(t, tokenEvent), now)
	if _, ok := s.Limits(map[string]string{tokenEnv: "a token saved in AO"}, now); ok {
		t.Fatal("shown under another token")
	}
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"env":{"CLAUDE_CODE_OAUTH_TOKEN":"x"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Limits(nil, now); ok {
		t.Fatal("shown under the settings file's token")
	}
}
