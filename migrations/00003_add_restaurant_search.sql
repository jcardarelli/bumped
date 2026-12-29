-- +goose Up
-- Full-text search over restaurants. The flattened search_text column holds
-- the human-readable document that gets indexed; internal/store keeps it in
-- sync on every write, and the triggers below mirror it into the FTS5 index
-- no matter which process (server or CLI) wrote the row.
--
-- ORDER MATTERS: the backfill must run BEFORE the triggers exist, and the
-- index must be bulk-loaded with INSERT ... SELECT. Firing the update
-- trigger's 'delete' command for row ids that were never indexed (every
-- legacy row, because the FTS table did not exist yet) corrupts the
-- database ("database disk image is malformed"). After this migration the
-- invariant holds: every row in restaurants has an index entry, so the
-- triggers only ever delete entries that exist. Do not reorder these
-- statements.
ALTER TABLE restaurants ADD COLUMN search_text TEXT NOT NULL DEFAULT '';

-- Backfill existing rows first, while no triggers can fire. Website URLs
-- are excluded to match internal/store's searchDoc. coalesce guards the
-- nullable detail columns on legacy databases; 00002 normally already
-- backfilled them, but this migration must stand on its own.
UPDATE restaurants SET search_text = trim(
	coalesce(name, '') || ' ' || coalesce(chef, '') || ' ' || coalesce(address, '') || ' ' ||
	coalesce(state, '') || ' ' || coalesce(info, '') || ' ' || coalesce(hours, '') || ' ' ||
	coalesce(staff, '') || ' ' || coalesce(photos, '') || ' ' || coalesce(menus, '')
);

CREATE VIRTUAL TABLE restaurant_search USING fts5(
	search_text,
	content=restaurants,
	content_rowid=id
);

-- Populate the index for rows that existed before this migration.
INSERT INTO restaurant_search(rowid, search_text)
	SELECT id, search_text FROM restaurants;

-- +goose StatementBegin
CREATE TRIGGER restaurants_fts_insert AFTER INSERT ON restaurants BEGIN
	INSERT INTO restaurant_search(rowid, search_text) VALUES (new.id, new.search_text);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER restaurants_fts_delete AFTER DELETE ON restaurants BEGIN
	INSERT INTO restaurant_search(restaurant_search, rowid, search_text) VALUES ('delete', old.id, old.search_text);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER restaurants_fts_update AFTER UPDATE OF search_text ON restaurants BEGIN
	INSERT INTO restaurant_search(restaurant_search, rowid, search_text) VALUES ('delete', old.id, old.search_text);
	INSERT INTO restaurant_search(rowid, search_text) VALUES (new.id, new.search_text);
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS restaurants_fts_insert;
DROP TRIGGER IF EXISTS restaurants_fts_delete;
DROP TRIGGER IF EXISTS restaurants_fts_update;
DROP TABLE IF EXISTS restaurant_search;
ALTER TABLE restaurants DROP COLUMN search_text;