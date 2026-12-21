-- +goose Up

-- Fork: retention seam (FORK.md, "Keep sessions on merge"). Upstream #11127
-- turns archive on merge on for live workers and defaults the setting on; the
-- fork keeps sessions open, so no session is switched and the setting starts off.
UPDATE sessions
SET terminate_on_pr_merge = 0
WHERE kind IN ('orchestrator', 'bot')
  AND terminate_on_pr_merge != 0;

-- Archive on merge (Settings, General): off keeps every session open after its
-- pull requests merge. Off by default in the fork.
ALTER TABLE app_settings ADD COLUMN archive_on_merge INTEGER NOT NULL DEFAULT 0
    CHECK (archive_on_merge IN (0, 1));

-- +goose Down
ALTER TABLE app_settings DROP COLUMN archive_on_merge;
