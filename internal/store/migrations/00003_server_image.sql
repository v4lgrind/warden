-- +goose Up
-- The image chosen at creation, so starting a server never needs Mojang's catalog again.
ALTER TABLE servers ADD COLUMN image TEXT;

-- +goose Down
ALTER TABLE servers DROP COLUMN image;
