package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"

	"github.com/jcardarelli/bumped/internal/media"
	"github.com/jcardarelli/bumped/internal/store"
)

// bundleMaxBytes caps an ingestion bundle body; bundles carry URLs and text
// only (image files go through the multipart photo endpoint), so this is
// generous headroom for review bodies rather than media.
const bundleMaxBytes = 4 << 20

type jsonBundlePhoto struct {
	URL     string `json:"url"`
	Caption string `json:"caption"`
	Source  string `json:"source"`
}

type jsonBundleReview struct {
	Author    string `json:"author"`
	Rating    int    `json:"rating"`
	Body      string `json:"body"`
	SourceURL string `json:"source_url"`
}

type jsonCollectedDataBundle struct {
	Photos   []jsonBundlePhoto  `json:"photos"`
	Reviews  []jsonBundleReview `json:"reviews"`
	Metadata map[string]string  `json:"metadata"`
}

// ingestCollectedData lands a mixed bundle of photos, reviews, and metadata
// for one restaurant in a single transaction, so a research pass either
// completes fully or not at all. Every item keeps its idempotent per-source
// semantics: re-sending a bundle converges instead of duplicating rows, and
// the response reports how many items were created versus already present.
func (h *restaurantHandler) ingestCollectedData(w http.ResponseWriter, r *http.Request) {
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

	r.Body = http.MaxBytesReader(w, r.Body, bundleMaxBytes)
	var payload jsonCollectedDataBundle
	if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("bundle exceeds the %d byte limit", bundleMaxBytes))
			return
		}
		writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	// Validation deliberately mirrors the single-item endpoints (literal
	// empty-string checks plus media.CheckURL for URLs) so agents hitting
	// either path get identical 400 behavior for identical input. Strings
	// are trimmed first, exactly like optionalValue/postFormString do on
	// those endpoints, so padded values cannot fork the idempotency keys.
	bundle := store.CollectedDataBundle{}
	for i, p := range payload.Photos {
		p.URL = strings.TrimSpace(p.URL)
		p.Caption = strings.TrimSpace(p.Caption)
		p.Source = strings.TrimSpace(p.Source)
		if p.URL == "" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("photos[%d]: url is required", i))
			return
		}
		if err := media.CheckURL(p.URL); err != nil {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("photos[%d]: %v", i, err))
			return
		}
		bundle.Photos = append(bundle.Photos, store.BundlePhoto{URL: p.URL, Caption: p.Caption, Source: p.Source})
	}
	for i, rev := range payload.Reviews {
		rev.Author = strings.TrimSpace(rev.Author)
		rev.Body = strings.TrimSpace(rev.Body)
		rev.SourceURL = strings.TrimSpace(rev.SourceURL)
		if rev.Author == "" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("reviews[%d]: author is required", i))
			return
		}
		if rev.Body == "" {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("reviews[%d]: body is required", i))
			return
		}
		if rev.Rating < 0 || rev.Rating > 5 {
			writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("reviews[%d]: rating must be between 0 and 5", i))
			return
		}
		if rev.SourceURL != "" {
			if err := media.CheckURL(rev.SourceURL); err != nil {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("reviews[%d]: %v", i, err))
				return
			}
		}
		bundle.Reviews = append(bundle.Reviews, store.BundleReview{
			Author: rev.Author, Rating: rev.Rating, Body: rev.Body, SourceURL: rev.SourceURL,
		})
	}
	metadata := make(map[string]string, len(payload.Metadata))
	for key, value := range payload.Metadata {
		key = strings.TrimSpace(key)
		if key == "" {
			writeJSONError(w, http.StatusBadRequest, "metadata keys must not be empty")
			return
		}
		metadata[key] = strings.TrimSpace(value)
	}
	bundle.Metadata = metadata

	summary, downloadURLs, err := h.store.IngestCollectedData(id, bundle)
	if err != nil {
		log.Println("Error ingesting collected data:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	// Best-effort local copies for newly created URL-only photos, started
	// only after the bundle committed; failures are logged, never surfaced.
	if h.store.MediaDir() != "" {
		for _, urlStr := range downloadURLs {
			go func(urlStr string) {
				photo, err := h.store.FindPhotoByURL(id, urlStr)
				if err != nil {
					log.Printf("Error locating ingested photo %s: %v", urlStr, err)
					return
				}
				copyPhotoToMediaStore(h.store, photo.ID, urlStr)
			}(urlStr)
		}
	}

	writeJSON(w, http.StatusOK, summary)
}
