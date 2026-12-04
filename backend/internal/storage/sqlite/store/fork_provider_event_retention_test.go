package store_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/sqlitetest"
)

// Fork (Icosa2050, FORK.md "Provider event retention"): the purge query runs
// against the migrated schema, so an upstream rename of a column it reads
// fails here.

type forkRetentionFixture struct {
	t   *testing.T
	s   *sqlite.Store
	raw *sql.DB
}

func newForkRetentionFixture(t *testing.T) *forkRetentionFixture {
	t.Helper()
	dir := t.TempDir()
	s := sqlitetest.MustOpenAt(t, dir)
	raw, err := sql.Open("sqlite", "file:"+filepath.Join(dir, "ao.db")+failureStorePragmas)
	mustNoError(t, err)
	t.Cleanup(func() { _ = raw.Close() })
	seedProject(t, s, "retention")
	return &forkRetentionFixture{t: t, s: s, raw: raw}
}

func (f *forkRetentionFixture) session() domain.SessionRecord {
	f.t.Helper()
	rec := sampleRecord("retention")
	rec.Metadata.ControllerGeneration = "gen-1"
	sess, err := f.s.CreateSession(context.Background(), rec)
	mustNoError(f.t, err)
	return sess
}

func (f *forkRetentionFixture) conversation(sess domain.SessionRecord) string {
	f.t.Helper()
	conv, err := f.s.CreateConversation(context.Background(), "conv-"+string(sess.ID),
		domain.ConversationScopeSession, "retention", sess.ID, testNow)
	mustNoError(f.t, err)
	return conv.ID
}

// events appends one provider event per method and returns their ids.
func (f *forkRetentionFixture) events(conv string, sess domain.SessionID, methods ...string) []int64 {
	f.t.Helper()
	ctx := context.Background()
	for i, method := range methods {
		_, err := f.s.ProjectProviderEvent(ctx, conv, sess, "gen-1", "", method,
			fmt.Sprintf(`{"n":%d}`, i), testNow, func(context.Context) error { return nil })
		mustNoError(f.t, err)
	}
	return f.ids(conv)
}

func (f *forkRetentionFixture) ids(conv string) []int64 {
	f.t.Helper()
	rows, err := f.raw.Query(`SELECT id FROM conversation_provider_events WHERE conversation_id = ? ORDER BY id`, conv)
	mustNoError(f.t, err)
	defer func() { _ = rows.Close() }()
	var out []int64
	for rows.Next() {
		var id int64
		mustNoError(f.t, rows.Scan(&id))
		out = append(out, id)
	}
	mustNoError(f.t, rows.Err())
	return out
}

func (f *forkRetentionFixture) exec(query string, args ...any) {
	f.t.Helper()
	_, err := f.raw.Exec(query, args...)
	mustNoError(f.t, err)
}

func (f *forkRetentionFixture) terminate(id domain.SessionID) {
	f.exec(`UPDATE sessions SET is_terminated = 1, activity_state = 'exited' WHERE id = ?`, id)
}

func (f *forkRetentionFixture) purgeAll(id domain.SessionID, ended []domain.SessionID, limit int) int64 {
	f.t.Helper()
	var total int64
	for {
		n, err := f.s.PurgeForkProviderEvents(context.Background(), id, ended, limit)
		mustNoError(f.t, err)
		total += n
		if n < int64(limit) {
			return total
		}
	}
}

func TestForkProviderEventRetentionKeepsEveryTurnCompleted(t *testing.T) {
	f := newForkRetentionFixture(t)
	sess := f.session()
	conv := f.conversation(sess)
	// A successful turn, then a failed one: SelectVerifiedAuthenticationTurn
	// needs the successful turn's completion, which is not the newest.
	ids := f.events(conv, sess.ID,
		"message.delta", "message.delta", "turn.completed",
		"message.delta", "turn.completed",
		"message.delta", "turn.completed", "message.delta")
	f.exec(`UPDATE conversation_provider_events SET payload_json = '{"turnState":"failed","error":"boom"}' WHERE id = ?`, ids[6])
	f.exec(`UPDATE conversation_provider_events SET branch_id = 'other-branch' WHERE id = ?`, ids[4])
	f.terminate(sess.ID)

	if got := f.purgeAll(sess.ID, []domain.SessionID{sess.ID}, 2); got != 5 {
		t.Fatalf("deleted %d rows, want the 5 deltas", got)
	}
	left := f.ids(conv)
	if len(left) != 3 || left[0] != ids[2] || left[1] != ids[4] || left[2] != ids[6] {
		t.Fatalf("kept %v, want every turn.completed %v", left, []int64{ids[2], ids[4], ids[6]})
	}
	// A second pass finds nothing more.
	if got := f.purgeAll(sess.ID, []domain.SessionID{sess.ID}, 2); got != 0 {
		t.Fatalf("second pass deleted %d", got)
	}
}

func TestForkProviderEventRetentionSparesConversationsALiveSessionUses(t *testing.T) {
	f := newForkRetentionFixture(t)
	old, live := f.session(), f.session()
	conv := f.conversation(old)
	f.events(conv, old.ID, "message.delta", "message.delta", "turn.completed")
	f.terminate(old.ID)
	// The conversation moved on to a live session (handoff).
	f.exec(`UPDATE conversations SET current_session_id = ? WHERE id = ?`, live.ID, conv)

	if got := f.purgeAll(old.ID, []domain.SessionID{old.ID}, 10); got != 0 {
		t.Fatalf("deleted %d rows of a conversation a live session uses", got)
	}
	// Once that session has ended and is in the set too, the old rows go.
	f.terminate(live.ID)
	if got := f.purgeAll(old.ID, []domain.SessionID{old.ID, live.ID}, 10); got != 2 {
		t.Fatalf("deleted %d rows, want 2", got)
	}
	// A session in the set that was restored since it was listed keeps its rows.
	again := f.session()
	againConv := f.conversation(again)
	f.events(againConv, again.ID, "message.delta", "turn.completed")
	if got := f.purgeAll(again.ID, []domain.SessionID{again.ID}, 10); got != 0 {
		t.Fatalf("deleted %d rows of a live session listed as ended", got)
	}
	// Rows of a session outside the set are never touched.
	if got := f.purgeAll(again.ID, []domain.SessionID{old.ID, live.ID}, 10); got != 0 {
		t.Fatalf("deleted %d rows of a session outside the set", got)
	}
}

func TestForkProviderEventRetentionReviewerConversation(t *testing.T) {
	f := newForkRetentionFixture(t)
	ctx := context.Background()
	worker := f.session()
	mustNoError(t, f.s.UpsertReview(ctx, domain.Review{
		ID: "rev-retention", SessionID: worker.ID, ProjectID: worker.ProjectID,
		Harness: domain.ReviewerClaudeCode, CreatedAt: testNow, UpdatedAt: testNow,
	}))
	conv, err := f.s.CreateReviewConversation(ctx, "conv-review", "rev-retention", worker.ProjectID, worker.ID, testNow)
	mustNoError(t, err)
	claimed, err := f.s.ClaimReviewChatController(ctx, "rev-retention", "provider-r", "gen-r", testNow)
	if err != nil || !claimed {
		t.Fatalf("claim reviewer controller: claimed=%v err=%v", claimed, err)
	}
	for _, method := range []string{"message.delta", "turn.completed", "message.delta"} {
		_, err := f.s.ProjectReviewProviderEvent(ctx, conv.ID, worker.ID, "rev-retention", "gen-r", "", method, `{}`, testNow,
			func(context.Context) error { return nil })
		mustNoError(t, err)
	}
	if got := len(f.ids(conv.ID)); got != 3 {
		t.Fatalf("seeded %d reviewer rows, want 3", got)
	}
	f.terminate(worker.ID)
	if got := f.purgeAll(worker.ID, []domain.SessionID{worker.ID}, 10); got != 2 {
		t.Fatalf("deleted %d reviewer rows, want 2 (turn.completed kept)", got)
	}
}

func TestForkProviderEventRetentionEndedSessionsAndActivity(t *testing.T) {
	f := newForkRetentionFixture(t)
	ctx := context.Background()
	live, ended, legacy := f.session(), f.session(), f.session()
	f.terminate(ended.ID)
	f.terminate(legacy.ID)
	endedAt := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	updatedAt := time.Date(2026, 10, 1, 8, 0, 0, 0, time.UTC)
	f.exec(`UPDATE sessions SET terminated_at = ? WHERE id = ?`, endedAt, ended.ID)
	// Archived before terminated_at existed: falls back to updated_at.
	f.exec(`UPDATE sessions SET terminated_at = NULL, updated_at = ? WHERE id = ?`, updatedAt, legacy.ID)

	list, err := f.s.ListForkEndedSessions(ctx)
	mustNoError(t, err)
	got := map[domain.SessionID]time.Time{}
	for _, e := range list {
		got[e.ID] = e.EndedAt
	}
	if len(got) != 2 || !got[ended.ID].Equal(endedAt) || !got[legacy.ID].Equal(updatedAt) {
		t.Fatalf("ended sessions = %v", got)
	}
	if _, ok := got[live.ID]; ok {
		t.Fatal("live session listed as ended")
	}

	// sampleRecord starts sessions active; the newest event is the last one
	// written.
	activeAt := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	f.exec(`UPDATE sessions SET activity_last_at = ? WHERE id = ?`, activeAt, live.ID)
	conv := f.conversation(live)
	eventAt := time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC)
	_, err = f.s.ProjectProviderEvent(ctx, conv, live.ID, "gen-1", "", "message.delta", `{}`, eventAt,
		func(context.Context) error { return nil })
	mustNoError(t, err)
	act, err := f.s.ForkLastActivity(ctx)
	mustNoError(t, err)
	if !act.LastActiveSession.Equal(activeAt) || !act.LastProviderEvent.Equal(eventAt) {
		t.Fatalf("activity = %+v, want session %v and event %v", act, activeAt, eventAt)
	}
	f.exec(`UPDATE sessions SET activity_state = 'idle' WHERE id = ?`, live.ID)
	act, err = f.s.ForkLastActivity(ctx)
	mustNoError(t, err)
	if !act.LastActiveSession.IsZero() {
		t.Fatalf("idle session still counted: %+v", act)
	}

	pageSize, pageCount, _, err := f.s.ForkPageStats(ctx)
	mustNoError(t, err)
	mode, err := f.s.ForkAutoVacuumMode(ctx)
	mustNoError(t, err)
	if pageSize <= 0 || pageCount <= 0 || mode != 2 {
		t.Fatalf("page stats %d/%d, auto_vacuum %d (want INCREMENTAL)", pageSize, pageCount, mode)
	}
	mustNoError(t, f.s.ForkIncrementalVacuum(ctx, 8))
}
