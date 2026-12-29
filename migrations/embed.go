package migrations

import (
	"context"
	"database/sql"
	"embed"

	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var sqlFiles embed.FS

// Up applies all pending migrations against db using an isolated goose
// provider rather than package-level base FS and dialect state.
func Up(db *sql.DB) error {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, sqlFiles)
	if err != nil {
		return err
	}
	_, err = provider.Up(context.Background())
	return err
}
