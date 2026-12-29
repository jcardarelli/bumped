package migrations

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(upEnsureRestaurantDetailColumns, downEnsureRestaurantDetailColumns)
}

// restaurantDetailColumns are the detail columns missing from the original
// eight-column schema. This fixed package-private list is safe to interpolate.
var restaurantDetailColumns = []string{"hours", "staff", "photos", "menus"}

// upEnsureRestaurantDetailColumns adds detail columns missing from older
// databases (00001's CREATE TABLE IF NOT EXISTS cannot alter existing tables).
// Pre-existing nullable columns stay nullable because SQLite cannot tighten
// constraints in place; their existing NULLs are backfilled to the empty string.
func upEnsureRestaurantDetailColumns(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info(restaurants)")
	if err != nil {
		return err
	}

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
		if err := rows.Scan(&cid, &name, &columnTyp, &notNull, &dfltValue, &pk); err != nil {
			rows.Close()
			return err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, column := range restaurantDetailColumns {
		if !columns[column] {
			query := fmt.Sprintf("ALTER TABLE restaurants ADD COLUMN %s TEXT NOT NULL DEFAULT ''", column)
			if _, err := tx.ExecContext(ctx, query); err != nil {
				return err
			}
		}

		query := fmt.Sprintf("UPDATE restaurants SET %s = '' WHERE %s IS NULL", column, column)
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

// downEnsureRestaurantDetailColumns is a no-op to avoid dropping column data.
func downEnsureRestaurantDetailColumns(context.Context, *sql.Tx) error {
	return nil
}
