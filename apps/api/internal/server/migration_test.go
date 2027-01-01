package server

import (
	"context"
	"database/sql"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/jcardarelli/bumped/libs/store"
	"github.com/pressly/goose/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const legacyRestaurantsSchema = `
	CREATE TABLE restaurants (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		name TEXT NOT NULL,
		stars INTEGER NOT NULL,
		address TEXT NOT NULL,
		chef TEXT NOT NULL,
		state TEXT NOT NULL,
		website TEXT NOT NULL,
		info TEXT NOT NULL
	);
	INSERT INTO restaurants (name, stars, address, chef, state, website, info)
	VALUES ('Old Place', 1, '1 Old St', 'Old Chef', 'IL', 'https://old.example', 'Legacy row');
`

func TestOpenDatabaseMigratesLegacySchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(legacyRestaurantsSchema)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	restaurantStore, err := store.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	// Reopening must not fail or re-apply already recorded migrations.
	again, err := store.Open(path)
	require.NoError(t, err)
	again.Close()

	router, err := NewRouter(restaurantStore)
	require.NoError(t, err)

	writer := performRequest(router, http.MethodGet, "/api/v1/restaurant/1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), "Old Place")

	form := url.Values{
		"hours":  {"9am-5pm"},
		"staff":  {"Alice", "Bob"},
		"photos": {"a.jpg"},
		"menus":  {"dinner.pdf"},
	}
	writer = performRequest(router, http.MethodPatch, "/api/v1/restaurant/update/1", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusOK)

	restaurant, err := restaurantStore.Get(1)
	require.NoError(t, err)
	assert.Equal(t, "9am-5pm", restaurant.Hours)
	assert.Equal(t, []string{"Alice", "Bob"}, restaurant.Staff)
	assert.Equal(t, []string{"a.jpg"}, restaurant.Photos)
	assert.Equal(t, []string{"dinner.pdf"}, restaurant.Menus)
}

func restaurantColumnNames(t *testing.T, database *sql.DB) map[string]bool {
	t.Helper()
	rows, err := database.Query("PRAGMA table_info(restaurants)")
	require.NoError(t, err)
	defer rows.Close()

	columns := make(map[string]bool)
	for rows.Next() {
		var (
			cid       int
			name      string
			columnTyp string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		require.NoError(t, rows.Scan(&cid, &name, &columnTyp, &notNull, &dfltValue, &pk))
		columns[name] = true
	}
	require.NoError(t, rows.Err())
	return columns
}

func TestFreshDatabaseHasAllColumnsAndMigrationHistory(t *testing.T) {
	restaurantStore, err := store.Open(filepath.Join(t.TempDir(), "fresh.db"))
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	columns := restaurantColumnNames(t, restaurantStore.DB())
	for _, column := range []string{"id", "name", "stars", "address", "chef", "state", "website", "info", "phone", "hours", "staff", "photos", "menus", "search_text", "embedding", "embedding_model"} {
		assert.True(t, columns[column], "missing column %s", column)
	}

	var versions int
	require.NoError(t, restaurantStore.DB().QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE is_applied = 1 AND version_id > 0").Scan(&versions))
	assert.Equal(t, expectedMigrationCount(t), versions)
}

// migrationsDir locates the repository-level goose migrations from this package.
var migrationsDir = filepath.Join("..", "..", "..", "..", "libs", "migrations")

// expectedMigrationCount counts *.sql and numeric-prefixed *.go files in
// migrations/ so adding a migration does not require editing this test.
func expectedMigrationCount(t *testing.T) int {
	t.Helper()

	sqlFiles, err := filepath.Glob(filepath.Join(migrationsDir, "*.sql"))
	require.NoError(t, err)
	goFiles, err := filepath.Glob(filepath.Join(migrationsDir, "*.go"))
	require.NoError(t, err)

	numberedGoFiles := 0
	for _, file := range goFiles {
		name := filepath.Base(file)
		if underscore := strings.IndexByte(name, '_'); underscore > 0 {
			if _, err := strconv.Atoi(name[:underscore]); err == nil {
				numberedGoFiles++
			}
		}
	}
	return len(sqlFiles) + numberedGoFiles
}

func TestOpenDatabaseMigratesCurrentSchemaWithoutMigrationHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "current.db")

	existing, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = existing.Exec(`
		CREATE TABLE restaurants (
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
		INSERT INTO restaurants (name, stars, address, chef, state, website, info, hours, staff, photos, menus)
		VALUES ('Current Place', 2, '2 New St', 'New Chef', 'NY', 'https://new.example', 'Current row', '10-6', '["Ada"]', '[]', '[]');
		-- Omitted nullable columns are inserted as NULL.
		INSERT INTO restaurants (name, stars, address, chef, state, website, info)
		VALUES ('Null Place', 0, '3 Null St', 'Null Chef', 'TX', 'https://null.example', 'Row with NULLs');
	`)
	require.NoError(t, err)
	require.NoError(t, existing.Close())

	restaurantStore, err := store.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	restaurant, err := restaurantStore.Get(1)
	require.NoError(t, err)
	assert.Equal(t, "Current Place", restaurant.Name)
	assert.Equal(t, "10-6", restaurant.Hours)
	assert.Equal(t, []string{"Ada"}, restaurant.Staff)

	restaurant, err = restaurantStore.Get(2)
	require.NoError(t, err)
	assert.Equal(t, "Null Place", restaurant.Name)
	assert.Equal(t, "", restaurant.Hours)
	assert.Empty(t, restaurant.Staff)
	assert.Empty(t, restaurant.Photos)
	assert.Empty(t, restaurant.Menus)

	for _, column := range []string{"hours", "staff", "photos", "menus"} {
		var nulls int
		require.NoError(t, restaurantStore.DB().QueryRow("SELECT COUNT(*) FROM restaurants WHERE "+column+" IS NULL").Scan(&nulls))
		assert.Zero(t, nulls, "column %s still has NULLs", column)
	}
}

func TestLegacyPhotosBackfilledIntoPhotoTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy-photos.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(`
		CREATE TABLE restaurants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			stars INTEGER NOT NULL,
			address TEXT NOT NULL,
			chef TEXT NOT NULL,
			state TEXT NOT NULL,
			website TEXT NOT NULL,
			info TEXT NOT NULL,
			photos TEXT NOT NULL DEFAULT ''
		);
		INSERT INTO restaurants (name, stars, address, chef, state, website, info, photos)
		VALUES ('Old Place', 1, '1 Old St', 'Old Chef', 'IL', 'https://old.example', 'Legacy row', '["https://old.example/1.jpg","https://old.example/2.jpg"]');
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	restaurantStore, err := store.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	photos, err := restaurantStore.ListPhotos(1)
	require.NoError(t, err)
	require.Len(t, photos, 2)
	assert.Equal(t, "https://old.example/1.jpg", photos[0].URL)
	assert.Equal(t, "https://old.example/2.jpg", photos[1].URL)
	assert.Equal(t, "legacy", photos[0].Source)
	assert.Empty(t, photos[0].Path)
}

func TestRollbackDoesNotDropLegacyRestaurants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(legacyRestaurantsSchema)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	restaurantStore, err := store.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { restaurantStore.Close() })

	provider, err := goose.NewProvider(goose.DialectSQLite3, restaurantStore.DB(), os.DirFS(migrationsDir))
	require.NoError(t, err)
	_, err = provider.DownTo(context.Background(), 0)
	require.NoError(t, err)

	var count int
	require.NoError(t, restaurantStore.DB().QueryRow("SELECT COUNT(*) FROM restaurants WHERE name = 'Old Place'").Scan(&count))
	assert.Equal(t, 1, count)
}
