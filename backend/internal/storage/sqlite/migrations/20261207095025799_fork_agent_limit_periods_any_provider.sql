-- +goose Up
-- Fork (Icosa2050, FORK.md "Limit history"): accept limit peaks from any
-- registered provider (such as Agy), as upstream 20261130123509238 does for
-- agent_limit_readings. RecordAgentLimitReadings folds every reading into
-- these tables in the same transaction, so a narrower CHECK here rolls back
-- the whole reading batch. Timestamped after every upstream migration of the
-- 2026-12-07 sync, so pass-1 and pass-2 builds share the schema head.
CREATE TABLE agent_limit_periods_next (
    provider          TEXT    NOT NULL CHECK (trim(provider) <> ''),
    login             TEXT    NOT NULL CHECK (trim(login) <> ''),
    window_id         TEXT    NOT NULL CHECK (trim(window_id) <> ''),
    started_at_ms     INTEGER NOT NULL,
    email             TEXT    NOT NULL DEFAULT '',
    account_id        TEXT    NOT NULL DEFAULT '',
    plan              TEXT    NOT NULL DEFAULT '',
    label             TEXT    NOT NULL DEFAULT '',
    duration_minutes  INTEGER NOT NULL DEFAULT 0,
    resets_at_ms      INTEGER NOT NULL,
    peak_used_percent REAL    NOT NULL,
    last_used_percent REAL    NOT NULL,
    readings          INTEGER NOT NULL,
    last_read_at_ms   INTEGER NOT NULL,
    PRIMARY KEY (provider, login, window_id, started_at_ms)
) WITHOUT ROWID;

INSERT INTO agent_limit_periods_next (
    provider, login, window_id, started_at_ms, email, account_id, plan, label,
    duration_minutes, resets_at_ms, peak_used_percent, last_used_percent,
    readings, last_read_at_ms
)
SELECT provider, login, window_id, started_at_ms, email, account_id, plan, label,
       duration_minutes, resets_at_ms, peak_used_percent, last_used_percent,
       readings, last_read_at_ms
FROM agent_limit_periods;

DROP TABLE agent_limit_periods;
ALTER TABLE agent_limit_periods_next RENAME TO agent_limit_periods;
CREATE INDEX agent_limit_periods_last_read_at ON agent_limit_periods (last_read_at_ms);

CREATE TABLE agent_limit_days_next (
    provider         TEXT    NOT NULL CHECK (trim(provider) <> ''),
    login            TEXT    NOT NULL CHECK (trim(login) <> ''),
    window_id        TEXT    NOT NULL CHECK (trim(window_id) <> ''),
    day              TEXT    NOT NULL,
    email            TEXT    NOT NULL DEFAULT '',
    label            TEXT    NOT NULL DEFAULT '',
    duration_minutes INTEGER NOT NULL DEFAULT 0,
    max_used_percent REAL    NOT NULL,
    readings         INTEGER NOT NULL,
    last_read_at_ms  INTEGER NOT NULL,
    PRIMARY KEY (provider, login, window_id, day)
) WITHOUT ROWID;

INSERT INTO agent_limit_days_next (
    provider, login, window_id, day, email, label, duration_minutes,
    max_used_percent, readings, last_read_at_ms
)
SELECT provider, login, window_id, day, email, label, duration_minutes,
       max_used_percent, readings, last_read_at_ms
FROM agent_limit_days;

DROP TABLE agent_limit_days;
ALTER TABLE agent_limit_days_next RENAME TO agent_limit_days;

-- +goose Down
-- The old CHECK cannot hold other providers: like upstream 20261130123509238's
-- Down, keep the claude/codex rows and drop the rest. Fleet rollback restores
-- an ao.db backup or sets AO_ALLOW_NEWER_SCHEMA=1 instead (FORK.md).
CREATE TABLE agent_limit_periods_previous (
    provider          TEXT    NOT NULL CHECK (provider IN ('claude', 'codex')),
    login             TEXT    NOT NULL CHECK (trim(login) <> ''),
    window_id         TEXT    NOT NULL CHECK (trim(window_id) <> ''),
    started_at_ms     INTEGER NOT NULL,
    email             TEXT    NOT NULL DEFAULT '',
    account_id        TEXT    NOT NULL DEFAULT '',
    plan              TEXT    NOT NULL DEFAULT '',
    label             TEXT    NOT NULL DEFAULT '',
    duration_minutes  INTEGER NOT NULL DEFAULT 0,
    resets_at_ms      INTEGER NOT NULL,
    peak_used_percent REAL    NOT NULL,
    last_used_percent REAL    NOT NULL,
    readings          INTEGER NOT NULL,
    last_read_at_ms   INTEGER NOT NULL,
    PRIMARY KEY (provider, login, window_id, started_at_ms)
) WITHOUT ROWID;

INSERT INTO agent_limit_periods_previous (
    provider, login, window_id, started_at_ms, email, account_id, plan, label,
    duration_minutes, resets_at_ms, peak_used_percent, last_used_percent,
    readings, last_read_at_ms
)
SELECT provider, login, window_id, started_at_ms, email, account_id, plan, label,
       duration_minutes, resets_at_ms, peak_used_percent, last_used_percent,
       readings, last_read_at_ms
FROM agent_limit_periods
WHERE provider IN ('claude', 'codex');

DROP TABLE agent_limit_periods;
ALTER TABLE agent_limit_periods_previous RENAME TO agent_limit_periods;
CREATE INDEX agent_limit_periods_last_read_at ON agent_limit_periods (last_read_at_ms);

CREATE TABLE agent_limit_days_previous (
    provider         TEXT    NOT NULL CHECK (provider IN ('claude', 'codex')),
    login            TEXT    NOT NULL CHECK (trim(login) <> ''),
    window_id        TEXT    NOT NULL CHECK (trim(window_id) <> ''),
    day              TEXT    NOT NULL,
    email            TEXT    NOT NULL DEFAULT '',
    label            TEXT    NOT NULL DEFAULT '',
    duration_minutes INTEGER NOT NULL DEFAULT 0,
    max_used_percent REAL    NOT NULL,
    readings         INTEGER NOT NULL,
    last_read_at_ms  INTEGER NOT NULL,
    PRIMARY KEY (provider, login, window_id, day)
) WITHOUT ROWID;

INSERT INTO agent_limit_days_previous (
    provider, login, window_id, day, email, label, duration_minutes,
    max_used_percent, readings, last_read_at_ms
)
SELECT provider, login, window_id, day, email, label, duration_minutes,
       max_used_percent, readings, last_read_at_ms
FROM agent_limit_days
WHERE provider IN ('claude', 'codex');

DROP TABLE agent_limit_days;
ALTER TABLE agent_limit_days_previous RENAME TO agent_limit_days;
