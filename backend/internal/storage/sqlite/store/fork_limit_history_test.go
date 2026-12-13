package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
)

// forkMainSchemaHead is the newest migration on fork main before the
// 2026-12-07 upstream sync (Icosa2050, FORK.md).
const forkMainSchemaHead = int64(20261128110000000)

// syncedUpstreamBelowForkHead are the upstream migrations the 2026-12-07 sync
// brings in with versions older than forkMainSchemaHead. A fork-main database
// never applied them; goose's allow-missing path applies them on upgrade.
var syncedUpstreamBelowForkHead = map[int64]bool{
	20261123085539604: true, // conversation_queue_hold
	20261123180000000: true, // browser_approval_notifications
	20261126224834572: true, // automation_call_trigger
}

// forkMainDataDir returns a data dir whose ao.db carries exactly the fork-main
// schema and ledger from before the sync: every migration file up to
// forkMainSchemaHead except the synced upstream ones.
func forkMainDataDir(t *testing.T) (string, *sql.DB) {
	t.Helper()
	entries, err := os.ReadDir("../migrations")
	if err != nil {
		t.Fatal(err)
	}
	fsys := fstest.MapFS{}
	for _, entry := range entries {
		name := entry.Name()
		version, err := strconv.ParseInt(strings.SplitN(name, "_", 2)[0], 10, 64)
		if err != nil || !strings.HasSuffix(name, ".sql") || version > forkMainSchemaHead || syncedUpstreamBelowForkHead[version] {
			continue
		}
		body, err := os.ReadFile(filepath.Join("../migrations", name))
		if err != nil {
			t.Fatal(err)
		}
		fsys[name] = &fstest.MapFile{Data: body}
	}
	dataDir := t.TempDir()
	db, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "ao.db")+"?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, fsys)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(context.Background(), forkMainSchemaHead); err != nil {
		t.Fatalf("migrate to fork main head: %v", err)
	}
	return dataDir, db
}

func limitReading(provider domain.AgentAccountProvider, account, window string, used float64, at, reset time.Time) domain.AgentLimitReading {
	return domain.AgentLimitReading{
		AccountID: account, Provider: provider, Email: account + "@example.com", Plan: "max",
		WindowID: window, Label: window, DurationMinutes: 300, UsedPercent: used, ResetsAt: &reset, ReadAt: at,
	}
}

func limitProviders(periods []domain.AgentLimitPeriod, days []domain.AgentLimitDay) (fromPeriods, fromDays []string) {
	for _, period := range periods {
		fromPeriods = append(fromPeriods, string(period.Provider))
	}
	for _, day := range days {
		fromDays = append(fromDays, string(day.Provider))
	}
	slices.Sort(fromPeriods)
	slices.Sort(fromDays)
	return slices.Compact(fromPeriods), slices.Compact(fromDays)
}

// Upstream #9394 records Agy limit readings, and RecordAgentLimitReadings folds
// each one into the fork's limit history in the same transaction. A
// claude/codex-only CHECK there rolled back the whole batch.
func TestForkLimitPeriodsAcceptAnyProvider(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	mustNoError(t, s.SetLimitHistory(ctx, true, at))
	reset := at.Add(3 * time.Hour)
	mustNoError(t, s.RecordAgentLimitReadings(ctx, []domain.AgentLimitReading{
		limitReading(domain.AgentAccountProviderClaude, "device-claude", "five_hour", 40, at, reset),
		limitReading(domain.AgentAccountProviderAgy, "device-agy", "gemini-5h", 15, at, reset),
	}))
	periods, err := s.ListAgentLimitPeriods(ctx, at.Add(-24*time.Hour))
	mustNoError(t, err)
	days, err := s.ListAgentLimitDays(ctx, at.Add(-24*time.Hour))
	mustNoError(t, err)
	fromPeriods, fromDays := limitProviders(periods, days)
	if want := []string{"agy", "claude"}; !slices.Equal(fromPeriods, want) || !slices.Equal(fromDays, want) {
		t.Fatalf("periods from %v, days from %v; want both from %v", fromPeriods, fromDays, want)
	}
}

// tableRows dumps every row of table, ordered, as text for comparison.
func tableRows(t *testing.T, db *sql.DB, table, orderBy string) []string {
	t.Helper()
	rows, err := db.Query(fmt.Sprintf("SELECT * FROM %s ORDER BY %s", table, orderBy))
	if err != nil {
		t.Fatalf("read %s: %v", table, err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		cells := make([]string, len(columns))
		for i, value := range values {
			cells[i] = fmt.Sprintf("%s=%v", columns[i], value)
		}
		out = append(out, strings.Join(cells, " "))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func tableCount(t *testing.T, db *sql.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT count(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

// A fleet host upgrades from fork main: its limit history, the fork's
// conversation reset columns and the rows that upstream migrations of the sync
// rebuild (agent_limit_readings, notifications) must come through intact, and
// the upgraded schema must take Agy readings.
func TestForkUpgradeKeepsLimitHistory(t *testing.T) {
	ctx := context.Background()
	dataDir, db := forkMainDataDir(t)
	for _, statement := range []string{
		`INSERT INTO projects (id, path, registered_at) VALUES ('p1', '/tmp/p1', '2026-11-20 10:00:00')`,
		`INSERT INTO sessions (id, project_id, num, activity_last_at, created_at, updated_at, is_terminated, terminated_at)
		 VALUES ('p1-1', 'p1', 1, '2026-11-20 10:00:00', '2026-11-20 10:00:00', '2026-11-21 10:00:00', 1, '2026-11-21 10:00:00')`,
		`INSERT INTO conversations (id, scope, project_id, session_id, created_at, updated_at, rate_limit_primary_resets_at, rate_limit_secondary_resets_at)
		 VALUES ('c1', 'session', 'p1', 'p1-1', '2026-11-20 10:00:00', '2026-11-20 10:00:00', '2026-11-20T15:00:00Z', '2026-11-27T10:00:00Z')`,
		`INSERT INTO notifications (id, session_id, project_id, type, title, created_at)
		 VALUES ('n1', 'p1-1', 'p1', 'needs_input', 'Needs input', '2026-11-20 10:00:00'),
		        ('n2', 'p1-1', 'p1', 'pr_merged', 'Merged', '2026-11-21 10:00:00')`,
		`INSERT INTO conversation_provider_events (conversation_id, session_id, method, payload_json, received_at)
		 VALUES ('c1', 'p1-1', 'turn.started', '{}', '2026-11-20 10:00:00'),
		        ('c1', 'p1-1', 'turn.completed', '{}', '2026-11-20 10:01:00')`,
		`INSERT INTO agent_limit_readings (account_id, provider, email, plan, window_id, label, duration_minutes, used_percent, resets_at_ms, read_at_ms, org_id)
		 VALUES ('device-claude', 'claude', 'a@example.com', 'max', 'five_hour', 'Session (5h)', 300, 42.5, 1795000000000, 1794990000000, 'org-1'),
		        ('device-codex', 'codex', 'b@example.com', 'pro', 'weekly', 'Weekly', 10080, 12, 1795500000000, 1794990000000, '')`,
		`INSERT INTO agent_limit_periods (provider, login, window_id, started_at_ms, email, account_id, plan, label, duration_minutes, resets_at_ms, peak_used_percent, last_used_percent, readings, last_read_at_ms)
		 VALUES ('claude', 'a@example.com', 'five_hour', 1794982000000, 'a@example.com', 'device-claude', 'max', 'Session (5h)', 300, 1795000000000, 61, 42.5, 7, 1794990000000),
		        ('codex', 'b@example.com', 'weekly', 1794895000000, 'b@example.com', 'device-codex', 'pro', 'Weekly', 10080, 1795500000000, 12, 12, 3, 1794990000000)`,
		`INSERT INTO agent_limit_days (provider, login, window_id, day, email, label, duration_minutes, max_used_percent, readings, last_read_at_ms)
		 VALUES ('claude', 'a@example.com', 'five_hour', '2026-11-20', 'a@example.com', 'Session (5h)', 300, 61, 7, 1794990000000),
		        ('codex', 'b@example.com', 'weekly', '2026-11-20', 'b@example.com', 'Weekly', 10080, 12, 3, 1794990000000)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			t.Fatalf("seed fork-main database: %v\n%s", err, statement)
		}
	}
	type table struct{ name, orderBy string }
	kept := []table{
		{"agent_limit_readings", "account_id, window_id, read_at_ms"},
		{"agent_limit_periods", "provider, login, window_id, started_at_ms"},
		{"agent_limit_days", "provider, login, window_id, day"},
	}
	counted := []string{"projects", "sessions", "conversations", "notifications", "conversation_provider_events"}
	before := map[string][]string{}
	for _, tbl := range kept {
		before[tbl.name] = tableRows(t, db, tbl.name, tbl.orderBy)
	}
	counts := map[string]int{}
	for _, name := range counted {
		counts[name] = tableCount(t, db, name)
	}
	resetsBefore := tableRows(t, db, "(SELECT id, rate_limit_primary_resets_at, rate_limit_secondary_resets_at FROM conversations)", "id")
	const limitIndexes = "(SELECT name, tbl_name FROM sqlite_master WHERE type = 'index' AND sql IS NOT NULL AND tbl_name IN ('agent_limit_readings', 'agent_limit_periods', 'agent_limit_days'))"
	indexesBefore := tableRows(t, db, limitIndexes, "name")
	if len(indexesBefore) == 0 {
		t.Fatal("the fork-main limit tables have no indexes to compare")
	}
	mustNoError(t, db.Close())

	// The synced build opens it: goose applies the missing upstream migrations
	// and every newer one, including the fork's any-provider rebuild.
	s, err := sqlite.Open(dataDir)
	if err != nil {
		t.Fatalf("open fork-main database with the synced build: %v", err)
	}
	t.Cleanup(func() { _ = s.Close() })

	after, err := sql.Open("sqlite", "file:"+filepath.Join(dataDir, "ao.db")+"?mode=ro")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = after.Close() })
	for _, tbl := range kept {
		if got := tableRows(t, after, tbl.name, tbl.orderBy); !slices.Equal(got, before[tbl.name]) {
			t.Fatalf("%s changed on upgrade:\nbefore %q\nafter  %q", tbl.name, before[tbl.name], got)
		}
	}
	for _, name := range counted {
		if got := tableCount(t, after, name); got != counts[name] {
			t.Fatalf("%s: %d rows after upgrade, want %d", name, got, counts[name])
		}
	}
	if got := tableRows(t, after, "(SELECT id, rate_limit_primary_resets_at, rate_limit_secondary_resets_at FROM conversations)", "id"); !slices.Equal(got, resetsBefore) {
		t.Fatalf("conversation reset columns changed: %q, want %q", got, resetsBefore)
	}
	// Every index the rebuilt tables had on fork main comes back by name.
	if got := tableRows(t, after, limitIndexes, "name"); !slices.Equal(got, indexesBefore) {
		t.Fatalf("limit table indexes changed on upgrade:\nbefore %q\nafter  %q", indexesBefore, got)
	}
	// The fork any-provider migration is applied; upstream migrations newer
	// than it (sync 2026-12-13 onwards) may sit above it as the schema head.
	var forkApplied int
	if err := after.QueryRow(`SELECT count(*) FROM goose_db_version WHERE version_id = 20261207095025799 AND is_applied = 1`).Scan(&forkApplied); err != nil || forkApplied != 1 {
		t.Fatalf("fork any-provider migration applied %d times (err %v), want once", forkApplied, err)
	}
	var version int64
	if err := after.QueryRow(`SELECT max(version_id) FROM goose_db_version WHERE is_applied = 1`).Scan(&version); err != nil || version < 20261207095025799 {
		t.Fatalf("schema head %d (err %v), want at or above the fork any-provider migration", version, err)
	}

	// The upgraded schema takes Agy readings next to Claude ones, and folds both.
	at := time.Date(2026, 12, 7, 8, 0, 0, 0, time.UTC)
	mustNoError(t, s.SetLimitHistory(ctx, true, at))
	reset := at.Add(3 * time.Hour)
	mustNoError(t, s.RecordAgentLimitReadings(ctx, []domain.AgentLimitReading{
		limitReading(domain.AgentAccountProviderClaude, "device-claude", "five_hour", 40, at, reset),
		limitReading(domain.AgentAccountProviderAgy, "device-agy", "gemini-5h", 15, at, reset),
	}))
	periods, err := s.ListAgentLimitPeriods(ctx, at.Add(-time.Hour))
	mustNoError(t, err)
	days, err := s.ListAgentLimitDays(ctx, at.Add(-time.Hour))
	mustNoError(t, err)
	fromPeriods, fromDays := limitProviders(periods, days)
	if want := []string{"agy", "claude"}; !slices.Equal(fromPeriods, want) || !slices.Equal(fromDays, want) {
		t.Fatalf("after upgrade periods from %v, days from %v; want both from %v", fromPeriods, fromDays, want)
	}

	// Provider event retention (FORK.md) still reads the upgraded schema.
	ended, err := s.ListForkEndedSessions(ctx)
	mustNoError(t, err)
	if len(ended) != 1 || ended[0].ID != "p1-1" {
		t.Fatalf("ended sessions = %+v", ended)
	}
	if _, err := s.PurgeForkProviderEvents(ctx, "p1-1", []domain.SessionID{"p1-1"}, 100); err != nil {
		t.Fatalf("purge provider events on the upgraded schema: %v", err)
	}
}
