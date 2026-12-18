-- +goose Up
-- CurseForge packs were recorded without their loader, so their servers were
-- taken for vanilla. Forget their cached content: the next read of the pack's
-- manifest records the loader.
UPDATE servers SET pack_files_key = ''
WHERE json_extract(pack, '$.source') = 'curseforge' AND IFNULL(json_extract(pack, '$.loader'), '') = '';

-- +goose Down
SELECT 1;
