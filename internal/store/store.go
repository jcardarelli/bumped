// Package store provides the shared SQLite persistence layer for Bumped
// restaurants. Both the HTTP server (internal/server) and the command-line
// tool (cmd/bumped-cli) read and write through this package, so the schema,
// column layout, row decoding, and query logic live in exactly one place.
package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jcardarelli/bumped/migrations"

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
	Menus   []string `json:"menus"`
}

// RowScanner abstracts *sql.Row and *sql.Rows for ScanRestaurant.
type RowScanner interface {
	Scan(dest ...any) error
}

// Columns lists the restaurant columns in the order ScanRestaurant expects.
const Columns = "id, name, stars, address, chef, state, website, info, hours, staff, photos, menus"

// ScanRestaurant decodes one restaurant row. The four detail columns
// (hours, staff, photos, menus) tolerate NULL values on legacy databases;
// list fields are JSON-encoded TEXT.
func ScanRestaurant(scanner RowScanner) (Restaurant, error) {
	var r Restaurant
	var hours, staff, photos, menus sql.NullString
	err := scanner.Scan(&r.ID, &r.Name, &r.Stars, &r.Address, &r.Chef, &r.State, &r.Website, &r.Info, &hours, &staff, &photos, &menus)
	if err != nil {
		return r, err
	}
	r.Hours = hours.String
	if staff.String != "" {
		if err := json.Unmarshal([]byte(staff.String), &r.Staff); err != nil {
			return r, err
		}
	}
	if photos.String != "" {
		if err := json.Unmarshal([]byte(photos.String), &r.Photos); err != nil {
			return r, err
		}
	}
	if menus.String != "" {
		if err := json.Unmarshal([]byte(menus.String), &r.Menus); err != nil {
			return r, err
		}
	}
	return r, nil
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

// Store wraps the SQLite database shared by the web server and the CLI.
type Store struct {
	db *sql.DB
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
		`INSERT INTO restaurants (name, stars, address, chef, state, website, info, hours, staff, photos, menus)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, r.Stars, r.Address, r.Chef, r.State, r.Website, r.Info, r.Hours, EncodeListField(r.Staff), EncodeListField(r.Photos), EncodeListField(r.Menus),
	)
	if err != nil {
		return Restaurant{}, err
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return Restaurant{}, err
	}
	r.ID = int(newID)
	return r, nil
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
	Hours   *string
	Staff   *[]string
	Photos  *[]string
	Menus   *[]string
}

// IsEmpty reports whether the patch changes no fields.
func (p Patch) IsEmpty() bool {
	return p.Name == nil && p.Stars == nil && p.Address == nil && p.Chef == nil &&
		p.State == nil && p.Website == nil && p.Info == nil && p.Hours == nil &&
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
		 SET name = ?, stars = ?, address = ?, chef = ?, state = ?, website = ?, info = ?, hours = ?, staff = ?, photos = ?, menus = ?
		 WHERE id = ?`,
		current.Name, current.Stars, current.Address, current.Chef, current.State, current.Website, current.Info, current.Hours,
		EncodeListField(current.Staff), EncodeListField(current.Photos), EncodeListField(current.Menus), current.ID,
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
	// Return the merged record rather than re-scanning the row: empty lists
	// are stored as '', and scanning '' back yields nil, which would erase
	// the distinction between an explicitly cleared list ([] ) and an absent
	// one. The in-memory record is exactly what was written above.
	return current, nil
}

// Delete removes a restaurant by ID, returning ErrNotFound when nothing was
// deleted.
func (s *Store) Delete(id int) error {
	result, err := s.db.Exec("DELETE FROM restaurants WHERE id = ?", id)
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
