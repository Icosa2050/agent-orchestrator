-- +goose Up
-- The project instructions each session was last given, as a hash, so a rule
-- edit can be told to an existing session on its next turn. Kept apart from
-- sessions so recording it never bumps the session's revision.
CREATE TABLE session_project_rules (
    session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
    rules_hash TEXT NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS session_project_rules;
