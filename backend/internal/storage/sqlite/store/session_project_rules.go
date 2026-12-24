package store

import (
	"context"
	"database/sql"

	"github.com/aoagents/agent-orchestrator/backend/internal/domain"
	"github.com/aoagents/agent-orchestrator/backend/internal/errors"
	"github.com/aoagents/agent-orchestrator/backend/internal/storage/sqlite/gen"
)

// SessionProjectRulesHash returns the revision of the project instructions the
// session was last given; ok is false when none was recorded.
func (s *Store) SessionProjectRulesHash(ctx context.Context, id domain.SessionID) (string, bool, error) {
	hash, err := s.qr.GetSessionProjectRulesHash(ctx, string(id))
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
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	var err error
	if onlyIfAbsent {
		err = s.qw.InsertSessionProjectRulesHashIfAbsent(ctx, gen.InsertSessionProjectRulesHashIfAbsentParams{RulesHash: hash, SessionID: id})
	} else {
		err = s.qw.UpsertSessionProjectRulesHash(ctx, gen.UpsertSessionProjectRulesHashParams{RulesHash: hash, SessionID: id})
	}
	if err != nil {
		return errors.Errorf("session project rules: %w", err)
	}
	return nil
}
