-- +goose Up
-- When the configuration last changed, to tell whether a running server needs a restart.
ALTER TABLE servers ADD COLUMN config_changed_at TEXT;

-- +goose Down
ALTER TABLE servers DROP COLUMN config_changed_at;
