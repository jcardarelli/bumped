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

// restaurantDetailColumns are the columns added after the initial schema. The
// list is a hardcoded constant, which is what makes it safe to interpolate into
// SQL below; do not populate it from external input.
var restaurantDetailColumns = []string{"hours", "staff", "photos", "menus"}

// upEnsureRestaurantDetailColumns adds columns that were introduced after the
// initial schema. Migration 00001 uses CREATE TABLE IF NOT EXISTS, so databases
// created before these columns existed keep the old schema until they are added
// here.
//
// Databases created by pre-goose builds already have these columns as nullable
// TEXT without a default. SQLite cannot change a column's constraints in place,
// so for those databases the columns stay nullable; we backfill NULLs to the
// empty string so the data matches the NOT NULL DEFAULT definition used by
// fresh databases.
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

		// Columns that predate this migration may hold NULL; normalise them so
		// every row looks the same regardless of which schema path it came from.
		query := fmt.Sprintf("UPDATE restaurants SET %s = '' WHERE %s IS NULL", column, column)
		if _, err := tx.ExecContext(ctx, query); err != nil {
			return err
		}
	}
	return nil
}

// downEnsureRestaurantDetailColumns is intentionally a no-op: dropping these
// columns would destroy data, and forward-only migrations are sufficient here.
func downEnsureRestaurantDetailColumns(context.Context, *sql.Tx) error {
	return nil
}
