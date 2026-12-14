-- +goose Up
-- Each mod and dependency gets an exact version (version_id '' = not pinned yet, the image chooses).
ALTER TABLE mod_entries ADD COLUMN kind TEXT NOT NULL DEFAULT 'entry' CHECK (kind IN ('entry', 'dependency'));
ALTER TABLE mod_entries ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN version_id TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN version_label TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN version_type TEXT NOT NULL DEFAULT '';      -- release | beta
ALTER TABLE mod_entries ADD COLUMN file_name TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN incompatible_for TEXT NOT NULL DEFAULT '';  -- Minecraft version that disabled it
ALTER TABLE mod_entries ADD COLUMN update_version_id TEXT NOT NULL DEFAULT ''; -- update found by the last check
ALTER TABLE mod_entries ADD COLUMN update_label TEXT NOT NULL DEFAULT '';
ALTER TABLE mod_entries ADD COLUMN update_date TEXT NOT NULL DEFAULT '';

-- Which entries ask for which dependency.
CREATE TABLE mod_requires (
    dependency_id INTEGER NOT NULL,
    entry_id      INTEGER NOT NULL,
    PRIMARY KEY (dependency_id, entry_id)
);

-- Jars recognised by their fingerprint, or linked by hand to a project.
CREATE TABLE jar_ids (
    server_id         TEXT NOT NULL,
    sha1              TEXT NOT NULL,
    source            TEXT NOT NULL DEFAULT '',
    project_id        TEXT NOT NULL DEFAULT '',
    version_id        TEXT NOT NULL DEFAULT '',   -- '' when linked by hand (version unknown)
    title             TEXT NOT NULL DEFAULT '',
    version_label     TEXT NOT NULL DEFAULT '',
    linked            INTEGER NOT NULL DEFAULT 0,
    update_version_id TEXT NOT NULL DEFAULT '',
    update_label      TEXT NOT NULL DEFAULT '',
    update_date       TEXT NOT NULL DEFAULT '',
    checked_at        TEXT NOT NULL,
    PRIMARY KEY (server_id, sha1)
);

ALTER TABLE servers ADD COLUMN mods_pinned INTEGER NOT NULL DEFAULT 0;         -- existing jars fingerprinted and pinned
ALTER TABLE servers ADD COLUMN mods_checked_at TEXT;                           -- last update check
ALTER TABLE servers ADD COLUMN mods_backup_pending INTEGER NOT NULL DEFAULT 0; -- mods updated: back up before the next start
ALTER TABLE servers ADD COLUMN pack_new_version TEXT NOT NULL DEFAULT '';       -- newer modpack version found by the last check

ALTER TABLE version_changes ADD COLUMN kind TEXT NOT NULL DEFAULT 'version' CHECK (kind IN ('version', 'mods'));

-- +goose Down
ALTER TABLE version_changes DROP COLUMN kind;
ALTER TABLE servers DROP COLUMN pack_new_version;
ALTER TABLE servers DROP COLUMN mods_backup_pending;
ALTER TABLE servers DROP COLUMN mods_checked_at;
ALTER TABLE servers DROP COLUMN mods_pinned;
DROP TABLE jar_ids;
DROP TABLE mod_requires;
ALTER TABLE mod_entries DROP COLUMN update_date;
ALTER TABLE mod_entries DROP COLUMN update_label;
ALTER TABLE mod_entries DROP COLUMN update_version_id;
ALTER TABLE mod_entries DROP COLUMN incompatible_for;
ALTER TABLE mod_entries DROP COLUMN file_name;
ALTER TABLE mod_entries DROP COLUMN version_type;
ALTER TABLE mod_entries DROP COLUMN version_label;
ALTER TABLE mod_entries DROP COLUMN version_id;
ALTER TABLE mod_entries DROP COLUMN project_id;
ALTER TABLE mod_entries DROP COLUMN kind;
