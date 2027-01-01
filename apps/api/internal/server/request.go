package server

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
)

type restaurantFields struct {
	Name    *string
	Stars   *string
	Address *string
	Chef    *string
	State   *string
	Website *string
	Info    *string
	Hours   *string
	Phone   *string
	Staff   []string
	Photos  []string
	Menus   []string
}

type jsonRestaurantFields struct {
	Name    *string         `json:"name"`
	Stars   json.RawMessage `json:"stars"`
	Address *string         `json:"address"`
	Chef    *string         `json:"chef"`
	State   *string         `json:"state"`
	Website *string         `json:"website"`
	Info    *string         `json:"info"`
	Hours   *string         `json:"hours"`
	Phone   *string         `json:"phone"`
	Staff   []string        `json:"staff"`
	Photos  []string        `json:"photos"`
	Menus   []string        `json:"menus"`
}

func parseID(raw string) (int, error) {
	id, err := strconv.Atoi(raw)
	if err != nil || id <= 0 {
		return 0, errors.New("id must be a positive integer")
	}
	return id, nil
}

func validateStars(raw string) (int, error) {
	stars, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || stars < 0 || stars > 3 {
		return 0, errors.New("stars must be an integer between 0 and 3")
	}
	return stars, nil
}

func firstPostForm(r *http.Request, keys ...string) *string {
	for _, key := range keys {
		if values, ok := r.PostForm[key]; ok && len(values) > 0 {
			value := values[0]
			return &value
		}
	}
	return nil
}

func parseRestaurantFields(w http.ResponseWriter, r *http.Request) (restaurantFields, error) {
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if !strings.HasPrefix(contentType, "application/json") {
		// Form parse errors are tolerated, as they were under Gin: an
		// unparseable body simply leaves fields unset, and the
		// required-field checks in the handlers return the 400.
		_ = r.ParseForm()
		return restaurantFields{
			Name:    firstPostForm(r, "name", "updateName"),
			Stars:   firstPostForm(r, "stars", "updateStars"),
			Address: firstPostForm(r, "address", "updateAddress"),
			Chef:    firstPostForm(r, "chef", "updateChef"),
			State:   firstPostForm(r, "state", "updateState"),
			Website: firstPostForm(r, "website", "updateWebsite"),
			Info:    firstPostForm(r, "info", "updateInfo"),
			Hours:   firstPostForm(r, "hours", "updateHours"),
			Phone:   firstPostForm(r, "phone", "updatePhone"),
			Staff:   r.PostForm["staff"],
			Photos:  r.PostForm["photos"],
			Menus:   r.PostForm["menus"],
		}, nil
	}

	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	var payload jsonRestaurantFields
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		return restaurantFields{}, errors.New("invalid JSON body")
	}

	var stars *string
	if len(payload.Stars) > 0 && string(payload.Stars) != "null" {
		var value string
		if payload.Stars[0] == '"' {
			if err := json.Unmarshal(payload.Stars, &value); err != nil {
				return restaurantFields{}, errors.New("stars must be a number or numeric string")
			}
		} else {
			value = string(payload.Stars)
		}
		stars = &value
	}

	return restaurantFields{
		Name:    payload.Name,
		Stars:   stars,
		Address: payload.Address,
		Chef:    payload.Chef,
		State:   payload.State,
		Website: payload.Website,
		Info:    payload.Info,
		Hours:   payload.Hours,
		Phone:   payload.Phone,
		Staff:   payload.Staff,
		Photos:  payload.Photos,
		Menus:   payload.Menus,
	}, nil
}

func requiredValue(field *string, name string) (string, error) {
	if field == nil || strings.TrimSpace(*field) == "" {
		return "", errors.New(name + " is required")
	}
	return strings.TrimSpace(*field), nil
}

// postFormString returns the first value for key from a parsed form, or
// the empty string when absent.
func postFormString(form map[string][]string, key string) string {
	if values, ok := form[key]; ok && len(values) > 0 {
		return strings.TrimSpace(values[0])
	}
	return ""
}

func optionalValue(field *string) string {
	if field == nil {
		return ""
	}
	return strings.TrimSpace(*field)
}
