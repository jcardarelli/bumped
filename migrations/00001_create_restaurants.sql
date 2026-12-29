-- +goose Up
CREATE TABLE IF NOT EXISTS restaurants (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL,
	stars INTEGER NOT NULL,
	address TEXT NOT NULL,
	chef TEXT NOT NULL,
	state TEXT NOT NULL,
	website TEXT NOT NULL,
	info TEXT NOT NULL,
	hours TEXT NOT NULL DEFAULT '',
	staff TEXT NOT NULL DEFAULT '',
	photos TEXT NOT NULL DEFAULT '',
	menus TEXT NOT NULL DEFAULT ''
);

-- +goose Down
-- Intentionally a no-op: 00001 is also recorded as applied on pre-goose
-- databases via CREATE TABLE IF NOT EXISTS, so dropping the table here could
-- destroy pre-existing restaurant data on rollback.
SELECT 1;
