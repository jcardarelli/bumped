package store

import (
	"database/sql"
	"errors"
	"log"
	"os"

	"github.com/jcardarelli/bumped/internal/media"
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

// CreatePhoto inserts a photo row and returns it with its new ID and the
// database-assigned creation timestamp.
func (s *Store) CreatePhoto(photo RestaurantPhoto) (RestaurantPhoto, error) {
	result, err := s.db.Exec(
		`INSERT INTO restaurant_photos (restaurant_id, url, path, caption, source) VALUES (?, ?, ?, ?, ?)`,
		photo.RestaurantID, photo.URL, photo.Path, photo.Caption, photo.Source,
	)
	if err != nil {
		return RestaurantPhoto{}, err
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return RestaurantPhoto{}, err
	}
	return s.GetPhoto(int(newID))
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

// CreateReview inserts a review row and returns it with its new ID.
func (s *Store) CreateReview(review RestaurantReview) (RestaurantReview, error) {
	result, err := s.db.Exec(
		`INSERT INTO restaurant_reviews (restaurant_id, author, rating, body, source_url) VALUES (?, ?, ?, ?, ?)`,
		review.RestaurantID, review.Author, review.Rating, review.Body, review.SourceURL,
	)
	if err != nil {
		return RestaurantReview{}, err
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return RestaurantReview{}, err
	}
	stored, err := scanRestaurantReview(s.db.QueryRow(
		"SELECT "+reviewColumns+" FROM restaurant_reviews WHERE id = ?", newID,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return RestaurantReview{}, ErrNotFound
	}
	return stored, err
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
// replaces its value.
type RestaurantMetadata struct {
	ID           int    `json:"id"`
	RestaurantID int    `json:"restaurant_id"`
	Key          string `json:"key"`
	Value        string `json:"value"`
	CreatedAt    string `json:"created_at"`
}

const metadataColumns = "id, restaurant_id, key, value, created_at"

func scanRestaurantMetadata(scanner RowScanner) (RestaurantMetadata, error) {
	var metadata RestaurantMetadata
	err := scanner.Scan(&metadata.ID, &metadata.RestaurantID, &metadata.Key, &metadata.Value, &metadata.CreatedAt)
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
// restaurant already has that key, returning the stored row.
func (s *Store) UpsertMetadata(restaurantID int, key, value string) (RestaurantMetadata, error) {
	_, err := s.db.Exec(
		`INSERT INTO restaurant_metadata (restaurant_id, key, value) VALUES (?, ?, ?)
		 ON CONFLICT(restaurant_id, key) DO UPDATE SET value = excluded.value`,
		restaurantID, key, value,
	)
	if err != nil {
		return RestaurantMetadata{}, err
	}
	metadata, err := scanRestaurantMetadata(s.db.QueryRow(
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
