-- +goose Up
-- Mods asked for by the admin; the image downloads them (MODRINTH_PROJECTS, CURSEFORGE_FILES).
CREATE TABLE mod_entries (
    id        INTEGER PRIMARY KEY,
    server_id TEXT NOT NULL,
    source    TEXT NOT NULL CHECK (source IN ('modrinth', 'curseforge')),
    ref       TEXT NOT NULL,             -- the form passed to the image
    label     TEXT NOT NULL DEFAULT '',
    page_url  TEXT NOT NULL DEFAULT '',
    fixed     INTEGER NOT NULL DEFAULT 0, -- pinned version: does not follow a Minecraft version change
    enabled   INTEGER NOT NULL DEFAULT 1,
    added_at  TEXT NOT NULL,
    UNIQUE (server_id, source, ref)
);
CREATE INDEX mod_entries_server ON mod_entries(server_id, id);

-- One row per Minecraft or modpack version change, enough to go back.
CREATE TABLE version_changes (
    id             INTEGER PRIMARY KEY,
    server_id      TEXT NOT NULL,
    at             TEXT NOT NULL,
    from_version   TEXT NOT NULL,
    to_version     TEXT NOT NULL,
    from_label     TEXT NOT NULL DEFAULT '', -- what the admin saw: the version, or the pack version
    to_label       TEXT NOT NULL DEFAULT '',
    from_image     TEXT NOT NULL,
    from_pack      TEXT,          -- JSON of the pack before (NULL: not a modpack)
    mods_before    TEXT NOT NULL, -- JSON of the mod_entries rows before
    backup_id      INTEGER NOT NULL,
    rolled_back_at TEXT
);
CREATE INDEX version_changes_server ON version_changes(server_id, id);

ALTER TABLE servers ADD COLUMN pack TEXT;                           -- JSON PackInfo (NULL: not a modpack)
ALTER TABLE servers ADD COLUMN last_start_at TEXT;                  -- container start last seen
ALTER TABLE servers ADD COLUMN mod_sources TEXT NOT NULL DEFAULT ''; -- sources ever passed to the image
ALTER TABLE servers ADD COLUMN mod_count INTEGER;                   -- active jars counted at the last start

-- Backups gain the 'upgrade' kind (taken before a version change, never rotated).
CREATE TABLE backups_new (
    id          INTEGER PRIMARY KEY,
    server_id   TEXT NOT NULL,
    server_name TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('auto', 'manual', 'safety', 'deleted', 'upgrade')),
    file        TEXT NOT NULL UNIQUE,
    size_bytes  INTEGER NOT NULL,
    note        TEXT,
    created_at  TEXT NOT NULL
);
INSERT INTO backups_new SELECT id, server_id, server_name, kind, file, size_bytes, note, created_at FROM backups;
DROP TABLE backups;
ALTER TABLE backups_new RENAME TO backups;
CREATE INDEX backups_server ON backups(server_id, created_at);

-- +goose Down
CREATE TABLE backups_old (
    id          INTEGER PRIMARY KEY,
    server_id   TEXT NOT NULL,
    server_name TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('auto', 'manual', 'safety', 'deleted')),
    file        TEXT NOT NULL UNIQUE,
    size_bytes  INTEGER NOT NULL,
    note        TEXT,
    created_at  TEXT NOT NULL
);
-- 'upgrade' rows cannot be kept by the older schema; their files stay on disk.
INSERT INTO backups_old SELECT id, server_id, server_name, kind, file, size_bytes, note, created_at FROM backups WHERE kind != 'upgrade';
DROP TABLE backups;
ALTER TABLE backups_old RENAME TO backups;
CREATE INDEX backups_server ON backups(server_id, created_at);
ALTER TABLE servers DROP COLUMN mod_count;
ALTER TABLE servers DROP COLUMN mod_sources;
ALTER TABLE servers DROP COLUMN last_start_at;
ALTER TABLE servers DROP COLUMN pack;
DROP TABLE version_changes;
DROP TABLE mod_entries;
