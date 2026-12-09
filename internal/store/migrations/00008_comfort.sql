-- +goose Up
-- J5: where each notification destination is in the journal of events.
CREATE TABLE notify_cursors (
    destination_id TEXT PRIMARY KEY,
    last_event_id  INTEGER NOT NULL,
    updated_at     TEXT NOT NULL
);

-- Regular expressions whose match in a server's log raises an alert.
CREATE TABLE log_patterns (
    id         INTEGER PRIMARY KEY,
    server_id  TEXT NOT NULL,
    name       TEXT NOT NULL DEFAULT '',
    pattern    TEXT NOT NULL,
    created_at TEXT NOT NULL
);
CREATE INDEX log_patterns_server ON log_patterns(server_id);

-- Restarts and commands run on a schedule, with warnings in the game.
CREATE TABLE scheduled_tasks (
    id           INTEGER PRIMARY KEY,
    server_id    TEXT NOT NULL,
    action       TEXT NOT NULL CHECK (action IN ('restart', 'command')),
    command      TEXT NOT NULL DEFAULT '',
    schedule     TEXT NOT NULL,
    warnings     TEXT NOT NULL DEFAULT '[]', -- seconds before, e.g. [300,60,10]
    warning_text TEXT NOT NULL DEFAULT '',
    lang         TEXT NOT NULL DEFAULT 'fr',
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    last_slot    TEXT
);
CREATE INDEX scheduled_tasks_server ON scheduled_tasks(server_id);

-- The SSO account (issuer + sub) linked to the admin by the "Link" button.
CREATE TABLE oidc_links (
    user_id   INTEGER PRIMARY KEY,
    issuer    TEXT NOT NULL,
    subject   TEXT NOT NULL,
    linked_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE oidc_links;
DROP TABLE scheduled_tasks;
DROP TABLE log_patterns;
DROP TABLE notify_cursors;
