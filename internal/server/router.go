package server

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/jcardarelli/bumped/internal/store"
)

// NewRouter is the single router definition shared by main() and tests.
func NewRouter(restaurantStore *store.Store) (*gin.Engine, error) {
	tmpl, err := parseTemplateFS()
	if err != nil {
		return nil, err
	}

	router := gin.Default()
	router.SetHTMLTemplate(tmpl)

	h := &restaurantHandler{store: restaurantStore}

	router.GET("/ping", func(c *gin.Context) {
		c.String(http.StatusOK, "pong")
	})
	router.GET("/", func(c *gin.Context) {
		c.Redirect(http.StatusFound, "/api/v1/restaurants")
	})

	router.GET("/api/v1/restaurants", h.getRestaurantsHTML)
	router.GET("/api/v1/restaurant/:id", h.getRestaurantByIDHTML)
	router.POST("/api/v1/restaurant/create", h.createRestaurant)
	router.PATCH("/api/v1/restaurant/update/:id", h.updateRestaurant)
	router.DELETE("/api/v1/restaurant/delete/:id", h.deleteRestaurant)

	return router, nil
}
