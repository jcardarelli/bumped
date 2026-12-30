package server

import (
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// legacyCollectedDataSchema mimics the post-#62 schema (00005) so a database
// can be seeded with the kind of duplicate rows retried agent ingestion
// produced before migration 00007 existed. store.Open then applies the full
// chain: 00005 skips (tables already present) and 00007 must collapse the
// duplicates before creating its unique indexes — creating them over live
// duplicates would fail the migration and brick startup.
const legacyCollectedDataSchema = `
	CREATE TABLE restaurant_photos (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		restaurant_id INTEGER NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
		url TEXT NOT NULL DEFAULT '',
		path TEXT NOT NULL DEFAULT '',
		caption TEXT NOT NULL DEFAULT '',
		source TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	CREATE TABLE restaurant_reviews (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		restaurant_id INTEGER NOT NULL REFERENCES restaurants(id) ON DELETE CASCADE,
		author TEXT NOT NULL,
		rating INTEGER NOT NULL DEFAULT 0,
		body TEXT NOT NULL,
		source_url TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL DEFAULT CURRENT_TIMESTAMP
	);
	INSERT INTO restaurant_photos (id, restaurant_id, url, caption) VALUES
		(1, 1, 'https://example.com/a.jpg', 'kept'),
		(2, 1, 'https://example.com/a.jpg', 'duplicate'),
		(3, 1, 'https://example.com/b.jpg', 'distinct');
	INSERT INTO restaurant_reviews (id, restaurant_id, author, rating, body, source_url) VALUES
		(1, 1, 'Casey', 3, 'kept', 'https://review.example/r/1'),
		(2, 1, 'Casey', 5, 'duplicate', 'https://review.example/r/1'),
		(3, 1, 'Sam', 4, 'different author', 'https://review.example/r/1');
`

func TestMigrationDedupesLegacyCollectedData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(legacyCollectedDataSchema)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	restaurantStore, err := store.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	photos, err := restaurantStore.ListPhotos(1)
	require.NoError(t, err)
	require.Len(t, photos, 2)
	photoIDs := []int{photos[0].ID, photos[1].ID}
	assert.Equal(t, []int{1, 3}, photoIDs, "lowest ID per (restaurant_id, url) survives")

	reviews, err := restaurantStore.ListReviews(1)
	require.NoError(t, err)
	require.Len(t, reviews, 2)
	assert.Equal(t, []int{1, 3}, []int{reviews[0].ID, reviews[1].ID}, "lowest ID per (restaurant_id, source_url, author) survives")
	assert.Equal(t, 3, reviews[0].Rating, "the surviving review keeps its own data")

	for _, index := range []string{"idx_restaurant_photos_url_unique", "idx_restaurant_reviews_source_unique"} {
		var name string
		err := restaurantStore.DB().QueryRow("SELECT name FROM sqlite_master WHERE type = 'index' AND name = ?", index).Scan(&name)
		require.NoError(t, err, "index %s must exist after migration", index)
	}

	// Reopening must not fail or re-apply already recorded migrations.
	again, err := store.Open(path)
	require.NoError(t, err)
	again.Close()
}
