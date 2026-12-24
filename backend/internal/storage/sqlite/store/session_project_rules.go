package store

import (
	"context"
	"database/sql"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
)

// SessionProjectRulesHash returns the hash of the project instructions the
// session was last given; ok is false when none was recorded.
func (s *Store) SessionProjectRulesHash(ctx context.Context, id domain.SessionID) (string, bool, error) {
	var hash string
	err := s.readDB.QueryRowContext(ctx, `SELECT rules_hash FROM session_project_rules WHERE session_id = ?`, string(id)).Scan(&hash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, errors.Errorf("session project rules: %w", err)
	}
	return hash, true, nil
}

// RecordSessionProjectRulesHash stores hash as the project instructions the
// session was last given. With onlyIfAbsent it keeps a hash already recorded.
func (s *Store) RecordSessionProjectRulesHash(ctx context.Context, id domain.SessionID, hash string, onlyIfAbsent bool) error {
	conflict := `DO UPDATE SET rules_hash = excluded.rules_hash`
	if onlyIfAbsent {
		conflict = `DO NOTHING`
	}
	if _, err := s.writeDB.ExecContext(ctx, `INSERT INTO session_project_rules (session_id, rules_hash)
		SELECT id, ? FROM sessions WHERE id = ?
		ON CONFLICT(session_id) `+conflict, hash, string(id)); err != nil {
		return errors.Errorf("session project rules: %w", err)
	}
	return nil
}
