-- name: GetSessionProjectRulesHash :one
SELECT rules_hash FROM session_project_rules WHERE session_id = ?;

-- name: InsertSessionProjectRulesHashIfAbsent :exec
INSERT INTO session_project_rules (session_id, rules_hash)
SELECT id, sqlc.arg(rules_hash) FROM sessions WHERE id = sqlc.arg(session_id)
ON CONFLICT(session_id) DO NOTHING;

-- name: UpsertSessionProjectRulesHash :exec
INSERT INTO session_project_rules (session_id, rules_hash)
SELECT id, sqlc.arg(rules_hash) FROM sessions WHERE id = sqlc.arg(session_id)
ON CONFLICT(session_id) DO UPDATE SET rules_hash = excluded.rules_hash;
