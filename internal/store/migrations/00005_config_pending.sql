-- +goose Up
-- What changed in the configuration and when, as a JSON list of {"ref","at"}:
-- the restart banner names the changes made after the server last started.
ALTER TABLE servers ADD COLUMN config_pending TEXT;

-- +goose Down
ALTER TABLE servers DROP COLUMN config_pending;
