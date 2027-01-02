package server

import (
	"log"
	"net/http"

	"github.com/jcardarelli/bumped/libs/store"
)

// route is a single HTTP route served by the application. The table returned
// by restaurantHandler.routes is the single source of truth for both router
// registration (NewRouter) and the OpenAPI synchronization test
// (openapi_test.go): the standard library's ServeMux cannot enumerate
// registered routes, so routes are declared once and consumed from both
// places.
type route struct {
	method  string
	pattern string // stdlib ServeMux pattern, e.g. "/api/v1/restaurant/{id}"
	handler http.HandlerFunc
}

// NewRouter is the single router definition shared by main() and tests.
func NewRouter(restaurantStore *store.Store) (http.Handler, error) {
	tmpl, err := parseTemplateFS()
	if err != nil {
		return nil, err
	}

	h := &restaurantHandler{store: restaurantStore, templates: tmpl}

	mux := http.NewServeMux()
	for _, rt := range h.routes() {
		mux.HandleFunc(rt.method+" "+rt.pattern, rt.handler)
	}
	return withRecovery(mux), nil
}

// routes lists every route the server exposes. Handlers bind to the
// restaurantHandler they are registered with.
func (h *restaurantHandler) routes() []route {
	return []route{
		{http.MethodGet, "/ping", h.ping},
		{http.MethodGet, "/", h.redirectToRestaurantList},
		{http.MethodGet, "/api/v1/restaurants", h.getRestaurants},
		{http.MethodGet, "/api/v1/restaurants/search", h.searchRestaurants},
		{http.MethodGet, "/api/v1/restaurants/gaps", h.listRestaurantGaps},
		{http.MethodGet, "/api/v1/restaurant/{id}", h.getRestaurantByID},
		{http.MethodPost, "/api/v1/restaurant/create", h.createRestaurant},
		{http.MethodPatch, "/api/v1/restaurant/update/{id}", h.updateRestaurant},
		{http.MethodDelete, "/api/v1/restaurant/delete/{id}", h.deleteRestaurant},

		// Collected data: photos, reviews, and metadata per restaurant.
		// Nested routes act on a restaurant's collection; top-level routes
		// address an individual item by its own ID.
		{http.MethodGet, "/api/v1/restaurant/{id}/photos", h.listRestaurantPhotos},
		{http.MethodPost, "/api/v1/restaurant/{id}/photos", h.createRestaurantPhoto},
		{http.MethodGet, "/api/v1/photo/{id}/image", h.getPhotoImage},
		{http.MethodDelete, "/api/v1/photo/{id}", h.deletePhoto},
		{http.MethodGet, "/api/v1/restaurant/{id}/reviews", h.listRestaurantReviews},
		{http.MethodPost, "/api/v1/restaurant/{id}/reviews", h.createRestaurantReview},
		{http.MethodDelete, "/api/v1/review/{id}", h.deleteReview},
		{http.MethodGet, "/api/v1/restaurant/{id}/metadata", h.listRestaurantMetadata},
		{http.MethodPost, "/api/v1/restaurant/{id}/metadata", h.upsertRestaurantMetadata},
		{http.MethodDelete, "/api/v1/metadata/{id}", h.deleteMetadata},
		{http.MethodPost, "/api/v1/restaurant/{id}/collected-data", h.ingestCollectedData},
		{http.MethodGet, "/api/v1/restaurant/{id}/coverage", h.getRestaurantCoverage},
	}
}

// withRecovery mirrors gin.Recovery: a panicking handler logs the panic and
// returns 500 instead of tearing down the client's connection.
func withRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				log.Printf("panic serving %s %s: %v", r.Method, r.URL.Path, err)
				http.Error(w, "Internal Server Error", http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}
