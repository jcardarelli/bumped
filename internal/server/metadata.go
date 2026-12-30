package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strings"

	"github.com/jcardarelli/bumped/internal/store"
)

type jsonMetadataFields struct {
	Key   *string `json:"key"`
	Value *string `json:"value"`
}

// listRestaurantMetadata returns a restaurant's metadata as JSON.
func (h *restaurantHandler) listRestaurantMetadata(w http.ResponseWriter, r *http.Request) {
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

	metadatas, err := h.store.ListMetadata(id)
	if err != nil {
		log.Println("Error listing metadata:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, metadatas)
}

// upsertRestaurantMetadata sets a key/value pair, replacing the value when
// the restaurant already has that key. Keys are unique per restaurant.
func (h *restaurantHandler) upsertRestaurantMetadata(w http.ResponseWriter, r *http.Request) {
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

	var key, value string
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "application/json") {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var payload jsonMetadataFields
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		key = optionalValue(payload.Key)
		value = optionalValue(payload.Value)
	} else {
		// Form parse errors are tolerated; the key check below produces 400.
		_ = r.ParseForm()
		key = postFormString(r.PostForm, "key")
		value = postFormString(r.PostForm, "value")
	}
	if key == "" {
		writeJSONError(w, http.StatusBadRequest, "key is required")
		return
	}

	metadata, err := h.store.UpsertMetadata(id, key, value)
	if err != nil {
		log.Println("Error upserting metadata:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, metadata)
}

// deleteMetadata removes a metadata row by ID.
func (h *restaurantHandler) deleteMetadata(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.DeleteMetadata(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Metadata not found")
		return
	} else if err != nil {
		log.Println("Error deleting metadata:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "deleted": true})
}
