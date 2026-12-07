-- +goose Up
-- J5: where each notification destination is in the journal of events.
CREATE TABLE notify_cursors (
    destination_id TEXT PRIMARY KEY,
    last_event_id  INTEGER NOT NULL,
    updated_at     TEXT NOT NULL
);

-- +goose Down
DROP TABLE notify_cursors;
