package store

import (
	"database/sql"
	"errors"
	"log"
	"os"
	"sort"

	"github.com/jcardarelli/bumped/libs/media"
)

// RestaurantPhoto is a single photo collected for a restaurant. URL points
// at the original source; Path is the generated file name of Bumped's own
// copy under the configured media directory (empty when no local copy has
// been stored yet, or when MEDIA_DIR is unset). JSON tags are part of the
// HTTP API contract.
type RestaurantPhoto struct {
	ID           int    `json:"id"`
	RestaurantID int    `json:"restaurant_id"`
	URL          string `json:"url"`
	Path         string `json:"path"`
	Caption      string `json:"caption"`
	Source       string `json:"source"`
	CreatedAt    string `json:"created_at"`
}

const photoColumns = "id, restaurant_id, url, path, caption, source, created_at"

// dbExecutor is implemented by both *sql.DB and *sql.Tx, letting the item
// queries run against the connection pool or inside a transaction (batch
// ingest) without duplicating SQL.
//
// The store opens SQLite with a single pooled connection (SetMaxOpenConns(1)
// in store.go), so code holding a transaction must route every read and
// write through the executor it was given: touching s.db while the tx is
// open would wait on the one connection the tx holds and self-deadlock.
type dbExecutor interface {
	Exec(query string, args ...any) (sql.Result, error)
	QueryRow(query string, args ...any) *sql.Row
}

func scanRestaurantPhoto(scanner RowScanner) (RestaurantPhoto, error) {
	var photo RestaurantPhoto
	err := scanner.Scan(&photo.ID, &photo.RestaurantID, &photo.URL, &photo.Path, &photo.Caption, &photo.Source, &photo.CreatedAt)
	return photo, err
}

// ListPhotos returns a restaurant's photos ordered by ID.
func (s *Store) ListPhotos(restaurantID int) ([]RestaurantPhoto, error) {
	rows, err := s.db.Query(
		"SELECT "+photoColumns+" FROM restaurant_photos WHERE restaurant_id = ? ORDER BY id",
		restaurantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	photos := make([]RestaurantPhoto, 0)
	for rows.Next() {
		photo, err := scanRestaurantPhoto(rows)
		if err != nil {
			return nil, err
		}
		photos = append(photos, photo)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return photos, nil
}

// GetPhoto loads one photo by ID, returning ErrNotFound when absent.
func (s *Store) GetPhoto(id int) (RestaurantPhoto, error) {
	photo, err := scanRestaurantPhoto(s.db.QueryRow(
		"SELECT "+photoColumns+" FROM restaurant_photos WHERE id = ?", id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantPhoto{}, ErrNotFound
	}
	return photo, err
}

// FindPhotoByURL loads a photo by its natural key (restaurant_id, url),
// returning ErrNotFound when absent.
func (s *Store) FindPhotoByURL(restaurantID int, url string) (RestaurantPhoto, error) {
	return findPhotoByURL(s.db, restaurantID, url)
}

// findPhotoByURL loads a photo by its natural key (restaurant_id, url).
func findPhotoByURL(db dbExecutor, restaurantID int, url string) (RestaurantPhoto, error) {
	photo, err := scanRestaurantPhoto(db.QueryRow(
		"SELECT "+photoColumns+" FROM restaurant_photos WHERE restaurant_id = ? AND url = ?",
		restaurantID, url,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantPhoto{}, ErrNotFound
	}
	return photo, err
}

// CreatePhoto inserts a photo row and reports whether it was newly created.
// Ingestion is idempotent per source URL: when a photo for the same
// (restaurant_id, url) already exists, the stored row keeps its populated
// fields, still-blank fields are filled from the incoming photo, and the
// existing row is returned with created=false — so a retried agent ingest
// converges instead of duplicating rows. The partial unique index on
// (restaurant_id, url) WHERE url <> ” enforces this at the database level.
// Photos without a URL have no natural key and always insert; uploading the
// same bytes twice therefore creates two rows by design.
func (s *Store) CreatePhoto(photo RestaurantPhoto) (RestaurantPhoto, bool, error) {
	return s.createPhoto(s.db, photo)
}

// createPhoto applies the idempotent insert against db, which may be the
// pool or an open transaction. Every read goes through db so transactional
// callers observe their own uncommitted writes.
func (s *Store) createPhoto(db dbExecutor, photo RestaurantPhoto) (RestaurantPhoto, bool, error) {
	query := `INSERT INTO restaurant_photos (restaurant_id, url, path, caption, source) VALUES (?, ?, ?, ?, ?)`
	args := []any{photo.RestaurantID, photo.URL, photo.Path, photo.Caption, photo.Source}
	// The gate mirrors the partial index predicate (url <> '') exactly, so
	// the ON CONFLICT clause engages for every row the index covers.
	if photo.URL != "" {
		query += "\nON CONFLICT(restaurant_id, url) WHERE url <> '' DO NOTHING"
	}
	result, err := db.Exec(query, args...)
	if err != nil {
		return RestaurantPhoto{}, false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return RestaurantPhoto{}, false, err
	}
	if affected == 0 {
		existing, err := findPhotoByURL(db, photo.RestaurantID, photo.URL)
		if err != nil {
			return RestaurantPhoto{}, false, err
		}
		merged := existing
		changed := false
		if merged.Path == "" && photo.Path != "" {
			merged.Path = photo.Path
			changed = true
		}
		if merged.Caption == "" && photo.Caption != "" {
			merged.Caption = photo.Caption
			changed = true
		}
		if merged.Source == "" && photo.Source != "" {
			merged.Source = photo.Source
			changed = true
		}
		if changed {
			if _, err := db.Exec(
				"UPDATE restaurant_photos SET path = ?, caption = ?, source = ? WHERE id = ?",
				merged.Path, merged.Caption, merged.Source, merged.ID,
			); err != nil {
				return RestaurantPhoto{}, false, err
			}
		}
		return merged, false, nil
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return RestaurantPhoto{}, false, err
	}
	stored, err := scanRestaurantPhoto(db.QueryRow(
		"SELECT "+photoColumns+" FROM restaurant_photos WHERE id = ?", newID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantPhoto{}, false, ErrNotFound
	}
	return stored, true, err
}

// SetPhotoPath records the generated filename of a photo's local copy. It
// is used by the best-effort background download started when a URL-only
// photo is created; a row deleted before the job lands yields ErrNotFound.
func (s *Store) SetPhotoPath(id int, relPath string) error {
	result, err := s.db.Exec("UPDATE restaurant_photos SET path = ? WHERE id = ?", relPath, id)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// DeletePhoto removes a photo row and, when a media directory is configured,
// its stored file. Returns ErrNotFound when nothing was deleted.
func (s *Store) DeletePhoto(id int) error {
	photo, err := s.GetPhoto(id)
	if err != nil {
		return err
	}
	result, err := s.db.Exec("DELETE FROM restaurant_photos WHERE id = ?", id)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	s.removeMediaFile(photo.Path)
	return nil
}

// RestaurantReview is a single review collected for a restaurant. Rating is
// an integer 0–5 (0 means unrated); SourceURL optionally attributes where
// the review was collected from. JSON tags are part of the API contract.
type RestaurantReview struct {
	ID           int    `json:"id"`
	RestaurantID int    `json:"restaurant_id"`
	Author       string `json:"author"`
	Rating       int    `json:"rating"`
	Body         string `json:"body"`
	SourceURL    string `json:"source_url"`
	CreatedAt    string `json:"created_at"`
}

const reviewColumns = "id, restaurant_id, author, rating, body, source_url, created_at"

func scanRestaurantReview(scanner RowScanner) (RestaurantReview, error) {
	var review RestaurantReview
	err := scanner.Scan(&review.ID, &review.RestaurantID, &review.Author, &review.Rating, &review.Body, &review.SourceURL, &review.CreatedAt)
	return review, err
}

// ListReviews returns a restaurant's reviews ordered by ID.
func (s *Store) ListReviews(restaurantID int) ([]RestaurantReview, error) {
	rows, err := s.db.Query(
		"SELECT "+reviewColumns+" FROM restaurant_reviews WHERE restaurant_id = ? ORDER BY id",
		restaurantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	reviews := make([]RestaurantReview, 0)
	for rows.Next() {
		review, err := scanRestaurantReview(rows)
		if err != nil {
			return nil, err
		}
		reviews = append(reviews, review)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return reviews, nil
}

// findReviewBySource loads a review by its natural key (restaurant_id,
// source_url, author).
func findReviewBySource(db dbExecutor, restaurantID int, sourceURL, author string) (RestaurantReview, error) {
	review, err := scanRestaurantReview(db.QueryRow(
		"SELECT "+reviewColumns+" FROM restaurant_reviews WHERE restaurant_id = ? AND source_url = ? AND author = ?",
		restaurantID, sourceURL, author,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantReview{}, ErrNotFound
	}
	return review, err
}

// CreateReview inserts a review row and reports whether it was newly
// created. Ingestion is idempotent per source: when a review for the same
// (restaurant_id, source_url, author) already exists, the stored row keeps
// its populated fields, still-unrated/unset fields are filled from the
// incoming review, and the existing row is returned with created=false.
// The partial unique index on (restaurant_id, source_url, author) WHERE
// source_url <> ” enforces this at the database level. Reviews without a
// source URL have no natural key and always insert.
func (s *Store) CreateReview(review RestaurantReview) (RestaurantReview, bool, error) {
	return s.createReview(s.db, review)
}

// createReview applies the idempotent insert against db, which may be the
// pool or an open transaction; see createPhoto for the shared pattern.
func (s *Store) createReview(db dbExecutor, review RestaurantReview) (RestaurantReview, bool, error) {
	query := `INSERT INTO restaurant_reviews (restaurant_id, author, rating, body, source_url) VALUES (?, ?, ?, ?, ?)`
	args := []any{review.RestaurantID, review.Author, review.Rating, review.Body, review.SourceURL}
	// Mirrors the partial index predicate (source_url <> ''), see createPhoto.
	if review.SourceURL != "" {
		query += "\nON CONFLICT(restaurant_id, source_url, author) WHERE source_url <> '' DO NOTHING"
	}
	result, err := db.Exec(query, args...)
	if err != nil {
		return RestaurantReview{}, false, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return RestaurantReview{}, false, err
	}
	if affected == 0 {
		existing, err := findReviewBySource(db, review.RestaurantID, review.SourceURL, review.Author)
		if err != nil {
			return RestaurantReview{}, false, err
		}
		merged := existing
		changed := false
		if merged.Rating == 0 && review.Rating != 0 {
			merged.Rating = review.Rating
			changed = true
		}
		if merged.Body == "" && review.Body != "" {
			merged.Body = review.Body
			changed = true
		}
		if changed {
			if _, err := db.Exec(
				"UPDATE restaurant_reviews SET rating = ?, body = ? WHERE id = ?",
				merged.Rating, merged.Body, merged.ID,
			); err != nil {
				return RestaurantReview{}, false, err
			}
		}
		return merged, false, nil
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return RestaurantReview{}, false, err
	}
	stored, err := scanRestaurantReview(db.QueryRow(
		"SELECT "+reviewColumns+" FROM restaurant_reviews WHERE id = ?", newID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantReview{}, false, ErrNotFound
	}
	return stored, true, err
}

// DeleteReview removes a review by ID, returning ErrNotFound when nothing
// was deleted.
func (s *Store) DeleteReview(id int) error {
	result, err := s.db.Exec("DELETE FROM restaurant_reviews WHERE id = ?", id)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// RestaurantMetadata is one free-form key/value pair collected for a
// restaurant. Keys are unique per restaurant; upserting an existing key
// replaces its value and advances UpdatedAt (CreatedAt keeps recording
// the first insert). Coverage and gaps read UpdatedAt for the metadata
// last-collected time, so refreshing existing keys counts as collecting
// again.
type RestaurantMetadata struct {
	ID           int    `json:"id"`
	RestaurantID int    `json:"restaurant_id"`
	Key          string `json:"key"`
	Value        string `json:"value"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

const metadataColumns = "id, restaurant_id, key, value, created_at, updated_at"

func scanRestaurantMetadata(scanner RowScanner) (RestaurantMetadata, error) {
	var metadata RestaurantMetadata
	err := scanner.Scan(&metadata.ID, &metadata.RestaurantID, &metadata.Key, &metadata.Value, &metadata.CreatedAt, &metadata.UpdatedAt)
	return metadata, err
}

// ListMetadata returns a restaurant's metadata ordered by ID.
func (s *Store) ListMetadata(restaurantID int) ([]RestaurantMetadata, error) {
	rows, err := s.db.Query(
		"SELECT "+metadataColumns+" FROM restaurant_metadata WHERE restaurant_id = ? ORDER BY id",
		restaurantID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	metadatas := make([]RestaurantMetadata, 0)
	for rows.Next() {
		metadata, err := scanRestaurantMetadata(rows)
		if err != nil {
			return nil, err
		}
		metadatas = append(metadatas, metadata)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return metadatas, nil
}

// UpsertMetadata inserts the key/value pair or replaces the value when the
// restaurant already has that key, returning the stored row. Replacing a
// value advances UpdatedAt to now while CreatedAt keeps the first-insert
// time, which is what lets coverage/gaps see the refresh as a collection.
// updated_at is set explicitly (rather than relying on a column default)
// because migration 00009 could only add it with a constant empty-string default.
func (s *Store) UpsertMetadata(restaurantID int, key, value string) (RestaurantMetadata, error) {
	return s.upsertMetadata(s.db, restaurantID, key, value)
}

func (s *Store) upsertMetadata(db dbExecutor, restaurantID int, key, value string) (RestaurantMetadata, error) {
	_, err := db.Exec(
		`INSERT INTO restaurant_metadata (restaurant_id, key, value, updated_at) VALUES (?, ?, ?, CURRENT_TIMESTAMP)
		 ON CONFLICT(restaurant_id, key) DO UPDATE SET value = excluded.value, updated_at = CURRENT_TIMESTAMP`,
		restaurantID, key, value,
	)
	if err != nil {
		return RestaurantMetadata{}, err
	}
	metadata, err := scanRestaurantMetadata(db.QueryRow(
		"SELECT "+metadataColumns+" FROM restaurant_metadata WHERE restaurant_id = ? AND key = ?",
		restaurantID, key,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantMetadata{}, ErrNotFound
	}
	return metadata, err
}

// DeleteMetadata removes a metadata row by ID, returning ErrNotFound when
// nothing was deleted.
func (s *Store) DeleteMetadata(id int) error {
	result, err := s.db.Exec("DELETE FROM restaurant_metadata WHERE id = ?", id)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// BundlePhoto, BundleReview, and CollectedDataBundle describe one
// ingestion bundle: a mix of photos (URL-only; file uploads go through the
// multipart endpoint), reviews, and metadata key/value pairs destined for a
// single restaurant.
type BundlePhoto struct {
	URL     string
	Caption string
	Source  string
}

type BundleReview struct {
	Author    string
	Rating    int
	Body      string
	SourceURL string
}

type CollectedDataBundle struct {
	Photos   []BundlePhoto
	Reviews  []BundleReview
	Metadata map[string]string
}

// IngestSummary reports what an ingestion bundle did, split into newly
// created rows and pre-existing rows the upsert converged onto.
type IngestSummary struct {
	PhotosCreated   int `json:"photos_created"`
	PhotosExisting  int `json:"photos_existing"`
	ReviewsCreated  int `json:"reviews_created"`
	ReviewsExisting int `json:"reviews_existing"`
	MetadataUpserts int `json:"metadata_upserted"`
}

// IngestCollectedData applies a whole bundle in a single transaction: either
// every item lands or none do, so a research pass never leaves a restaurant
// half-collected. Each item keeps its idempotent per-source semantics (see
// createPhoto/createReview/upsertMetadata), making retried bundles safe.
// Metadata keys are applied in sorted order for deterministic IDs. The
// returned URLs are the photos newly created without a stored copy yet —
// callers with a media directory can kick off best-effort background
// downloads after this method returns.
func (s *Store) IngestCollectedData(restaurantID int, bundle CollectedDataBundle) (IngestSummary, []string, error) {
	var summary IngestSummary
	var downloadURLs []string

	tx, err := s.db.Begin()
	if err != nil {
		return summary, nil, err
	}
	committed := false
	defer func() {
		if !committed {
			tx.Rollback()
		}
	}()

	for _, p := range bundle.Photos {
		_, created, err := s.createPhoto(tx, RestaurantPhoto{
			RestaurantID: restaurantID,
			URL:          p.URL,
			Caption:      p.Caption,
			Source:       p.Source,
		})
		if err != nil {
			return IngestSummary{}, nil, err
		}
		if created {
			summary.PhotosCreated++
			downloadURLs = append(downloadURLs, p.URL)
		} else {
			summary.PhotosExisting++
		}
	}

	for _, r := range bundle.Reviews {
		_, created, err := s.createReview(tx, RestaurantReview{
			RestaurantID: restaurantID,
			Author:       r.Author,
			Rating:       r.Rating,
			Body:         r.Body,
			SourceURL:    r.SourceURL,
		})
		if err != nil {
			return IngestSummary{}, nil, err
		}
		if created {
			summary.ReviewsCreated++
		} else {
			summary.ReviewsExisting++
		}
	}

	keys := make([]string, 0, len(bundle.Metadata))
	for key := range bundle.Metadata {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if _, err := s.upsertMetadata(tx, restaurantID, key, bundle.Metadata[key]); err != nil {
			return IngestSummary{}, nil, err
		}
		summary.MetadataUpserts++
	}

	if err := tx.Commit(); err != nil {
		return IngestSummary{}, nil, err
	}
	committed = true
	return summary, downloadURLs, nil
}

// ErrUnknownKind signals a collected-data kind other than photos,
// reviews, or metadata (see Gaps).
var ErrUnknownKind = errors.New("unknown collected-data kind")

// KindCoverage summarizes one collected-data kind for a restaurant: how
// many items exist and when the most recent one was collected. For
// metadata, a re-upsert counts as collecting again, so LastCollectedAt
// tracks the latest updated_at rather than created_at.
// LastCollectedAt is empty when the restaurant has no items of the kind.
type KindCoverage struct {
	Count           int    `json:"count"`
	LastCollectedAt string `json:"last_collected_at"`
}

// RestaurantCoverage is the collected-data coverage of one restaurant: a
// count and last-collected timestamp per kind. Orchestrating agents poll
// it to decide what a restaurant still needs without listing every item.
type RestaurantCoverage struct {
	RestaurantID int          `json:"restaurant_id"`
	Photos       KindCoverage `json:"photos"`
	Reviews      KindCoverage `json:"reviews"`
	Metadata     KindCoverage `json:"metadata"`
}

// RestaurantGap ranks one restaurant in a Gaps listing for a single kind:
// how many items of that kind it has and when the latest was collected
// (empty when it has none).
type RestaurantGap struct {
	RestaurantID    int    `json:"restaurant_id"`
	Name            string `json:"name"`
	Count           int    `json:"count"`
	LastCollectedAt string `json:"last_collected_at"`
}

// Coverage returns the per-kind counts and last-collected timestamps for
// one restaurant, returning ErrNotFound when the restaurant does not
// exist. Anchoring the query on the restaurants row makes existence and
// aggregation a single round-trip (no row comes back for an unknown ID);
// all three kinds are read in that one query so the snapshot is
// consistent. Metadata's last-collected time is MAX(updated_at): an
// upsert refreshes updated_at, so re-collecting existing keys counts.
func (s *Store) Coverage(restaurantID int) (RestaurantCoverage, error) {
	coverage := RestaurantCoverage{RestaurantID: restaurantID}
	err := s.db.QueryRow(`
		SELECT
			(SELECT COUNT(*) FROM restaurant_photos WHERE restaurant_id = r.id),
			(SELECT COALESCE(MAX(created_at), '') FROM restaurant_photos WHERE restaurant_id = r.id),
			(SELECT COUNT(*) FROM restaurant_reviews WHERE restaurant_id = r.id),
			(SELECT COALESCE(MAX(created_at), '') FROM restaurant_reviews WHERE restaurant_id = r.id),
			(SELECT COUNT(*) FROM restaurant_metadata WHERE restaurant_id = r.id),
			(SELECT COALESCE(MAX(updated_at), '') FROM restaurant_metadata WHERE restaurant_id = r.id)
		FROM restaurants r WHERE r.id = ?
	`, restaurantID).Scan(
		&coverage.Photos.Count, &coverage.Photos.LastCollectedAt,
		&coverage.Reviews.Count, &coverage.Reviews.LastCollectedAt,
		&coverage.Metadata.Count, &coverage.Metadata.LastCollectedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantCoverage{}, ErrNotFound
	}
	if err != nil {
		return RestaurantCoverage{}, err
	}
	return coverage, nil
}

// Gaps ranks every restaurant by how little collected data of kind
// ("photos", "reviews", or "metadata") it has, emptiest first: fewest
// items, then stalest last-collected (never-collected first), then
// restaurant ID for a deterministic order. It is the work queue for
// collection agents: poll it, take the first restaurant, fill its gap.
// At most limit rows are returned; limits below 1 are clamped to 1. An
// unknown kind returns ErrUnknownKind. For metadata the last-collected
// time is MAX(updated_at), so re-upserting existing keys counts as
// collecting again and rotates the restaurant down the ranking.
func (s *Store) Gaps(kind string, limit int) ([]RestaurantGap, error) {
	var table, collectedAt string
	switch kind {
	case "photos":
		table, collectedAt = "restaurant_photos", "created_at"
	case "reviews":
		table, collectedAt = "restaurant_reviews", "created_at"
	case "metadata":
		table, collectedAt = "restaurant_metadata", "updated_at"
	default:
		return nil, ErrUnknownKind
	}
	if limit < 1 {
		limit = 1
	}
	// The table and timestamp column come from the fixed switch above,
	// never from caller input, so interpolating them is safe; every value
	// stays a parameter.
	rows, err := s.db.Query(`
		SELECT r.id, r.name, COUNT(t.id), COALESCE(MAX(t.`+collectedAt+`), '')
		FROM restaurants r
		LEFT JOIN `+table+` t ON t.restaurant_id = r.id
		GROUP BY r.id, r.name
		ORDER BY COUNT(t.id) ASC, COALESCE(MAX(t.`+collectedAt+`), '') ASC, r.id ASC
		LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	gaps := make([]RestaurantGap, 0)
	for rows.Next() {
		var gap RestaurantGap
		if err := rows.Scan(&gap.RestaurantID, &gap.Name, &gap.Count, &gap.LastCollectedAt); err != nil {
			return nil, err
		}
		gaps = append(gaps, gap)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return gaps, nil
}

// SetMediaDir configures the directory that stores uploaded and downloaded
// photo files. Passing an empty string disables local photo storage: photo
// rows keep their source URLs and are served by redirect. Configure once at
// startup, before serving traffic.
func (s *Store) SetMediaDir(dir string) {
	s.mediaDir = dir
}

// MediaDir returns the configured media directory ("" when disabled).
func (s *Store) MediaDir() string {
	return s.mediaDir
}

// DeleteMediaFile removes a stored media file, best-effort (failures are
// logged). Used when a caller has determined a file is referenced by no row
// — for example a multipart upload whose photo URL converged onto an
// existing row during idempotent ingestion.
func (s *Store) DeleteMediaFile(relPath string) {
	s.removeMediaFile(relPath)
}

// removeMediaFile deletes a stored photo file, best-effort. Callers run it
// only after the database row is gone, so a failure here can never leave a
// dangling reference — just an orphaned file.
func (s *Store) removeMediaFile(relPath string) {
	if relPath == "" || s.mediaDir == "" {
		return
	}
	full, err := media.FullPath(s.mediaDir, relPath)
	if err != nil {
		log.Printf("Error resolving media path %q: %v", relPath, err)
		return
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("Error removing media file %s: %v", full, err)
	}
}
