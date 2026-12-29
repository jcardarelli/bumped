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
	hours TEXT,
	staff TEXT,
	photos TEXT,
	menus TEXT
);

-- +goose Down
DROP TABLE IF EXISTS restaurants;
