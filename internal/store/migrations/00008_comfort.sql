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

-- +goose Down
DROP TABLE log_patterns;
DROP TABLE notify_cursors;
