package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

type restaurantHandler struct {
	db *sql.DB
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
