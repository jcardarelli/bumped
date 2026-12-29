package main

import (
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"html/template"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"

	// Register the pure-Go SQLite driver.
	_ "modernc.org/sqlite"
)

//go:embed templates/*.tmpl
var templateFiles embed.FS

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

type restaurantFields struct {
	Name    *string
	Stars   *string
	Address *string
	Chef    *string
	State   *string
	Website *string
	Info    *string
	Hours   *string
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
	Staff   []string        `json:"staff"`
	Photos  []string        `json:"photos"`
	Menus   []string        `json:"menus"`
}

type rowScanner interface {
	Scan(dest ...any) error
}

const restaurantColumns = "id, name, stars, address, chef, state, website, info, hours, staff, photos, menus"

func main() {
	dbPath := os.Getenv("DB")
	if dbPath == "" {
		log.Fatalln("env var DB must be set and non-empty")
	}

	database, err := openDatabase(dbPath)
	if err != nil {
		log.Fatal("Error initializing database:", err)
	}
	defer database.Close()

	router, err := newRouter(database)
	if err != nil {
		log.Fatal("Error setting up router:", err)
	}

	if err := router.Run("0.0.0.0:8083"); err != nil {
		log.Fatal("Error starting Gin server:", err)
	}
}

func openDatabase(path string) (*sql.DB, error) {
	database, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// SQLite serializes writes; limiting connections avoids avoidable lock contention.
	database.SetMaxOpenConns(1)

	if err := database.Ping(); err != nil {
		database.Close()
		return nil, err
	}

	_, err = database.Exec(`
		CREATE TABLE IF NOT EXISTS restaurants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			stars INTEGER NOT NULL,
			address TEXT NOT NULL,
			chef TEXT NOT NULL,
			state TEXT NOT NULL,
			website TEXT NOT NULL,
			info TEXT NOT NULL,
			hours TEXT,
			staff TEXT,
			photos TEXT,
			menus TEXT
		);
	`)
	if err != nil {
		database.Close()
		return nil, err
	}
	if err := migrateRestaurantSchema(database); err != nil {
		database.Close()
		return nil, err
	}
	return database, nil
}

// migrateRestaurantSchema adds columns introduced after the initial schema to
// databases created by older versions of the app.
func migrateRestaurantSchema(database *sql.DB) error {
	rows, err := database.Query("PRAGMA table_info(restaurants)")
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
	rows.Close()

	additions := []struct {
		name string
		ddl  string
	}{
		{"hours", "ALTER TABLE restaurants ADD COLUMN hours TEXT NOT NULL DEFAULT ''"},
		{"staff", "ALTER TABLE restaurants ADD COLUMN staff TEXT NOT NULL DEFAULT ''"},
		{"photos", "ALTER TABLE restaurants ADD COLUMN photos TEXT NOT NULL DEFAULT ''"},
		{"menus", "ALTER TABLE restaurants ADD COLUMN menus TEXT NOT NULL DEFAULT ''"},
	}
	for _, addition := range additions {
		if columns[addition.name] {
			continue
		}
		if _, err := database.Exec(addition.ddl); err != nil {
			return err
		}
	}
	return nil
}

type restaurantHandler struct {
	db *sql.DB
}

func parseTemplateFS() (*template.Template, error) {
	return template.ParseFS(templateFiles, "templates/*.tmpl")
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

func firstPostForm(c *gin.Context, keys ...string) *string {
	for _, key := range keys {
		if value, ok := c.GetPostForm(key); ok {
			return &value
		}
	}
	return nil
}

func parseRestaurantFields(c *gin.Context) (restaurantFields, error) {
	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	if !strings.HasPrefix(contentType, "application/json") {
		return restaurantFields{
			Name:    firstPostForm(c, "name", "updateName"),
			Stars:   firstPostForm(c, "stars", "updateStars"),
			Address: firstPostForm(c, "address", "updateAddress"),
			Chef:    firstPostForm(c, "chef", "updateChef"),
			State:   firstPostForm(c, "state", "updateState"),
			Website: firstPostForm(c, "website", "updateWebsite"),
			Info:    firstPostForm(c, "info", "updateInfo"),
			Hours:   firstPostForm(c, "hours", "updateHours"),
			Staff:   c.PostFormArray("staff"),
			Photos:  c.PostFormArray("photos"),
			Menus:   c.PostFormArray("menus"),
		}, nil
	}

	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 1<<20)
	var payload jsonRestaurantFields
	if err := json.NewDecoder(c.Request.Body).Decode(&payload); err != nil {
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

func optionalValue(field *string) string {
	if field == nil {
		return ""
	}
	return strings.TrimSpace(*field)
}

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

func (h *restaurantHandler) getRestaurantsHTML(c *gin.Context) {
	rows, err := h.db.Query("SELECT " + restaurantColumns + " FROM restaurants ORDER BY id")
	if err != nil {
		log.Println("Error retrieving restaurants:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}
	defer rows.Close()

	restaurants := make([]Restaurant, 0)
	for rows.Next() {
		restaurant, err := scanRestaurant(rows)
		if err != nil {
			log.Println("Error scanning row:", err)
			c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
			return
		}
		restaurants = append(restaurants, restaurant)
	}
	if err := rows.Err(); err != nil {
		log.Println("Error iterating restaurants:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	c.HTML(http.StatusOK, "templates/restaurants.tmpl", gin.H{
		"title":       "Restaurants List",
		"restaurants": restaurants,
	})
}

func (h *restaurantHandler) getRestaurantByIDHTML(c *gin.Context) {
	id, err := parseID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	restaurant, err := scanRestaurant(h.db.QueryRow("SELECT "+restaurantColumns+" FROM restaurants WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	}
	if err != nil {
		log.Println("Error retrieving restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	c.HTML(http.StatusOK, "templates/restaurant.tmpl", restaurant)
}

func (h *restaurantHandler) createRestaurant(c *gin.Context) {
	fields, err := parseRestaurantFields(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	name, err := requiredValue(fields.Name, "name")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	address, err := requiredValue(fields.Address, "address")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	chef, err := requiredValue(fields.Chef, "chef")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	stars := 0
	if fields.Stars != nil {
		stars, err = validateStars(*fields.Stars)
		if err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}

	state := optionalValue(fields.State)
	website := optionalValue(fields.Website)
	info := optionalValue(fields.Info)
	hours := optionalValue(fields.Hours)

	staffJSON, _ := json.Marshal(fields.Staff)
	photosJSON, _ := json.Marshal(fields.Photos)
	menusJSON, _ := json.Marshal(fields.Menus)

	result, err := h.db.Exec(
		`INSERT INTO restaurants (name, stars, address, chef, state, website, info, hours, staff, photos, menus)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		name, stars, address, chef, state, website, info, hours, string(staffJSON), string(photosJSON), string(menusJSON),
	)
	if err != nil {
		log.Println("Error inserting into database:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	newID, err := result.LastInsertId()
	if err != nil {
		log.Println("Error reading inserted restaurant ID:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	c.JSON(http.StatusCreated, Restaurant{
		ID:      int(newID),
		Name:    name,
		Stars:   stars,
		Address: address,
		Chef:    chef,
		State:   state,
		Website: website,
		Info:    info,
		Hours:   hours,
		Staff:   fields.Staff,
		Photos:  fields.Photos,
		Menus:   fields.Menus,
	})
}

func (h *restaurantHandler) updateRestaurant(c *gin.Context) {
	id, err := parseID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	fields, err := parseRestaurantFields(c)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	updated, err := scanRestaurant(h.db.QueryRow("SELECT "+restaurantColumns+" FROM restaurants WHERE id = ?", id))
	if errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	}
	if err != nil {
		log.Println("Error querying existing restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	if fields.Name != nil {
		if updated.Name, err = requiredValue(fields.Name, "name"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if fields.Stars != nil {
		if updated.Stars, err = validateStars(*fields.Stars); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if fields.Address != nil {
		if updated.Address, err = requiredValue(fields.Address, "address"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if fields.Chef != nil {
		if updated.Chef, err = requiredValue(fields.Chef, "chef"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
	}
	if fields.State != nil {
		updated.State = strings.TrimSpace(*fields.State)
	}
	if fields.Website != nil {
		updated.Website = strings.TrimSpace(*fields.Website)
	}
	if fields.Info != nil {
		updated.Info = strings.TrimSpace(*fields.Info)
	}
	if fields.Hours != nil {
		updated.Hours = strings.TrimSpace(*fields.Hours)
	}
	if fields.Staff != nil {
		updated.Staff = fields.Staff
	}
	if fields.Photos != nil {
		updated.Photos = fields.Photos
	}
	if fields.Menus != nil {
		updated.Menus = fields.Menus
	}

	staffJSON, _ := json.Marshal(updated.Staff)
	photosJSON, _ := json.Marshal(updated.Photos)
	menusJSON, _ := json.Marshal(updated.Menus)

	_, err = h.db.Exec(
		`UPDATE restaurants
		 SET name = ?, stars = ?, address = ?, chef = ?, state = ?, website = ?, info = ?, hours = ?, staff = ?, photos = ?, menus = ?
		 WHERE id = ?`,
		updated.Name, updated.Stars, updated.Address, updated.Chef, updated.State, updated.Website, updated.Info, updated.Hours, string(staffJSON), string(photosJSON), string(menusJSON), updated.ID,
	)
	if err != nil {
		log.Println("Error updating restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	if c.GetHeader("HX-Request") == "true" {
		c.HTML(http.StatusOK, "restaurantRow", updated)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *restaurantHandler) deleteRestaurant(c *gin.Context) {
	id, err := parseID(c.Param("id"))
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	result, err := h.db.Exec("DELETE FROM restaurants WHERE id = ?", id)
	if err != nil {
		log.Println("Error deleting restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	rowsAffected, err := result.RowsAffected()
	if err != nil {
		log.Println("Error checking deleted rows:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}
	if rowsAffected == 0 {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	}

	if c.GetHeader("HX-Request") == "true" {
		c.Status(http.StatusOK)
		return
	}
	c.HTML(http.StatusOK, "templates/deleted.tmpl", gin.H{"deletedText": "Deleted"})
}
