package migrations

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(upBackfillLegacyPhotos, downBackfillLegacyPhotos)
}

// upBackfillLegacyPhotos copies the URLs from the legacy restaurants.photos
// JSON list column into restaurant_photos so every consumer sees a single
// photo system. The legacy column keeps working — it is still part of the
// Restaurant API contract — but the detail page now renders the typed rows.
// The migration runs exactly once per database; databases whose schema
// predates the photos column simply have nothing to backfill.
func upBackfillLegacyPhotos(ctx context.Context, tx *sql.Tx) error {
	columns, err := tableColumnNames(ctx, tx, "restaurants")
	if err != nil {
		return err
	}
	if !columns["photos"] {
		return nil
	}

	rows, err := tx.QueryContext(ctx, "SELECT id, photos FROM restaurants WHERE photos IS NOT NULL AND photos <> ''")
	if err != nil {
		return err
	}

	type legacyRow struct {
		id     int
		photos string
	}
	var legacy []legacyRow
	for rows.Next() {
		var row legacyRow
		if err := rows.Scan(&row.id, &row.photos); err != nil {
			rows.Close()
			return err
		}
		legacy = append(legacy, row)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, row := range legacy {
		var urls []string
		if err := json.Unmarshal([]byte(row.photos), &urls); err != nil {
			return fmt.Errorf("restaurant %d has invalid legacy photos JSON: %w", row.id, err)
		}
		for _, u := range urls {
			if u == "" {
				continue
			}
			if _, err := tx.ExecContext(ctx,
				"INSERT INTO restaurant_photos (restaurant_id, url, source) VALUES (?, ?, 'legacy')",
				row.id, u,
			); err != nil {
				return err
			}
		}
	}
	return nil
}

// downBackfillLegacyPhotos is a no-op to avoid destroying row data; the
// tables themselves are dropped by 00005's Down, matching the precedent of
// 00002.
func downBackfillLegacyPhotos(context.Context, *sql.Tx) error {
	return nil
}

// tableColumnNames returns the column names of table as a set.
func tableColumnNames(ctx context.Context, tx *sql.Tx, table string) (map[string]bool, error) {
	rows, err := tx.QueryContext(ctx, "PRAGMA table_info("+table+")")
	if err != nil {
		return nil, err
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
			return nil, err
		}
		columns[name] = true
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}
	return columns, nil
}
