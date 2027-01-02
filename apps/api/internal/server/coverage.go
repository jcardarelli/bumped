package server

import (
	"errors"
	"log"
	"net/http"
	"strconv"

	"github.com/jcardarelli/bumped/libs/store"
)

// getRestaurantCoverage returns one restaurant's collected-data coverage:
// per-kind item counts and last-collected timestamps. Orchestrating agents
// poll it to decide what the restaurant still needs before scraping.
func (h *restaurantHandler) getRestaurantCoverage(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if _, err := h.store.Get(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Restaurant not found")
		return
	} else if err != nil {
		log.Println("Error checking restaurant:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	coverage, err := h.store.Coverage(id)
	if err != nil {
		log.Println("Error reading coverage:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, coverage)
}

// listRestaurantGaps ranks restaurants by how little collected data of one
// kind they have, emptiest first, so a collecting agent can take the head
// of the list as its next target. kind is required (photos, reviews, or
// metadata); limit optionally caps the rows (1-100, default 20, sharing
// the search endpoint's bounds).
func (h *restaurantHandler) listRestaurantGaps(w http.ResponseWriter, r *http.Request) {
	limit := searchLimitDefault
	if raw := r.URL.Query().Get("limit"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > searchLimitMax {
			writeJSONError(w, http.StatusBadRequest, "limit must be an integer between 1 and 100")
			return
		}
		limit = parsed
	}

	gaps, err := h.store.Gaps(r.URL.Query().Get("kind"), limit)
	if errors.Is(err, store.ErrUnknownKind) {
		writeJSONError(w, http.StatusBadRequest, "kind must be one of photos, reviews, metadata")
		return
	} else if err != nil {
		log.Println("Error listing gaps:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, ensureNonNilSlice(gaps))
}
