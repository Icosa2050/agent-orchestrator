package forkretention

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Fork (Icosa2050, FORK.md "Provider event retention").

var now = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

type fixture struct {
	t      *testing.T
	dir    string
	s      *sqlite.Store
	raw    *sql.DB
	n      int
	logs   *bytes.Buffer
	sleeps []time.Duration
	// onSleep runs on every sleep (tests flip activity there).
	onSleep func()
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	s := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(ON)")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	if err := s.UpsertProject(context.Background(), domain.ProjectRecord{ID: "p", Path: "/tmp/p", RegisteredAt: now}); err != nil {
		t.Fatal(err)
	}
	return &fixture{t: t, dir: dir, s: s, raw: raw, logs: &bytes.Buffer{}}
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.raw.Exec(q, args...); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.raw.QueryRow(q, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// session creates a session with a conversation holding the given number of
// streamed deltas, then two turn.completed rows. endedAgo < 0 keeps it live
// (idle); otherwise it is terminated that long before now.
func (f *fixture) session(deltas int, payload string, endedAgo time.Duration) domain.SessionID {
	f.t.Helper()
	ctx := context.Background()
	f.n++
	sess, err := f.s.CreateSession(ctx, domain.SessionRecord{
		ProjectID: "p", Kind: domain.KindWorker, Harness: domain.HarnessClaudeCode,
		Activity: domain.Activity{State: domain.ActivityIdle, LastActivityAt: now},
		Metadata: domain.SessionMetadata{ControllerGeneration: "gen"}, CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		f.t.Fatal(err)
	}
	conv, err := f.s.CreateConversation(ctx, "conv-"+string(sess.ID), domain.ConversationScopeSession, "p", sess.ID, now)
	if err != nil {
		f.t.Fatal(err)
	}
	methods := make([]string, 0, deltas+2)
	for range deltas {
		methods = append(methods, "message.delta")
	}
	methods = append(methods, "turn.completed", "turn.completed")
	for _, m := range methods {
		if _, err := f.s.ProjectProviderEvent(ctx, conv.ID, sess.ID, "gen", "", m, payload, now.Add(-time.Hour),
			func(context.Context) error { return nil }); err != nil {
			f.t.Fatal(err)
		}
	}
	if endedAgo >= 0 {
		f.exec(`UPDATE sessions SET is_terminated = 1, activity_state = 'exited' WHERE id = ?`, sess.ID)
		f.exec(`UPDATE sessions SET terminated_at = ? WHERE id = ?`, now.Add(-endedAgo), sess.ID)
	}
	return sess.ID
}

func (f *fixture) events(id domain.SessionID) int {
	return f.count(`SELECT COUNT(*) FROM conversation_provider_events WHERE session_id = ?`, id)
}

func (f *fixture) service(cfg Config) *Service {
	cfg.DataDir = f.dir
	cfg.Store = f.s
	cfg.Logger = slog.New(slog.NewTextHandler(f.logs, nil))
	cfg.Now = func() time.Time { return now }
	if cfg.FreeDisk == nil {
		cfg.FreeDisk = func(string) (uint64, error) { return 1 << 50, nil }
	}
	cfg.sleep = func(ctx context.Context, d time.Duration) error {
		f.sleeps = append(f.sleeps, d)
		if f.onSleep != nil {
			f.onSleep()
		}
		return ctx.Err()
	}
	return New(cfg)
}

func (f *fixture) setting(body string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, SettingsFile), []byte(body), 0o600); err != nil {
		f.t.Fatal(err)
	}
}

const day = 24 * time.Hour

func TestForkRetentionBoundariesDefaultSevenDays(t *testing.T) {
	f := newFixture(t)
	live := f.session(5, `{}`, -1)
	six := f.session(5, `{}`, 6*day)
	eight := f.session(5, `{}`, 8*day)
	exact := f.session(5, `{}`, 7*day) // ended exactly at the cutoff: expired

	res, err := f.service(Config{}).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Days != DefaultDays || res.Sessions != 2 || res.Rows != 10 {
		t.Fatalf("result = %+v, want 2 sessions and 10 rows at the default %d days", res, DefaultDays)
	}
	for id, want := range map[domain.SessionID]int{live: 7, six: 7, eight: 2, exact: 2} {
		if got := f.events(id); got != want {
			t.Fatalf("session %s keeps %d events, want %d", id, got, want)
		}
	}
	// The ones kept are the turn.completed rows.
	if n := f.count(`SELECT COUNT(*) FROM conversation_provider_events WHERE session_id = ? AND method = 'turn.completed'`, eight); n != 2 {
		t.Fatalf("kept %d turn.completed rows, want 2", n)
	}
	// Nothing outside the archive changes.
	if n := f.count(`SELECT COUNT(*) FROM sessions`); n != 4 {
		t.Fatalf("sessions = %d", n)
	}
	if n := f.count(`SELECT COUNT(*) FROM conversations`); n != 4 {
		t.Fatalf("conversations = %d", n)
	}
	if n := f.count(`SELECT session_retention_days FROM app_settings`); n != 0 {
		t.Fatalf("session_retention_days = %d, want untouched 0", n)
	}
	log := f.logs.String()
	if strings.Count(log, "level=INFO") != 1 || !strings.Contains(log, "rows_deleted=10") || !strings.Contains(log, "duration=") {
		t.Fatalf("want one INFO line with rows and duration, got:\n%s", log)
	}
}

func TestForkRetentionSettingZeroKeepsAll(t *testing.T) {
	f := newFixture(t)
	old := f.session(5, `{}`, 30*day)
	f.setting(`{"provider_event_retention_days": 0}`)
	res, err := f.service(Config{}).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 0 || f.events(old) != 7 {
		t.Fatalf("setting 0 deleted rows: %+v, kept %d", res, f.events(old))
	}
}

func TestForkRetentionSettingDays(t *testing.T) {
	f := newFixture(t)
	five := f.session(3, `{}`, 5*day)
	f.setting(`{"provider_event_retention_days": 3}`)
	if _, err := f.service(Config{}).RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.events(five); got != 2 {
		t.Fatalf("3-day setting kept %d events of a session ended 5 days ago", got)
	}
}

func TestForkRetentionBadSettingDeletesNothing(t *testing.T) {
	for _, body := range []string{`{`, `{"provider_event_retention_days": -1}`, `{"provider_event_retention_days": 99999}`, `{"provider_event_retention_days": "7"}`} {
		f := newFixture(t)
		old := f.session(2, `{}`, 30*day)
		f.setting(body)
		if _, err := f.service(Config{}).RunOnce(context.Background()); err == nil {
			t.Fatalf("setting %q: no error", body)
		}
		if f.events(old) != 4 {
			t.Fatalf("setting %q deleted rows", body)
		}
	}
	days, err := ReadDays(t.TempDir())
	if err != nil || days != DefaultDays {
		t.Fatalf("missing file = %d, %v", days, err)
	}
}

func TestForkRetentionBatchesAndWaitsForIdle(t *testing.T) {
	f := newFixture(t)
	old := f.session(9, `{}`, 8*day)  // 9 rows to delete
	old2 := f.session(1, `{}`, 8*day) // 1 row to delete
	busy := f.session(0, `{}`, -1)
	// A live session mid-turn a minute ago, then (after one idle wait) a
	// provider event 90 s ago, then quiet.
	f.exec(`UPDATE sessions SET activity_state = 'active', activity_last_at = ? WHERE id = ?`, now.Add(-time.Minute), busy)
	waits := 0
	f.onSleep = func() {
		waits++
		switch waits {
		case 1:
			f.exec(`UPDATE sessions SET activity_last_at = ? WHERE id = ?`, now.Add(-31*time.Minute), busy)
			f.exec(`UPDATE conversation_provider_events SET received_at = ? WHERE id = (SELECT MAX(id) FROM conversation_provider_events)`,
				now.Add(-90*time.Second))
		case 2:
			f.exec(`UPDATE conversation_provider_events SET received_at = ? WHERE id = (SELECT MAX(id) FROM conversation_provider_events)`,
				now.Add(-2*time.Minute))
		}
	}
	res, err := f.service(Config{Batch: 4, Pause: 7 * time.Millisecond, IdleRetry: time.Hour}).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 10 || res.Sessions != 2 || f.events(old) != 2 || f.events(old2) != 2 {
		t.Fatalf("result %+v, kept %d and %d", res, f.events(old), f.events(old2))
	}
	// Two idle waits (active session, then a recent event; a session stuck in
	// "active" for 31 minutes no longer counts), then batches of 4, 4 and 1
	// for the first session and 1 for the second, with a pause after every
	// batch that deleted rows, across sessions too.
	var idleWaits, pauses int
	for _, d := range f.sleeps {
		switch {
		case d == time.Hour:
			idleWaits++
		case d >= 7*time.Millisecond:
			pauses++
		}
	}
	if idleWaits != 2 || pauses != 4 || len(f.sleeps) != 6 {
		t.Fatalf("sleeps = %v, want 2 idle waits then 4 batch pauses", f.sleeps)
	}
}

func TestForkRetentionSparesSessionRestoredMidRun(t *testing.T) {
	f := newFixture(t)
	restored := f.session(6, `{}`, 8*day)
	busy := f.session(0, `{}`, -1)
	f.exec(`UPDATE sessions SET activity_state = 'active', activity_last_at = ? WHERE id = ?`, now.Add(-time.Minute), busy)
	// The session is restored while the job waits for idle.
	f.onSleep = func() {
		f.exec(`UPDATE sessions SET is_terminated = 0, activity_state = 'idle' WHERE id = ?`, restored)
		f.exec(`UPDATE sessions SET activity_state = 'idle' WHERE id = ?`, busy)
	}
	res, err := f.service(Config{IdleRetry: time.Hour}).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if res.Rows != 0 || f.events(restored) != 8 {
		t.Fatalf("result %+v, kept %d of 8", res, f.events(restored))
	}
}

func TestForkRetentionStopsWhenContextEnds(t *testing.T) {
	f := newFixture(t)
	old := f.session(9, `{}`, 8*day)
	ctx, cancel := context.WithCancel(context.Background())
	f.onSleep = cancel
	_, err := f.service(Config{Batch: 4}).RunOnce(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if got := f.events(old); got != 7 {
		t.Fatalf("kept %d events, want 7 (11 less one batch of 4)", got)
	}
	if strings.Contains(f.logs.String(), "level=INFO") {
		t.Fatal("a cancelled run logged its INFO line")
	}
}

func TestForkRetentionIncrementalVacuum(t *testing.T) {
	big := `{"text":"` + strings.Repeat("x", 6000) + `"}`
	run := func(free uint64) (*fixture, Result) {
		f := newFixture(t)
		f.session(300, big, 8*day)
		res, err := f.service(Config{VacuumPages: 64, FreeDisk: func(string) (uint64, error) { return free, nil }}).RunOnce(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		return f, res
	}

	_, res := run(1 << 50)
	if res.Vacuum != "incremental" || res.FreedBytes < 1<<20 || res.ReclaimedBytes < 1<<20 {
		t.Fatalf("result %+v, want over 1 MiB freed and reclaimed", res)
	}

	f, res := run(1024) // less free disk than the database
	if !strings.HasPrefix(res.Vacuum, "skipped: free disk") || res.ReclaimedBytes != 0 || res.FreedBytes < 1<<20 {
		t.Fatalf("result %+v, want the vacuum skipped", res)
	}
	if !strings.Contains(f.logs.String(), "skipped: free disk") {
		t.Fatalf("log does not say why: %s", f.logs.String())
	}

	// Free disk checked before every step: it drops after the first one.
	f = newFixture(t)
	f.session(300, big, 8*day)
	checks := 0
	res, err := f.service(Config{VacuumPages: 64, FreeDisk: func(string) (uint64, error) {
		checks++
		if checks <= 2 {
			return 1 << 50, nil
		}
		return 1024, nil
	}}).RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.Vacuum, "stopped: free disk") || res.ReclaimedBytes != 64*4096 {
		t.Fatalf("result %+v, want one 64-page step then a stop", res)
	}
}

func TestForkRetentionRunLoop(t *testing.T) {
	f := newFixture(t)
	old := f.session(2, `{}`, 8*day)
	ctx, cancel := context.WithCancel(context.Background())
	var mu sync.Mutex
	runs := 0
	svc := f.service(Config{FirstDelay: func() time.Duration { return 5 * time.Minute }, Tick: 3 * time.Hour})
	svc.cfg.sleep = func(ctx context.Context, d time.Duration) error {
		mu.Lock()
		defer mu.Unlock()
		f.sleeps = append(f.sleeps, d)
		if d == 3*time.Hour {
			runs++
			cancel()
		}
		return ctx.Err()
	}
	svc.Run(ctx)
	if runs != 1 || f.sleeps[0] != 5*time.Minute || f.events(old) != 2 {
		t.Fatalf("sleeps %v, runs %d, kept %d", f.sleeps, runs, f.events(old))
	}
}

func TestForkRetentionFreeDisk(t *testing.T) {
	n, err := freeDiskBytes(t.TempDir())
	if err != nil || n == 0 {
		t.Fatalf("free disk = %d, %v", n, err)
	}
}
