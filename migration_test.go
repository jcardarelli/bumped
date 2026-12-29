package main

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

	"github.com/gin-gonic/gin"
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

	database, err := openDatabase(path)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	// Opening again must be a no-op (migrations are recorded and idempotent).
	again, err := openDatabase(path)
	require.NoError(t, err)
	again.Close()

	gin.SetMode(gin.TestMode)
	router, err := newRouter(database)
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

	restaurant, err := scanRestaurant(database.QueryRow("SELECT " + restaurantColumns + " FROM restaurants WHERE id = 1"))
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
	database, err := openDatabase(filepath.Join(t.TempDir(), "fresh.db"))
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	columns := restaurantColumnNames(t, database)
	for _, column := range []string{"id", "name", "stars", "address", "chef", "state", "website", "info", "hours", "staff", "photos", "menus"} {
		assert.True(t, columns[column], "missing column %s", column)
	}

	var versions int
	require.NoError(t, database.QueryRow("SELECT COUNT(*) FROM goose_db_version WHERE is_applied = 1 AND version_id > 0").Scan(&versions))
	assert.Equal(t, expectedMigrationCount(t), versions)
}

// expectedMigrationCount derives how many goose migrations should be recorded
// from the files on disk, so this test does not need a manual bump every time a
// migration is added. Embedded *.sql files and numbered *.go files (e.g.
// 00002_*.go, but not embed.go) each count as one migration. Go tests run with
// the package directory as the working directory.
func expectedMigrationCount(t *testing.T) int {
	t.Helper()

	sqlFiles, err := filepath.Glob(filepath.Join("migrations", "*.sql"))
	require.NoError(t, err)
	goFiles, err := filepath.Glob(filepath.Join("migrations", "*.go"))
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
		-- Row written before these columns existed, so they are NULL.
		INSERT INTO restaurants (name, stars, address, chef, state, website, info)
		VALUES ('Null Place', 0, '3 Null St', 'Null Chef', 'TX', 'https://null.example', 'Row with NULLs');
	`)
	require.NoError(t, err)
	require.NoError(t, existing.Close())

	database, err := openDatabase(path)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	restaurant, err := scanRestaurant(database.QueryRow("SELECT " + restaurantColumns + " FROM restaurants WHERE id = 1"))
	require.NoError(t, err)
	assert.Equal(t, "Current Place", restaurant.Name)
	assert.Equal(t, "10-6", restaurant.Hours)
	assert.Equal(t, []string{"Ada"}, restaurant.Staff)

	// Migration 00002 cannot tighten the nullable columns in place, but it
	// backfills NULLs to '' so rows read the same as on a fresh database.
	restaurant, err = scanRestaurant(database.QueryRow("SELECT " + restaurantColumns + " FROM restaurants WHERE id = 2"))
	require.NoError(t, err)
	assert.Equal(t, "Null Place", restaurant.Name)
	assert.Equal(t, "", restaurant.Hours)
	assert.Empty(t, restaurant.Staff)
	assert.Empty(t, restaurant.Photos)
	assert.Empty(t, restaurant.Menus)

	for _, column := range []string{"hours", "staff", "photos", "menus"} {
		var nulls int
		require.NoError(t, database.QueryRow("SELECT COUNT(*) FROM restaurants WHERE "+column+" IS NULL").Scan(&nulls))
		assert.Zero(t, nulls, "column %s still has NULLs", column)
	}
}

func TestRollbackDoesNotDropLegacyRestaurants(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rollback.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(legacyRestaurantsSchema)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	database, err := openDatabase(path)
	require.NoError(t, err)
	t.Cleanup(func() { database.Close() })

	provider, err := goose.NewProvider(goose.DialectSQLite3, database, os.DirFS("migrations"))
	require.NoError(t, err)
	_, err = provider.DownTo(context.Background(), 0)
	require.NoError(t, err)

	var count int
	require.NoError(t, database.QueryRow("SELECT COUNT(*) FROM restaurants WHERE name = 'Old Place'").Scan(&count))
	assert.Equal(t, 1, count)
}
