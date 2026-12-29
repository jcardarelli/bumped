package server

import (
	"database/sql"
	"encoding/json"
)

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

type rowScanner interface {
	Scan(dest ...any) error
}

const restaurantColumns = "id, name, stars, address, chef, state, website, info, hours, staff, photos, menus"

func scanRestaurant(scanner rowScanner) (Restaurant, error) {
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
