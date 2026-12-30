package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/jcardarelli/bumped/internal/media"
	"github.com/jcardarelli/bumped/internal/store"
)

// photoUploadMaxMemory caps how much of a multipart upload is buffered in
// memory; larger files spill to temporary disk storage managed by net/http.
const photoUploadMaxMemory = 10 << 20

type jsonPhotoFields struct {
	URL     *string `json:"url"`
	Caption *string `json:"caption"`
	Source  *string `json:"source"`
}

// listRestaurantPhotos returns a restaurant's photos as JSON.
func (h *restaurantHandler) listRestaurantPhotos(w http.ResponseWriter, r *http.Request) {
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

	photos, err := h.store.ListPhotos(id)
	if err != nil {
		log.Println("Error listing photos:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, photos)
}

// createRestaurantPhoto adds a photo to a restaurant. The image arrives
// either as an uploaded file (multipart field "file") or as a source URL;
// when both are present the file becomes the stored copy and the URL is
// kept as provenance. With MEDIA_DIR configured, URL-only photos kick off a
// best-effort background download so every frontend eventually gets bytes
// from Bumped itself instead of depending on the remote host.
func (h *restaurantHandler) createRestaurantPhoto(w http.ResponseWriter, r *http.Request) {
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

	var urlStr, caption, source, path string
	contentType := strings.ToLower(r.Header.Get("Content-Type"))
	switch {
	case strings.HasPrefix(contentType, "multipart/form-data"):
		if err := r.ParseMultipartForm(photoUploadMaxMemory); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid multipart body")
			return
		}
		urlStr = postFormString(r.PostForm, "url")
		caption = postFormString(r.PostForm, "caption")
		source = postFormString(r.PostForm, "source")

		if files := r.MultipartForm.File["file"]; len(files) > 0 {
			mediaDir := h.store.MediaDir()
			if mediaDir == "" {
				writeJSONError(w, http.StatusNotImplemented, "photo uploads require MEDIA_DIR to be set")
				return
			}
			opened, err := files[0].Open()
			if err != nil {
				log.Println("Error opening photo upload:", err)
				writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
				return
			}
			data, err := io.ReadAll(io.LimitReader(opened, media.MaxImageBytes+1))
			opened.Close()
			if err != nil {
				log.Println("Error reading photo upload:", err)
				writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
				return
			}
			if len(data) > media.MaxImageBytes {
				writeJSONError(w, http.StatusBadRequest, fmt.Sprintf("image exceeds the %d byte limit", media.MaxImageBytes))
				return
			}
			savedPath, _, err := media.SaveBytes(mediaDir, data)
			if err != nil {
				if errors.Is(err, media.ErrUnsupportedType) {
					writeJSONError(w, http.StatusBadRequest, err.Error())
					return
				}
				log.Println("Error storing photo upload:", err)
				writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
				return
			}
			path = savedPath
		}
	case strings.HasPrefix(contentType, "application/json"):
		r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
		var payload jsonPhotoFields
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			writeJSONError(w, http.StatusBadRequest, "invalid JSON body")
			return
		}
		urlStr = optionalValue(payload.URL)
		caption = optionalValue(payload.Caption)
		source = optionalValue(payload.Source)
	default:
		// Form parse errors are tolerated, matching the restaurant handlers:
		// the required-field checks below produce the 400.
		_ = r.ParseForm()
		urlStr = postFormString(r.PostForm, "url")
		caption = postFormString(r.PostForm, "caption")
		source = postFormString(r.PostForm, "source")
	}

	if urlStr != "" {
		if err := media.CheckURL(urlStr); err != nil {
			writeJSONError(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if urlStr == "" && path == "" {
		writeJSONError(w, http.StatusBadRequest, "either url or file is required")
		return
	}

	// Ingestion is idempotent per source URL: a repeated URL returns the
	// stored row (200) instead of inserting a duplicate (201), so retried
	// agent ingests converge.
	photo, created, err := h.store.CreatePhoto(store.RestaurantPhoto{
		RestaurantID: id,
		URL:          urlStr,
		Path:         path,
		Caption:      caption,
		Source:       source,
	})
	if err != nil {
		log.Println("Error inserting photo:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	status := http.StatusOK
	if created {
		status = http.StatusCreated
		if urlStr != "" && path == "" && h.store.MediaDir() != "" {
			go copyPhotoToMediaStore(h.store, photo.ID, urlStr)
		}
	} else if path != "" && photo.Path != path {
		// The row already existed and the merge policy keeps the stored
		// copy, so this file belongs to no row: remove it rather than leak
		// it under MEDIA_DIR. photo.Path == path means the merge instead
		// adopted the uploaded file as the row's stored copy, so it stays;
		// generated names are unique per write, so the comparison is exact.
		h.store.DeleteMediaFile(path)
	}
	writeJSON(w, status, photo)
}

// copyPhotoToMediaStore downloads a URL-only photo in the background, the
// same best-effort pattern as embedding: failures are logged, never surfaced
// to the request that triggered them, and a deleted row is ignored.
func copyPhotoToMediaStore(s *store.Store, photoID int, url string) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("panic copying photo %d: %v", photoID, p)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	relPath, _, err := media.SaveURL(ctx, s.MediaDir(), url)
	if err != nil {
		log.Printf("Error copying photo %d from %s: %v", photoID, url, err)
		return
	}
	// Best-effort overwrite: if a concurrent file upload was merged into this row while the download ran, this orphans the uploaded file (known benign race).
	if err := s.SetPhotoPath(photoID, relPath); err != nil && !errors.Is(err, store.ErrNotFound) {
		log.Printf("Error saving photo path for photo %d: %v", photoID, err)
	}
}

// getPhotoImage serves a photo's bytes so every frontend — web pages, CLI
// tools, terminal clients that render inline images — has one stable origin.
// When Bumped stores a local copy it is served directly; otherwise the
// request redirects to the photo's source URL.
func (h *restaurantHandler) getPhotoImage(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	photo, err := h.store.GetPhoto(id)
	if errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Photo not found")
		return
	} else if err != nil {
		log.Println("Error retrieving photo:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}

	if photo.Path != "" {
		if full, err := media.FullPath(h.store.MediaDir(), photo.Path); err == nil {
			if info, statErr := os.Stat(full); statErr == nil && !info.IsDir() {
				http.ServeFile(w, r, full)
				return
			}
		}
		// The stored file is missing (orphaned); fall through to the URL.
	}
	if photo.URL != "" {
		http.Redirect(w, r, photo.URL, http.StatusFound)
		return
	}
	writeJSONError(w, http.StatusNotFound, "Photo has no stored image or source URL")
}

// deletePhoto removes a photo row and its stored file.
func (h *restaurantHandler) deletePhoto(w http.ResponseWriter, r *http.Request) {
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeJSONError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := h.store.DeletePhoto(id); errors.Is(err, store.ErrNotFound) {
		writeJSONError(w, http.StatusNotFound, "Photo not found")
		return
	} else if err != nil {
		log.Println("Error deleting photo:", err)
		writeJSONError(w, http.StatusInternalServerError, "Internal Server Error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": id, "deleted": true})
}
