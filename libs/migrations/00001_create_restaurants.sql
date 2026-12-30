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
-- No-op: goose still records 00001 as applied on pre-goose databases, and
-- dropping restaurants on rollback would destroy their pre-existing data.
