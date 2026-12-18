-- +goose Up
-- The mods of a server's modpack, read from the pack's manifest: a cache for
-- the pack version named by servers.pack_files_key.
CREATE TABLE pack_files (
    server_id   TEXT NOT NULL,
    position    INTEGER NOT NULL,            -- order of the manifest
    project_id  TEXT NOT NULL,
    file_id     TEXT NOT NULL,               -- CurseForge file id, Modrinth version id
    file_name   TEXT NOT NULL DEFAULT '',
    sha1        TEXT NOT NULL DEFAULT '',    -- Modrinth
    fingerprint INTEGER NOT NULL DEFAULT 0,  -- CurseForge (murmur2)
    name        TEXT NOT NULL DEFAULT '',
    page_url    TEXT NOT NULL DEFAULT '',
    client_only INTEGER NOT NULL DEFAULT 0,  -- Modrinth env.server = unsupported: the image skips it
    bundled     INTEGER NOT NULL DEFAULT 0,  -- carried in the pack's zip (overrides/mods)
    PRIMARY KEY (server_id, position)
);
ALTER TABLE servers ADD COLUMN pack_files_key TEXT NOT NULL DEFAULT '';
-- 0 nothing to do; 1 the pack's exclusions or version changed, the next container resynchronises it;
-- 2 the container was made to resynchronise it (back to 0 once Minecraft starts).
ALTER TABLE servers ADD COLUMN pack_sync INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE servers DROP COLUMN pack_sync;
ALTER TABLE servers DROP COLUMN pack_files_key;
DROP TABLE pack_files;
