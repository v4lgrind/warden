-- +goose Up
CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE,
    password_hash TEXT NOT NULL,
    created_at    TEXT NOT NULL
);

CREATE TABLE sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL,
    renewed_at TEXT NOT NULL
);

CREATE TABLE servers (
    id            TEXT PRIMARY KEY,
    name          TEXT NOT NULL UNIQUE,
    type          TEXT NOT NULL,
    mc_version    TEXT NOT NULL,
    port          INTEGER NOT NULL UNIQUE,
    memory_mb     INTEGER NOT NULL,
    rcon_password TEXT NOT NULL,
    last_error    TEXT,
    created_at    TEXT NOT NULL
);

ALTER TABLE audit_events ADD COLUMN actor TEXT;

-- +goose Down
ALTER TABLE audit_events DROP COLUMN actor;
DROP TABLE servers;
DROP TABLE sessions;
DROP TABLE users;
