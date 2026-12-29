package server

import (
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/jcardarelli/bumped/internal/store"
)

type restaurantHandler struct {
	store *store.Store
}

func (h *restaurantHandler) getRestaurantsHTML(c *gin.Context) {
	restaurants, err := h.store.List("")
	if err != nil {
		log.Println("Error retrieving restaurants:", err)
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

	restaurant, err := h.store.Get(id)
	if errors.Is(err, store.ErrNotFound) {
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

	created, err := h.store.Create(store.Restaurant{
		Name:    name,
		Stars:   stars,
		Address: address,
		Chef:    chef,
		State:   optionalValue(fields.State),
		Website: optionalValue(fields.Website),
		Info:    optionalValue(fields.Info),
		Hours:   optionalValue(fields.Hours),
		Staff:   fields.Staff,
		Photos:  fields.Photos,
		Menus:   fields.Menus,
	})
	if err != nil {
		log.Println("Error inserting into database:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	c.JSON(http.StatusCreated, created)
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

	// Confirm the restaurant exists before validating fields so a bad ID
	// reports 404 rather than 400, matching the historical handler order.
	if _, err := h.store.Get(id); errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	} else if err != nil {
		log.Println("Error querying existing restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	patch := store.Patch{}
	if fields.Name != nil {
		var value string
		if value, err = requiredValue(fields.Name, "name"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		patch.Name = &value
	}
	if fields.Stars != nil {
		var value int
		if value, err = validateStars(*fields.Stars); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		patch.Stars = &value
	}
	if fields.Address != nil {
		var value string
		if value, err = requiredValue(fields.Address, "address"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		patch.Address = &value
	}
	if fields.Chef != nil {
		var value string
		if value, err = requiredValue(fields.Chef, "chef"); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
			return
		}
		patch.Chef = &value
	}
	if fields.State != nil {
		value := strings.TrimSpace(*fields.State)
		patch.State = &value
	}
	if fields.Website != nil {
		value := strings.TrimSpace(*fields.Website)
		patch.Website = &value
	}
	if fields.Info != nil {
		value := strings.TrimSpace(*fields.Info)
		patch.Info = &value
	}
	if fields.Hours != nil {
		value := strings.TrimSpace(*fields.Hours)
		patch.Hours = &value
	}
	if fields.Staff != nil {
		patch.Staff = &fields.Staff
	}
	if fields.Photos != nil {
		patch.Photos = &fields.Photos
	}
	if fields.Menus != nil {
		patch.Menus = &fields.Menus
	}

	updated, err := h.store.Update(id, patch)
	if errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	}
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

	if err := h.store.Delete(id); errors.Is(err, store.ErrNotFound) {
		c.JSON(http.StatusNotFound, gin.H{"error": "Restaurant not found"})
		return
	} else if err != nil {
		log.Println("Error deleting restaurant:", err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
		return
	}

	if c.GetHeader("HX-Request") == "true" {
		c.Status(http.StatusOK)
		return
	}
	c.HTML(http.StatusOK, "templates/deleted.tmpl", gin.H{"deletedText": "Deleted"})
}
