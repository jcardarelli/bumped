-- +goose Up
-- Data collected about restaurants by agents and operators: photos,
-- reviews, and free-form metadata. These live in their own tables rather
-- than columns on restaurants because they are one-to-many (a restaurant
-- has many photos, reviews, and key/value pairs) and each item carries its
-- own provenance and timestamp.
--
-- The FOREIGN KEY clauses document the intended lifecycle; SQLite does not
-- enforce them unless the foreign_keys pragma is enabled, so internal/store
-- deletes child rows explicitly inside one transaction. Photo files on
-- disk (MEDIA_DIR) are removed by internal/store alongside the rows.
CREATE TABLE IF NOT EXISTS restaurant_photos (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	restaurant_id INTEGER NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
	url TEXT NOT NULL DEFAULT '',
	path TEXT NOT NULL DEFAULT '',
	caption TEXT NOT NULL DEFAULT '',
	source TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_restaurant_photos_restaurant ON restaurant_photos(restaurant_id);

CREATE TABLE IF NOT EXISTS restaurant_reviews (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	restaurant_id INTEGER NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
	author TEXT NOT NULL,
	rating INTEGER NOT NULL DEFAULT 0,
	body TEXT NOT NULL,
	source_url TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE INDEX IF NOT EXISTS idx_restaurant_reviews_restaurant ON restaurant_reviews(restaurant_id);

CREATE TABLE IF NOT EXISTS restaurant_metadata (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	restaurant_id INTEGER NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	value TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP,
	UNIQUE(restaurant_id, key)
);

-- +goose Down
DROP TABLE IF EXISTS restaurant_photos;
DROP TABLE IF EXISTS restaurant_reviews;
DROP TABLE IF EXISTS restaurant_metadata;