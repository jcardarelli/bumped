// Package store provides the shared SQLite persistence layer for Bumped
// restaurants. Both the HTTP server (apps/api/internal/server) and the command-line
// tool (apps/cli/cmd/bumped-cli) read and write through this package, so the schema,
// column layout, row decoding, and query logic live in exactly one place.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jcardarelli/bumped/libs/embed"
	"github.com/jcardarelli/bumped/libs/migrations"

	// Register the pure-Go SQLite driver.
	_ "modernc.org/sqlite"
)

// ErrNotFound signals that no restaurant matched the requested ID.
var ErrNotFound = errors.New("restaurant not found")

// Restaurant is a single Bumped listing. The JSON tags are part of the public
// contract for the HTTP API responses and the CLI's --json output; do not
// reorder or retag without checking both consumers.
type Restaurant struct {
	ID      int      `json:"id"`
	Name    string   `json:"name"`
	Stars   int      `json:"stars"`
	Address string   `json:"address"`
	State   string   `json:"state"`
	Hours   string   `json:"hours"`
	Chef    string   `json:"chef"`
	Staff   []string `json:"staff"`
	Photos  []string `json:"photos"`
	Website string   `json:"website"`
	Info    string   `json:"info"`
	Phone   string   `json:"phone"`
	Menus   []string `json:"menus"`
}

// RowScanner abstracts *sql.Row and *sql.Rows for ScanRestaurant.
type RowScanner interface {
	Scan(dest ...any) error
}

// Columns lists the restaurant columns in the order ScanRestaurant expects.
const Columns = "id, name, stars, address, chef, state, website, info, phone, hours, staff, photos, menus"

// ScanRestaurant decodes one restaurant row. The four detail columns
// (hours, staff, photos, menus) tolerate NULL values on legacy databases;
// list fields are JSON-encoded TEXT.
func ScanRestaurant(scanner RowScanner) (Restaurant, error) {
	var r Restaurant
	var hours, staff, photos, menus sql.NullString
	var phone sql.NullString
	err := scanner.Scan(&r.ID, &r.Name, &r.Stars, &r.Address, &r.Chef, &r.State, &r.Website, &r.Info, &phone, &hours, &staff, &photos, &menus)
	if err != nil {
		return r, err
	}
	r.Hours = hours.String
	r.Phone = phone.String
	// List fields always deserialize to a non-nil slice: the API contract
	// documents them as required arrays, so JSON consumers must never see
	// null where openapi.yaml promises [].
	if r.Staff, err = decodeListField(staff.String); err != nil {
		return r, err
	}
	if r.Photos, err = decodeListField(photos.String); err != nil {
		return r, err
	}
	if r.Menus, err = decodeListField(menus.String); err != nil {
		return r, err
	}
	return r, nil
}

// decodeListField decodes a JSON-encoded list column. Empty (and literal
// "null") storage yields an empty, non-nil slice.
func decodeListField(raw string) ([]string, error) {
	if raw == "" || raw == "null" {
		return []string{}, nil
	}
	var out []string
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return nil, err
	}
	if out == nil {
		out = []string{}
	}
	return out, nil
}

// EncodeListField encodes a list field for storage. Absent or empty lists are
// stored as an empty string to match the empty-string defaults in the schema,
// instead of json.Marshal's "null" for nil slices.
func EncodeListField(values []string) string {
	if len(values) == 0 {
		return ""
	}
	data, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return string(data)
}

// searchDoc builds the flattened text that migration 00003 indexes with
// FTS5. It joins the human-readable fields with spaces and flattens list
// fields to their items; website URLs are excluded because their tokens
// (https, com, file extensions) are search noise. The migration backfills
// pre-existing rows with an equivalent SQL expression.
func searchDoc(r Restaurant) string {
	fields := []string{r.Name, r.Chef, r.Address, r.State, r.Info, r.Hours}
	for _, list := range [][]string{r.Staff, r.Photos, r.Menus} {
		fields = append(fields, list...)
	}
	return strings.Join(fields, " ")
}

// Store wraps the SQLite database shared by the web server and the CLI.
type Store struct {
	db       *sql.DB
	embedder embed.Embedder // optional; see SetEmbedder and embed.go
	mediaDir string         // optional; see SetMediaDir and items.go
}

// Open opens the SQLite database at path and applies pending migrations.
// SQLite serializes writes; limiting connections avoids avoidable lock
// contention.
func Open(path string) (*Store, error) {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)

	if err := database.Ping(); err != nil {
		database.Close()
		return nil, err
	}

	if err := migrations.Up(database); err != nil {
		database.Close()
		return nil, err
	}
	return &Store{db: database}, nil
}

// Close releases the underlying database handle.
func (s *Store) Close() error {
	return s.db.Close()
}

// DB exposes the underlying connection for administrative operations that
// predate the Store API (migration assertions in tests, goose provider
// setup). Prefer the Store methods for restaurant data access.
func (s *Store) DB() *sql.DB {
	return s.db
}

// List returns restaurants ordered by ID. An empty state returns every
// restaurant; otherwise only rows matching state are returned.
func (s *Store) List(state string) ([]Restaurant, error) {
	query := "SELECT " + Columns + " FROM restaurants"
	var args []any
	if state != "" {
		query += " WHERE state = ?"
		args = append(args, state)
	}
	query += " ORDER BY id"

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	restaurants := make([]Restaurant, 0)
	for rows.Next() {
		restaurant, err := ScanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		restaurants = append(restaurants, restaurant)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return restaurants, nil
}

// Get loads one restaurant by ID, returning ErrNotFound when absent.
func (s *Store) Get(id int) (Restaurant, error) {
	restaurant, err := ScanRestaurant(s.db.QueryRow("SELECT "+Columns+" FROM restaurants WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Restaurant{}, ErrNotFound
	}
	return restaurant, err
}

// Create inserts a restaurant and returns it with its new ID assigned.
func (s *Store) Create(r Restaurant) (Restaurant, error) {
	result, err := s.db.Exec(
		`INSERT INTO restaurants (name, stars, address, chef, state, website, info, phone, hours, staff, photos, menus, search_text)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, r.Stars, r.Address, r.Chef, r.State, r.Website, r.Info, r.Phone, r.Hours, EncodeListField(r.Staff), EncodeListField(r.Photos), EncodeListField(r.Menus), searchDoc(r),
	)
	if err != nil {
		return Restaurant{}, err
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return Restaurant{}, err
	}
	r.ID = int(newID)
	s.enqueueEmbed(r)
	// Re-read through the scanner so callers (and the POST JSON response)
	// get the canonical row: list fields normalized to [], Hours default,
	// and any database-side defaults applied.
	return s.Get(r.ID)
}

// Patch holds the fields to change in an update; a nil pointer means "leave
// this field unchanged".
type Patch struct {
	Name    *string
	Stars   *int
	Address *string
	Chef    *string
	State   *string
	Website *string
	Info    *string
	Phone   *string
	Hours   *string
	Staff   *[]string
	Photos  *[]string
	Menus   *[]string
}

// IsEmpty reports whether the patch changes no fields.
func (p Patch) IsEmpty() bool {
	return p.Name == nil && p.Stars == nil && p.Address == nil && p.Chef == nil &&
		p.State == nil && p.Website == nil && p.Info == nil && p.Phone == nil && p.Hours == nil &&
		p.Staff == nil && p.Photos == nil && p.Menus == nil
}

// Update applies a partial patch to the restaurant and returns the full
// updated row. Values in the patch are written as-is; callers validate and
// normalize before building the patch. The read-modify-write runs in a single
// transaction, the UPDATE result is checked, and the row is reloaded before
// commit, so a concurrent delete cannot be silently ignored and callers always
// see the persisted state. Returns ErrNotFound when the ID does not exist.
func (s *Store) Update(id int, patch Patch) (Restaurant, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return Restaurant{}, err
	}
	defer tx.Rollback()

	current, err := ScanRestaurant(tx.QueryRow("SELECT "+Columns+" FROM restaurants WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return Restaurant{}, ErrNotFound
	}
	if err != nil {
		return Restaurant{}, err
	}
	if patch.Name != nil {
		current.Name = *patch.Name
	}
	if patch.Stars != nil {
		current.Stars = *patch.Stars
	}
	if patch.Address != nil {
		current.Address = *patch.Address
	}
	if patch.Chef != nil {
		current.Chef = *patch.Chef
	}
	if patch.State != nil {
		current.State = *patch.State
	}
	if patch.Website != nil {
		current.Website = *patch.Website
	}
	if patch.Info != nil {
		current.Info = *patch.Info
	}
	if patch.Phone != nil {
		current.Phone = *patch.Phone
	}
	if patch.Hours != nil {
		current.Hours = *patch.Hours
	}
	if patch.Staff != nil {
		current.Staff = *patch.Staff
	}
	if patch.Photos != nil {
		current.Photos = *patch.Photos
	}
	if patch.Menus != nil {
		current.Menus = *patch.Menus
	}

	result, err := tx.Exec(
		`UPDATE restaurants
		 SET name = ?, stars = ?, address = ?, chef = ?, state = ?, website = ?, info = ?, phone = ?, hours = ?, staff = ?, photos = ?, menus = ?, search_text = ?
		 WHERE id = ?`,
		current.Name, current.Stars, current.Address, current.Chef, current.State, current.Website, current.Info, current.Phone, current.Hours,
		EncodeListField(current.Staff), EncodeListField(current.Photos), EncodeListField(current.Menus), searchDoc(current), current.ID,
	)
	if err != nil {
		return Restaurant{}, err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return Restaurant{}, err
	}
	if rowsAffected == 0 {
		// The row disappeared between the read and the write above.
		return Restaurant{}, ErrNotFound
	}

	if err := tx.Commit(); err != nil {
		return Restaurant{}, err
	}
	s.enqueueEmbed(current)
	// Re-read through the scanner (like Create) so the response carries the
	// canonical row: list fields normalized to [] regardless of whether the
	// patch passed nil slices or explicit JSON nulls (both store as '').
	return s.Get(current.ID)
}

// Delete removes a restaurant by ID and all of its collected data (photos,
// reviews, metadata), returning ErrNotFound when nothing was deleted.
// SQLite does not enforce the tables' FOREIGN KEY clauses unless the
// foreign_keys pragma is enabled, so child rows are removed explicitly in
// one transaction; stored photo files are deleted afterwards, best-effort.
func (s *Store) Delete(id int) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var photoPaths []string
	rows, err := tx.Query("SELECT path FROM restaurant_photos WHERE restaurant_id = ? AND path <> ''", id)
	if err != nil {
		return err
	}
	for rows.Next() {
		var path string
		if err := rows.Scan(&path); err != nil {
			rows.Close()
			return err
		}
		photoPaths = append(photoPaths, path)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}

	// The table list is fixed package-private data, safe to interpolate.
	for _, table := range []string{"restaurant_photos", "restaurant_reviews", "restaurant_metadata"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE restaurant_id = ?", id); err != nil {
			return err
		}
	}

	result, err := tx.Exec("DELETE FROM restaurants WHERE id = ?", id)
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

	if err := tx.Commit(); err != nil {
		return err
	}
	for _, path := range photoPaths {
		s.removeMediaFile(path)
	}
	return nil
}

// Search returns up to limit restaurants whose indexed search document
// matches the query, best match first (BM25 ranking via the FTS5 index from
// migration 00003). Terms are combined with AND and matched literally, so
// user input can never inject FTS query syntax. When FTS5 recalls nothing
// (whole-token matching is strict), a substring fallback scans search_text
// with LIKE so partial terms such as "alp" still find "Alpi". An empty or
// whitespace-only query matches nothing. Limits below 1 are clamped to 1.
func (s *Store) Search(query string, limit int) ([]Restaurant, error) {
	match := buildMatchQuery(query)
	if match == "" {
		return make([]Restaurant, 0), nil
	}
	if limit < 1 {
		limit = 1
	}

	restaurants, err := s.ftsSearch(match, limit)
	if err != nil {
		return nil, err
	}
	if len(restaurants) > 0 {
		return restaurants, nil
	}
	return s.fuzzySearch(query, limit)
}

// ftsSearch runs the BM25-ranked FTS5 MATCH query built by buildMatchQuery.
func (s *Store) ftsSearch(match string, limit int) ([]Restaurant, error) {
	rows, err := s.db.Query(
		"SELECT "+Columns+
			" FROM restaurant_search"+
			" JOIN restaurants ON restaurants.id = restaurant_search.rowid"+
			" WHERE restaurant_search MATCH ?"+
			" ORDER BY bm25(restaurant_search)"+
			" LIMIT ?",
		match, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRestaurants(rows)
}

// fuzzySearch is the substring fallback for queries FTS5 could not match:
// every whitespace-separated term must appear (case-insensitively, LIKE is
// ASCII-case-insensitive) somewhere in search_text. Wildcard characters in
// user terms are escaped so "50%" searches for a literal percent sign.
// Rows whose name contains a term sort before the rest; ties break by ID.
//
// Cost note: every query FTS5 cannot match as whole tokens pays a full-table
// scan (one LIKE evaluation per row per term). That is fine at curated-list
// scale but means garbage queries no longer short-circuit to an instant empty
// result; bound query length at the edge if this ever matters.
func (s *Store) fuzzySearch(query string, limit int) ([]Restaurant, error) {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return make([]Restaurant, 0), nil
	}
	if limit < 1 {
		limit = 1
	}

	patterns := make([]string, 0, len(terms))
	for _, term := range terms {
		patterns = append(patterns, "%"+escapeLike(term)+"%")
	}

	where := make([]string, 0, len(terms))
	for range patterns {
		where = append(where, "search_text LIKE ? ESCAPE '\\'")
	}
	args := make([]any, 0, len(patterns)*2+1)
	for _, pattern := range patterns {
		args = append(args, pattern)
	}
	// Name-hit preference reuses the same per-term patterns.
	// The name-hit preference compares against the same escaped patterns,
	// so it needs the same ESCAPE clause as the WHERE terms — without it
	// SQLite treats the backslashes literally and %/_ as wildcards again.
	nameCases := make([]string, 0, len(terms))
	for range patterns {
		nameCases = append(nameCases, "name LIKE ? ESCAPE '\\'")
	}
	for _, pattern := range patterns {
		args = append(args, pattern)
	}
	args = append(args, limit)

	queryStr := "SELECT " + Columns +
		" FROM restaurants WHERE " + strings.Join(where, " AND ") +
		" ORDER BY CASE WHEN " + strings.Join(nameCases, " OR ") + " THEN 0 ELSE 1 END, id" +
		" LIMIT ?"
	rows, err := s.db.Query(queryStr, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	return scanRestaurants(rows)
}

// escapeLike escapes the LIKE metacharacters (%, _, and the escape itself)
// in a user-supplied term. The queries pair this with ESCAPE '\'.
func escapeLike(term string) string {
	term = strings.ReplaceAll(term, `\`, `\\`)
	term = strings.ReplaceAll(term, "%", `\%`)
	return strings.ReplaceAll(term, "_", `\_`)
}

// scanRestaurants drains a query result set into Restaurant values.
func scanRestaurants(rows *sql.Rows) ([]Restaurant, error) {
	restaurants := make([]Restaurant, 0)
	for rows.Next() {
		restaurant, err := ScanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		restaurants = append(restaurants, restaurant)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return restaurants, nil
}

// buildMatchQuery converts free-form user input into a safe FTS5 MATCH
// expression: whitespace-separated terms, each double-quoted (with inner
// quotes doubled) and joined with AND. Double-quoted strings are literals in
// FTS5, so operators like AND/OR/NEAR and column filters typed by a user are
// matched as plain text instead of being parsed. Returns "" when the query
// has no terms.
func buildMatchQuery(query string) string {
	terms := strings.Fields(query)
	if len(terms) == 0 {
		return ""
	}
	quoted := make([]string, len(terms))
	for i, term := range terms {
		quoted[i] = `"` + strings.ReplaceAll(term, `"`, `""`) + `"`
	}
	return strings.Join(quoted, " AND ")
}
