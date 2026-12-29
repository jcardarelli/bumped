package main

import (
	"database/sql"
	"net/http"
	"net/url"
	"path/filepath"
	"testing"

	"github.com/gin-gonic/gin"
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
}
