package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
)

// Fork (Icosa2050, FORK.md "Provider event retention"): queries for the
// fork-only job that deletes the raw provider-event archive
// (conversation_provider_events) of sessions that ended long ago. Sessions,
// conversations, turns, activities and worktrees are never touched; the
// transcript does not read this table. TestForkProviderEventRetention* runs
// these against the migrated schema, so an upstream rename of a column they
// read fails there.

// ForkEndedSession is a terminated session with the time it ended: its
// terminated_at, or its last update for rows archived before that column
// existed (the same rule as ListReleasedArchivedSessions).
type ForkEndedSession struct {
	ID      domain.SessionID
	EndedAt time.Time
}

// ListForkEndedSessions returns every terminated session with its end time.
func (s *Store) ListForkEndedSessions(ctx context.Context) ([]ForkEndedSession, error) {
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT id, terminated_at, updated_at FROM sessions WHERE is_terminated = 1 ORDER BY id`)
	if err != nil {
		return nil, fmt.Errorf("list ended sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ForkEndedSession
	for rows.Next() {
		var (
			id         string
			terminated sql.NullTime
			updated    time.Time
		)
		if err := rows.Scan(&id, &terminated, &updated); err != nil {
			return nil, fmt.Errorf("scan ended session: %w", err)
		}
		ended := updated
		if terminated.Valid {
			ended = terminated.Time
		}
		out = append(out, ForkEndedSession{ID: domain.SessionID(id), EndedAt: ended.UTC()})
	}
	return out, rows.Err()
}

// forkPurgeProviderEvents deletes one batch of a session's provider events.
// ?1 is the session, ?2 a JSON array of every session that may lose its events
// (terminated before the cutoff), ?3 the batch size. The set is re-checked in
// the same statement: a session restored since the caller listed it
// (is_terminated = 0) drops out, so its archive is kept. A row is deleted only when
// every session its conversation belongs to (owner, current, and the reviewed
// session of a reviewer conversation) is in ?2, so a conversation a live or
// recently ended session still uses keeps its whole archive. The last
// turn.completed row of each conversation branch is always kept: it is the
// evidence SelectVerifiedAuthenticationTurn reads after a restore.
const forkPurgeProviderEvents = `
WITH ended(id) AS (
  SELECT s.id FROM json_each(?2) j JOIN sessions s ON s.id = j.value WHERE s.is_terminated = 1
)
DELETE FROM conversation_provider_events WHERE id IN (
  SELECT e.id FROM conversation_provider_events e
  JOIN conversations c ON c.id = e.conversation_id
  WHERE e.session_id = ?1 AND e.session_id IN ended
    AND (c.session_id IS NULL OR c.session_id IN ended)
    AND (c.current_session_id IS NULL OR c.current_session_id IN ended)
    AND (c.review_id IS NULL OR
         (SELECT r.session_id FROM review r WHERE r.id = c.review_id) IN ended)
    AND (c.current_review_id IS NULL OR
         (SELECT r.session_id FROM review r WHERE r.id = c.current_review_id) IN ended)
    AND NOT (e.method = 'turn.completed' AND e.id = (
      SELECT MAX(k.id) FROM conversation_provider_events k
      WHERE k.branch_id = e.branch_id AND k.conversation_id = e.conversation_id
        AND k.method = 'turn.completed'))
  ORDER BY e.id
  LIMIT ?3
)`

// PurgeForkProviderEvents deletes at most limit provider events of session in
// one short write transaction and returns how many it removed. ended lists
// every session whose events may go (see forkPurgeProviderEvents); session
// itself must be in it.
func (s *Store) PurgeForkProviderEvents(ctx context.Context, session domain.SessionID, ended []domain.SessionID, limit int) (int64, error) {
	if limit <= 0 || len(ended) == 0 {
		return 0, nil
	}
	set, err := json.Marshal(ended)
	if err != nil {
		return 0, err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return 0, err
	}
	defer s.writeMu.Unlock()
	res, err := s.writeDB.ExecContext(ctx, forkPurgeProviderEvents, string(session), string(set), limit)
	if err != nil {
		return 0, fmt.Errorf("purge provider events of %s: %w", session, err)
	}
	return res.RowsAffected()
}

// ForkActivity is when chat work last happened, for the retention job's idle
// check. Zero times mean never.
type ForkActivity struct {
	// LastProviderEvent is when the newest provider event was received.
	LastProviderEvent time.Time
	// LastActiveSession is the latest activity time of a live session whose
	// activity state is "active".
	LastActiveSession time.Time
}

// ForkLastActivity reads ForkActivity. Both lookups are cheap: the newest
// event by primary key, and the live sessions marked active. Reviewer
// activity states are not read: they are left "active" on ended reviews, and
// a chat reviewer's turn writes provider events anyway.
func (s *Store) ForkLastActivity(ctx context.Context) (ForkActivity, error) {
	var out ForkActivity
	var last sql.NullTime
	err := s.readDB.QueryRowContext(ctx,
		`SELECT received_at FROM conversation_provider_events ORDER BY id DESC LIMIT 1`).Scan(&last)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return out, fmt.Errorf("read last provider event: %w", err)
	}
	if last.Valid {
		out.LastProviderEvent = last.Time.UTC()
	}
	rows, err := s.readDB.QueryContext(ctx,
		`SELECT activity_last_at FROM sessions WHERE is_terminated = 0 AND activity_state = 'active'`)
	if err != nil {
		return out, fmt.Errorf("read active sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var at sql.NullTime
		if err := rows.Scan(&at); err != nil {
			return out, fmt.Errorf("scan active session: %w", err)
		}
		if at.Valid && at.Time.After(out.LastActiveSession) {
			out.LastActiveSession = at.Time.UTC()
		}
	}
	return out, rows.Err()
}

// ForkPageStats returns the database page size, page count and free pages.
func (s *Store) ForkPageStats(ctx context.Context) (pageSize, pageCount, freePages int64, err error) {
	if err = s.readDB.QueryRowContext(ctx, "PRAGMA page_size").Scan(&pageSize); err != nil {
		return 0, 0, 0, fmt.Errorf("page_size: %w", err)
	}
	if err = s.readDB.QueryRowContext(ctx, "PRAGMA page_count").Scan(&pageCount); err != nil {
		return 0, 0, 0, fmt.Errorf("page_count: %w", err)
	}
	if freePages, err = s.FreelistCount(ctx); err != nil {
		return 0, 0, 0, err
	}
	return pageSize, pageCount, freePages, nil
}

// ForkAutoVacuumMode returns PRAGMA auto_vacuum (2 = INCREMENTAL).
func (s *Store) ForkAutoVacuumMode(ctx context.Context) (int, error) {
	var mode int
	if err := s.readDB.QueryRowContext(ctx, "PRAGMA auto_vacuum").Scan(&mode); err != nil {
		return 0, fmt.Errorf("auto_vacuum: %w", err)
	}
	return mode, nil
}

// ForkIncrementalVacuum returns up to pages free pages to the file system
// under the store's write lock (auto_vacuum is INCREMENTAL since migration
// 20261028124744441).
func (s *Store) ForkIncrementalVacuum(ctx context.Context, pages int64) error {
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	return s.IncrementalVacuum(ctx, pages)
}
