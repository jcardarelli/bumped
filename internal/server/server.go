package server

import (
	"database/sql"

	"github.com/jcardarelli/fancy-api/migrations"

	// Register the pure-Go SQLite driver.
	_ "modernc.org/sqlite"
)

// OpenDatabase opens the SQLite database at path and applies pending migrations.
func OpenDatabase(path string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// SQLite serializes writes; limiting connections avoids avoidable lock contention.
	database.SetMaxOpenConns(1)

	if err := database.Ping(); err != nil {
		database.Close()
		return nil, err
	}

	if err := migrations.Up(database); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}
