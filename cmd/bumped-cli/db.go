package main

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jcardarelli/bumped/internal/server"
)

// errNotFound signals that no restaurant matched the requested ID.
var errNotFound = errors.New("restaurant not found")

// restaurantColumns mirrors the column order used by internal/server when
// scanning rows. It is duplicated here to keep server internals private;
// keep in sync with internal/server if the schema changes.
const restaurantColumns = "id, name, stars, address, chef, state, website, info, hours, staff, photos, menus"

type rowScanner interface {
	Scan(dest ...any) error
}

// scanRestaurant decodes one restaurant row, mirroring the decoding rules in
// internal/server (JSON-encoded TEXT columns, nullable legacy columns).
func scanRestaurant(scanner rowScanner) (server.Restaurant, error) {
	var r server.Restaurant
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

// encodeListField encodes a list field for storage. Absent or empty lists are
// stored as an empty string to match the empty-string defaults in the schema,
// instead of json.Marshal's "null" for nil slices.
func encodeListField(values []string) string {
	if len(values) == 0 {
		return ""
	}
	data, err := json.Marshal(values)
	if err != nil {
		return ""
	}
	return string(data)
}

// store wraps the SQLite database used by the CLI.
type store struct {
	db *sql.DB
}

// openStore opens the SQLite database at path and applies pending migrations,
// sharing the connection logic (and schema) with the web server.
func openStore(path string) (*store, error) {
	database, err := server.OpenDatabase(path)
	if err != nil {
		return nil, err
	}
	return &store{db: database}, nil
}

func (s *store) close() error {
	return s.db.Close()
}

func (s *store) list(state string) ([]server.Restaurant, error) {
	query := "SELECT " + restaurantColumns + " FROM restaurants"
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

	restaurants := make([]server.Restaurant, 0)
	for rows.Next() {
		restaurant, err := scanRestaurant(rows)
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

func (s *store) get(id int) (server.Restaurant, error) {
	restaurant, err := scanRestaurant(s.db.QueryRow("SELECT "+restaurantColumns+" FROM restaurants WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		return server.Restaurant{}, errNotFound
	}
	return restaurant, err
}

func (s *store) create(r server.Restaurant) (server.Restaurant, error) {
	result, err := s.db.Exec(
		`INSERT INTO restaurants (name, stars, address, chef, state, website, info, hours, staff, photos, menus)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Name, r.Stars, r.Address, r.Chef, r.State, r.Website, r.Info, r.Hours, encodeListField(r.Staff), encodeListField(r.Photos), encodeListField(r.Menus),
	)
	if err != nil {
		return server.Restaurant{}, err
	}
	newID, err := result.LastInsertId()
	if err != nil {
		return server.Restaurant{}, err
	}
	r.ID = int(newID)
	return r, nil
}

// restaurantPatch holds the fields to change in an update; a nil pointer means
// "leave this field unchanged".
type restaurantPatch struct {
	name    *string
	stars   *int
	address *string
	chef    *string
	state   *string
	website *string
	info    *string
	hours   *string
	staff   *[]string
	photos  *[]string
	menus   *[]string
}

func (p restaurantPatch) isEmpty() bool {
	return p.name == nil && p.stars == nil && p.address == nil && p.chef == nil &&
		p.state == nil && p.website == nil && p.info == nil && p.hours == nil &&
		p.staff == nil && p.photos == nil && p.menus == nil
}

func (s *store) update(id int, patch restaurantPatch) (server.Restaurant, error) {
	current, err := s.get(id)
	if err != nil {
		return current, err
	}
	if patch.name != nil {
		current.Name = *patch.name
	}
	if patch.stars != nil {
		current.Stars = *patch.stars
	}
	if patch.address != nil {
		current.Address = *patch.address
	}
	if patch.chef != nil {
		current.Chef = *patch.chef
	}
	if patch.state != nil {
		current.State = *patch.state
	}
	if patch.website != nil {
		current.Website = *patch.website
	}
	if patch.info != nil {
		current.Info = *patch.info
	}
	if patch.hours != nil {
		current.Hours = *patch.hours
	}
	if patch.staff != nil {
		current.Staff = *patch.staff
	}
	if patch.photos != nil {
		current.Photos = *patch.photos
	}
	if patch.menus != nil {
		current.Menus = *patch.menus
	}

	_, err = s.db.Exec(
		`UPDATE restaurants
		 SET name = ?, stars = ?, address = ?, chef = ?, state = ?, website = ?, info = ?, hours = ?, staff = ?, photos = ?, menus = ?
		 WHERE id = ?`,
		current.Name, current.Stars, current.Address, current.Chef, current.State, current.Website, current.Info, current.Hours,
		encodeListField(current.Staff), encodeListField(current.Photos), encodeListField(current.Menus), current.ID,
	)
	if err != nil {
		return current, err
	}
	return current, nil
}

func (s *store) delete(id int) error {
	result, err := s.db.Exec("DELETE FROM restaurants WHERE id = ?", id)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return errNotFound
	}
	return nil
}

// parseIDArg parses a restaurant ID argument; mirrors the API rule that IDs
// must be positive integers.
func parseIDArg(raw string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || id <= 0 {
		return 0, errors.New("id must be a positive integer")
	}
	return id, nil
}

// validateStars enforces the same 0-3 range the API uses.
func validateStars(stars int) (int, error) {
	if stars < 0 || stars > 3 {
		return 0, errors.New("stars must be an integer between 0 and 3")
	}
	return stars, nil
}

// requiredValue trims a required field and rejects empty values, matching the
// API's "X is required" errors.
func requiredValue(value, name string) (string, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", fmt.Errorf("%s is required", name)
	}
	return value, nil
}
