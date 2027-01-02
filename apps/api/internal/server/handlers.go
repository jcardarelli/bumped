package server

import (
	"errors"
	"fmt"
	"html/template"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/jcardarelli/bumped/libs/store"
)

type restaurantHandler struct {
	store     *store.Store
	templates *template.Template
}

// ping answers the /ping health check.
func (h *restaurantHandler) ping(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprint(w, "pong")
}

// redirectToRestaurantList sends browsers from the bare root to the HTML list
// page. The "/" ServeMux pattern is a subtree catch-all, so any other
// unmatched GET path is rejected as 404 to preserve the previous behavior.
func (h *restaurantHandler) redirectToRestaurantList(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, "/api/v1/restaurants", http.StatusFound)
}

// getRestaurants serves the list as an HTML page by default, or as a JSON
// array of Restaurant objects when the Accept header prefers application/json.
func (h *restaurantHandler) getRestaurants(w http.ResponseWriter, r *http.Request) {
	restaurants, err := h.store.List("")
	if err != nil {
		log.Println("Error retrieving restaurants:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, ensureNonNilSlice(restaurants))
		return
	}

	h.render(w, http.StatusOK, "templates/restaurants.tmpl", map[string]any{
		"title":       "Restaurants List",
		"restaurants": restaurants,
	})
}

// Bounds for the optional limit parameter on the search and gaps list
// endpoints.
const (
	searchLimitDefault = 20
	searchLimitMax     = 100
)

// parseSearchMode maps the ?mode= parameter to a store.SearchMode.
func parseSearchMode(raw string) (store.SearchMode, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "keyword":
		return store.ModeKeyword, nil
	case "hybrid":
		return store.ModeHybrid, nil
	case "semantic":
		return store.ModeSemantic, nil
	default:
		return store.ModeKeyword, errors.New("mode must be keyword, hybrid, or semantic")
	}
}

// searchRestaurants renders search results for ?q=, ranked by relevance.
// mode selects the recall strategy (keyword/semantic/hybrid; default
// hybrid, which degrades to keyword-only when no embedder is configured).
// limit optionally caps the number of rows (1-100, default 20).
func (h *restaurantHandler) searchRestaurants(w http.ResponseWriter, r *http.Request) {
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	if query == "" {
		writeJSONError(w, http.StatusBadRequest, "q is required")
		return
	}

	limit := searchLimitDefault
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > searchLimitMax {
			writeJSONError(w, http.StatusBadRequest, "limit must be an integer between 1 and 100")
			return
		}
		limit = parsed
	}

	mode := store.ModeHybrid
	if rawMode := strings.TrimSpace(r.URL.Query().Get("mode")); rawMode != "" {
		parsed, err := parseSearchMode(rawMode)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		mode = parsed
	}

	restaurants, err := h.store.SearchRanked(r.Context(), query, mode, limit)
	if errors.Is(err, store.ErrNoEmbedder) {
		writeJSONError(w, http.StatusServiceUnavailable, "semantic search is not configured; set EMBED_PROVIDER to enable it")
		return
	}
	if err != nil {
		log.Println("Error searching restaurants:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, ensureNonNilSlice(restaurants))
		return
	}

	h.render(w, http.StatusOK, "templates/restaurants.tmpl", map[string]any{
		"title":       "Search Results",
		"restaurants": restaurants,
		"query":       query,
	})
}

// restaurantDetailView feeds the detail template. The embedded Restaurant
// keeps the template's existing .Name/.Chef field access working; the outer
// Photos slice deliberately shadows the legacy Restaurant.Photos strings so
// the page renders the first-class photo records instead of plain URLs.
type restaurantDetailView struct {
	store.Restaurant
	Photos   []store.RestaurantPhoto
	Reviews  []store.RestaurantReview
	Metadata []store.RestaurantMetadata
}

// getRestaurantByID serves the detail as an HTML page by default, or as the
// Restaurant JSON object when the Accept header prefers application/json.
// Collected data (photos/reviews/metadata) stays on its own subresources.
func (h *restaurantHandler) getRestaurantByID(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	restaurant, err := h.store.Get(id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Restaurant not found")
		return
	}
	if err != nil {
		log.Println("Error retrieving restaurant:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if wantsJSON(r) {
		writeJSON(w, http.StatusOK, restaurant)
		return
	}

	photos, err := h.store.ListPhotos(id)
	if err != nil {
		log.Println("Error retrieving photos:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	reviews, err := h.store.ListReviews(id)
	if err != nil {
		log.Println("Error retrieving reviews:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	metadatas, err := h.store.ListMetadata(id)
	if err != nil {
		log.Println("Error retrieving metadata:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	h.render(w, http.StatusOK, "templates/restaurant.tmpl", restaurantDetailView{
		Restaurant: restaurant,
		Photos:     photos,
		Reviews:    reviews,
		Metadata:   metadatas,
	})
}

func (h *restaurantHandler) createRestaurant(w http.ResponseWriter, r *http.Request) {
	fields, err := parseRestaurantFields(w, r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	name, err := requiredValue(fields.Name, "name")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	address, err := requiredValue(fields.Address, "address")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	chef, err := requiredValue(fields.Chef, "chef")
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	stars := 0
	if fields.Stars != nil {
		stars, err = validateStars(*fields.Stars)
		if err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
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
		Phone:   optionalValue(fields.Phone),
		Hours:   optionalValue(fields.Hours),
		Staff:   fields.Staff,
		Photos:  fields.Photos,
		Menus:   fields.Menus,
	})
	if err != nil {
		log.Println("Error inserting into database:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	writeJSON(w, http.StatusCreated, created)
}

func (h *restaurantHandler) updateRestaurant(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	fields, err := parseRestaurantFields(w, r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Confirm the restaurant exists before validating fields so a bad ID
	// reports 404 rather than 400, matching the historical handler order.
	if _, err := h.store.Get(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Restaurant not found")
		return
	} else if err != nil {
		log.Println("Error querying existing restaurant:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	patch := store.Patch{}
	if fields.Name != nil {
		var value string
		if value, err = requiredValue(fields.Name, "name"); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		patch.Name = &value
	}
	if fields.Stars != nil {
		var value int
		if value, err = validateStars(*fields.Stars); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		patch.Stars = &value
	}
	if fields.Address != nil {
		var value string
		if value, err = requiredValue(fields.Address, "address"); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
		patch.Address = &value
	}
	if fields.Chef != nil {
		var value string
		if value, err = requiredValue(fields.Chef, "chef"); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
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
	if fields.Phone != nil {
		value := strings.TrimSpace(*fields.Phone)
		patch.Phone = &value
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
		writeJSONError(w, http.StatusNotFound, "Restaurant not found")
		return
	}
	if err != nil {
		log.Println("Error updating restaurant:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		h.render(w, http.StatusOK, "restaurantRow", updated)
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (h *restaurantHandler) deleteRestaurant(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.Delete(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Restaurant not found")
		return
	} else if err != nil {
		log.Println("Error deleting restaurant:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if r.Header.Get("HX-Request") == "true" {
		w.WriteHeader(http.StatusOK)
		return
	}
	h.render(w, http.StatusOK, "templates/deleted.tmpl", map[string]any{"deletedText": "Deleted"})
}
