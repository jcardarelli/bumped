package server

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/jcardarelli/bumped/internal/media"
	"github.com/jcardarelli/bumped/internal/store"
)

type jsonReviewFields struct {
	Author    *string `json:"author"`
	Rating    *int    `json:"rating"`
	Body      *string `json:"body"`
	SourceURL *string `json:"source_url"`
}

// reviewInput is the content-type-neutral shape both parsers produce.
type reviewInput struct {
	author    string
	body      string
	rating    int
	ratingSet bool
	sourceURL string
}

func validateRating(raw string) (int, error) {
	rating, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || rating < 0 || rating > 5 {
		return 0, errors.New("rating must be an integer between 0 and 5")
	}
	return rating, nil
}

func parseReviewInput(w http.ResponseWriter, r *http.Request) (reviewInput, error) {
	var input reviewInput
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(contentType, "application/json") {
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var payload jsonReviewFields
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			return input, errors.New("invalid JSON body")
		}
		input.author = optionalValue(payload.Author)
		input.body = optionalValue(payload.Body)
		input.sourceURL = optionalValue(payload.SourceURL)
		if payload.Rating != nil {
			input.rating = *payload.Rating
			input.ratingSet = true
		}
		return input, nil
	}

	// Form parse errors are tolerated; validation below produces the 400.
	_ = r.ParseForm()
	input.author = postFormString(r.PostForm, "author")
	input.body = postFormString(r.PostForm, "body")
	input.sourceURL = postFormString(r.PostForm, "source_url")
	if raw := postFormString(r.PostForm, "rating"); raw != "" {
		rating, err := validateRating(raw)
		if err != nil {
			return input, err
		}
		input.rating = rating
		input.ratingSet = true
	}
	return input, nil
}

// listRestaurantReviews returns a restaurant's reviews as JSON.
func (h *restaurantHandler) listRestaurantReviews(w http.ResponseWriter, r *http.Request) {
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

	reviews, err := h.store.ListReviews(id)
	if err != nil {
		log.Println("Error listing reviews:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, reviews)
}

// createRestaurantReview adds a collected review. Author and body are
// required; rating is optional (0–5, 0 meaning unrated); source_url
// optionally attributes where the review was collected from.
func (h *restaurantHandler) createRestaurantReview(w http.ResponseWriter, r *http.Request) {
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

	input, err := parseReviewInput(w, r)
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}
	if input.author == "" {
		writeJSONError(w, http.StatusBadRequest, "author is required")
		return
	}
	if input.body == "" {
		writeJSONError(w, http.StatusBadRequest, "body is required")
		return
	}
	if input.ratingSet && (input.rating < 0 || input.rating > 5) {
		writeJSONError(w, http.StatusBadRequest, "rating must be an integer between 0 and 5")
		return
	}
	if input.sourceURL != "" {
		if err := media.CheckURL(input.sourceURL); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// Ingestion is idempotent per (source_url, author): a repeat returns
	// the stored row (200) instead of duplicating it (201).
	review, created, err := h.store.CreateReview(store.RestaurantReview{
		RestaurantID: id,
		Author:       input.author,
		Rating:       input.rating,
		Body:         input.body,
		SourceURL:    input.sourceURL,
	})
	if err != nil {
		log.Println("Error inserting review:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	writeJSON(w, status, review)
}

// deleteReview removes a review by ID.
func (h *restaurantHandler) deleteReview(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.DeleteReview(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Review not found")
		return
	} else if err != nil {
		log.Println("Error deleting review:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "deleted": true})
}
