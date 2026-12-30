package migrations

import (
	"context"
	"database/sql"
	"log"
	"os"

	"github.com/jcardarelli/bumped/internal/media"
	"github.com/pressly/goose/v3"
)

func init() {
	goose.AddMigrationContext(upDedupeCollectedItems, downDedupeCollectedItems)
}

// upDedupeCollectedItems makes agent ingestion idempotent. Photos with a
// source URL are deduplicated on (restaurant_id, url) and reviews with a
// source URL on (restaurant_id, source_url, author); partial unique
// indexes then reject duplicates at the database level, so retried
// collection runs converge instead of piling up copies. Rows without a
// source URL have no natural key (byte uploads get generated file names)
// and intentionally stay insertable more than once.
//
// Legacy databases may already contain duplicates from before this
// migration; both tables are collapsed to the lowest row ID per natural
// key before their indexes are created — otherwise index creation itself
// would fail on the duplicates and brick startup. Deleted photo rows take
// their stored media files along when MEDIA_DIR is configured, but only
// after the transaction's statements have all succeeded: deleting files
// mid-transaction could strand rows whose bytes were already unlinked if
// a later statement rolled back. File removal is best-effort throughout:
// a failure only orphans a file, it never blocks the migration.
func upDedupeCollectedItems(ctx context.Context, tx *sql.Tx) error {
	photoPaths, err := dedupePhotos(ctx, tx)
	if err != nil {
		return err
	}
	if err := dedupeReviews(ctx, tx); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_restaurant_photos_url_unique ON restaurant_photos(restaurant_id, url) WHERE url <> ''",
	); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		"CREATE UNIQUE INDEX IF NOT EXISTS idx_restaurant_reviews_source_unique ON restaurant_reviews(restaurant_id, source_url, author) WHERE source_url <> ''",
	); err != nil {
		return err
	}
	for _, relPath := range photoPaths {
		removeStoredFile(relPath)
	}
	return nil
}

// dedupePhotos keeps the lowest-ID row per (restaurant_id, url) and returns
// the stored media paths of the removed rows for the caller to unlink once
// the transaction is safely past its failure points.
func dedupePhotos(ctx context.Context, tx *sql.Tx) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT p.id, p.path
		FROM restaurant_photos p
		JOIN (
			SELECT restaurant_id, url, MIN(id) AS keep_id
			FROM restaurant_photos
			WHERE url <> ''
			GROUP BY restaurant_id, url
			HAVING COUNT(*) > 1
		) d ON d.restaurant_id = p.restaurant_id AND d.url = p.url AND p.id > d.keep_id
		WHERE p.url <> ''`)
	if err != nil {
		return nil, err
	}

	type dup struct {
		id   int
		path string
	}
	var dups []dup
	for rows.Next() {
		var d dup
		if err := rows.Scan(&d.id, &d.path); err != nil {
			rows.Close()
			return nil, err
		}
		dups = append(dups, d)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	if err := rows.Close(); err != nil {
		return nil, err
	}

	removed := make([]string, 0, len(dups))
	for _, d := range dups {
		if _, err := tx.ExecContext(ctx, "DELETE FROM restaurant_photos WHERE id = ?", d.id); err != nil {
			return nil, err
		}
		removed = append(removed, d.path)
	}
	return removed, nil
}

// dedupeReviews keeps the lowest-ID row per (restaurant_id, source_url,
// author) and deletes the rest. Reviews carry no files.
func dedupeReviews(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `
		SELECT r.id
		FROM restaurant_reviews r
		JOIN (
			SELECT restaurant_id, source_url, author, MIN(id) AS keep_id
			FROM restaurant_reviews
			WHERE source_url <> ''
			GROUP BY restaurant_id, source_url, author
			HAVING COUNT(*) > 1
		) d ON d.restaurant_id = r.restaurant_id AND d.source_url = r.source_url AND d.author = r.author AND r.id > d.keep_id
		WHERE r.source_url <> ''`)
	if err != nil {
		return err
	}

	var ids []int
	for rows.Next() {
		var id int
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	for _, id := range ids {
		if _, err := tx.ExecContext(ctx, "DELETE FROM restaurant_reviews WHERE id = ?", id); err != nil {
			return err
		}
	}
	return nil
}

// removeStoredFile deletes a photo file under MEDIA_DIR, best-effort. The
// migration is the only caller: failures are logged, never fatal, because
// the database row is already gone and an orphaned file is harmless.
func removeStoredFile(relPath string) {
	dir := os.Getenv("MEDIA_DIR")
	if relPath == "" || dir == "" {
		return
	}
	full, err := media.FullPath(dir, relPath)
	if err != nil {
		log.Printf("migration: skipping media file %q: %v", relPath, err)
		return
	}
	if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
		log.Printf("migration: removing media file %s: %v", full, err)
	}
}

// downDedupeCollectedItems drops the uniqueness indexes. Duplicates removed
// by Up cannot be restored, matching the data-losing precedent of 00002.
func downDedupeCollectedItems(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS idx_restaurant_photos_url_unique"); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "DROP INDEX IF EXISTS idx_restaurant_reviews_source_unique"); err != nil {
		return err
	}
	return nil
}
