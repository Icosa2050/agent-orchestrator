//go:build !race

package sqlite

import "testing"

// Fork (FORK.md, sync 2026-12-07): the any-provider rebuild of the fork's limit
// history keeps every row and index on Up. Down restores the claude/codex
// CHECK, so it keeps those rows and drops the ones that CHECK cannot hold,
// as upstream 20261130123509238's Down does for agent_limit_readings.
func TestForkAgentLimitPeriodsAnyProviderUpDown(t *testing.T) {
	const before, version = 20261203143023430, 20261207095025799
	db := openMigratedDatabaseCopyNoForeignKeys(t, before)
	mustExec(t, db, `INSERT INTO agent_limit_periods (provider, login, window_id, started_at_ms, resets_at_ms, peak_used_percent, last_used_percent, readings, last_read_at_ms)
		VALUES ('claude', 'a@example.com', 'five_hour', 1, 2, 61, 40, 3, 5)`)
	mustExec(t, db, `INSERT INTO agent_limit_days (provider, login, window_id, day, max_used_percent, readings, last_read_at_ms)
		VALUES ('codex', 'b@example.com', 'weekly', '2026-12-01', 12, 2, 5)`)
	count := func(query string) int {
		t.Helper()
		var n int
		if err := db.QueryRow(query).Scan(&n); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return n
	}
	const index = `SELECT count(*) FROM sqlite_master WHERE type = 'index' AND name = 'agent_limit_periods_last_read_at'`

	upTo(t, db, version)
	mustExec(t, db, `INSERT INTO agent_limit_periods (provider, login, window_id, started_at_ms, resets_at_ms, peak_used_percent, last_used_percent, readings, last_read_at_ms)
		VALUES ('agy', 'c@example.com', 'gemini-5h', 1, 2, 15, 15, 1, 5)`)
	mustExec(t, db, `INSERT INTO agent_limit_days (provider, login, window_id, day, max_used_percent, readings, last_read_at_ms)
		VALUES ('agy', 'c@example.com', 'gemini-5h', '2026-12-01', 15, 1, 5)`)
	if _, err := db.Exec(`INSERT INTO agent_limit_days (provider, login, window_id, day, max_used_percent, readings, last_read_at_ms)
		VALUES ('  ', 'd@example.com', 'w', '2026-12-01', 1, 1, 5)`); err == nil {
		t.Fatal("a blank provider was accepted")
	}
	if got := count(`SELECT count(*) FROM agent_limit_periods`) + count(`SELECT count(*) FROM agent_limit_days`); got != 4 {
		t.Fatalf("rows after up = %d, want 4", got)
	}
	if count(index) != 1 {
		t.Fatal("agent_limit_periods_last_read_at missing after up")
	}

	downTo(t, db, before)
	if got := count(`SELECT count(*) FROM agent_limit_periods WHERE provider = 'claude'`) + count(`SELECT count(*) FROM agent_limit_days WHERE provider = 'codex'`); got != 2 {
		t.Fatalf("claude/codex rows after down = %d, want 2", got)
	}
	if got := count(`SELECT count(*) FROM agent_limit_periods WHERE provider = 'agy'`) + count(`SELECT count(*) FROM agent_limit_days WHERE provider = 'agy'`); got != 0 {
		t.Fatalf("agy rows after down = %d, want 0", got)
	}
	if count(index) != 1 {
		t.Fatal("agent_limit_periods_last_read_at missing after down")
	}
	if _, err := db.Exec(`INSERT INTO agent_limit_days (provider, login, window_id, day, max_used_percent, readings, last_read_at_ms)
		VALUES ('agy', 'c@example.com', 'gemini-5h', '2026-12-02', 15, 1, 5)`); err == nil {
		t.Fatal("down did not restore the claude/codex CHECK")
	}
	var integrity string
	if err := db.QueryRow(`PRAGMA integrity_check`).Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity after down = %q, %v", integrity, err)
	}
	upTo(t, db, version)
}
