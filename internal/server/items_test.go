package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jcardarelli/bumped/internal/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testPNG is a byte slice carrying the PNG magic signature so content-type
// sniffing accepts it; the payload itself is irrelevant to the handlers.
var testPNG = append([]byte("\x89PNG\r\n\x1a\n"), bytes.Repeat([]byte{0}, 64)...)

func multipartPhotoBody(t *testing.T, fields map[string]string, fileName string, fileContent []byte) (*bytes.Buffer, string) {
	t.Helper()
	body := &bytes.Buffer{}
	writer := multipart.NewWriter(body)
	for key, value := range fields {
		require.NoError(t, writer.WriteField(key, value))
	}
	if fileName != "" {
		part, err := writer.CreateFormFile("file", fileName)
		require.NoError(t, err)
		_, err = part.Write(fileContent)
		require.NoError(t, err)
	}
	require.NoError(t, writer.Close())
	return body, writer.FormDataContentType()
}

func waitForPhotoPath(t *testing.T, restaurantStore *store.Store, photoID int) store.RestaurantPhoto {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var photo store.RestaurantPhoto
	var err error
	for time.Now().Before(deadline) {
		photo, err = restaurantStore.GetPhoto(photoID)
		if err == nil && photo.Path != "" {
			return photo
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatalf("photo %d never received a local copy (last photo: %+v, err: %v)", photoID, photo, err)
	return photo
}

func TestPhotoUploadAndServe(t *testing.T) {
	router, restaurantStore := newTestRouter(t)
	mediaDir := t.TempDir()
	restaurantStore.SetMediaDir(mediaDir)
	created := createTestRestaurant(t, router)

	// The client-supplied filename must be ignored in favor of a generated one.
	body, contentType := multipartPhotoBody(t, map[string]string{
		"caption": "Dining room",
		"source":  "test-agent",
	}, "ignored-name.exe", testPNG)

	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), contentType, body.Bytes(), nil)
	requireStatus(t, writer, http.StatusCreated)

	var photo store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photo))
	assert.Equal(t, created.ID, photo.RestaurantID)
	assert.Equal(t, "Dining room", photo.Caption)
	assert.Equal(t, "test-agent", photo.Source)
	assert.NotEmpty(t, photo.Path)
	assert.NotContains(t, photo.Path, "ignored-name")
	assert.FileExists(t, filepath.Join(mediaDir, photo.Path))

	// The stored bytes are served back with the sniffed content type.
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/photo/%d/image", photo.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Equal(t, "image/png", writer.Header().Get("Content-Type"))
	assert.True(t, bytes.Equal(testPNG, writer.Body.Bytes()))

	// Non-image uploads are rejected.
	body, contentType = multipartPhotoBody(t, nil, "notes.txt", []byte("just text"))
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), contentType, body.Bytes(), nil)
	requireStatus(t, writer, http.StatusBadRequest)

	// Deleting the photo removes the row and its file.
	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/photo/%d", photo.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.NoFileExists(t, filepath.Join(mediaDir, photo.Path))

	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/photo/%d", photo.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
}

func TestPhotoURLRedirectWhenNoLocalCopy(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	payload, _ := json.Marshal(map[string]string{"url": "https://example.com/dining.jpg", "caption": "From the web"})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	var photo store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photo))
	assert.Empty(t, photo.Path)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/photo/%d/image", photo.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusFound)
	assert.Equal(t, "https://example.com/dining.jpg", writer.Header().Get("Location"))
}

func TestPhotoURLCopiedInBackground(t *testing.T) {
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write(testPNG)
	}))
	defer source.Close()

	router, restaurantStore := newTestRouter(t)
	mediaDir := t.TempDir()
	restaurantStore.SetMediaDir(mediaDir)
	created := createTestRestaurant(t, router)

	payload, _ := json.Marshal(map[string]string{"url": source.URL + "/dining.jpg"})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	var photo store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photo))

	photo = waitForPhotoPath(t, restaurantStore, photo.ID)
	assert.FileExists(t, filepath.Join(mediaDir, photo.Path))

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/photo/%d/image", photo.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Equal(t, "image/png", writer.Header().Get("Content-Type"))
}

func TestPhotoValidation(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	// Neither url nor file.
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", []byte(`{"caption":"nothing"}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)

	// Non-http URLs are refused.
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", []byte(`{"url":"javascript:alert(1)"}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)

	// Unknown restaurant.
	writer = performRequest(router, http.MethodPost, "/api/v1/restaurant/99999/photos", "application/json", []byte(`{"url":"https://example.com/a.jpg"}`), nil)
	requireStatus(t, writer, http.StatusNotFound)

	// File uploads without MEDIA_DIR are refused with 501.
	body, contentType := multipartPhotoBody(t, nil, "a.png", testPNG)
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), contentType, body.Bytes(), nil)
	requireStatus(t, writer, http.StatusNotImplemented)

	// Listing photos of an unknown restaurant 404s; the image route 404s too.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/99999/photos", "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
	writer = performRequest(router, http.MethodGet, "/api/v1/photo/99999/image", "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
}

func TestReviewCRUD(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	payload, _ := json.Marshal(map[string]any{
		"author":     "Casey Kim",
		"rating":     4,
		"body":       "Exceptional tasting menu.",
		"source_url": "https://review.example/r/1",
	})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	var review store.RestaurantReview
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &review))
	assert.Equal(t, created.ID, review.RestaurantID)
	assert.Equal(t, 4, review.Rating)

	// Form encoding works too, with a string rating.
	form := "author=Sam&rating=5&body=Great"
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/x-www-form-urlencoded", []byte(form), nil)
	requireStatus(t, writer, http.StatusCreated)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var reviews []store.RestaurantReview
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &reviews))
	assert.Len(t, reviews, 2)

	// Validation: missing author, bad rating, bad source URL.
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", []byte(`{"body":"no author"}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", []byte(`{"author":"A","body":"B","rating":6}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", []byte(`{"author":"A","body":"B","source_url":"ftp://example.com"}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)

	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/review/%d", review.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/review/%d", review.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
}

func TestMetadataUpsertAndDelete(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	payload, _ := json.Marshal(map[string]string{"key": "parking", "value": "street only"})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusOK)

	var metadata store.RestaurantMetadata
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &metadata))

	// Upserting the same key replaces the value instead of adding a row.
	payload, _ = json.Marshal(map[string]string{"key": "parking", "value": "lot after 6pm"})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusOK)
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &metadata))
	assert.Equal(t, "lot after 6pm", metadata.Value)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var metadatas []store.RestaurantMetadata
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &metadatas))
	assert.Len(t, metadatas, 1)

	// A missing key is a 400.
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "application/json", []byte(`{"value":"orphan"}`), nil)
	requireStatus(t, writer, http.StatusBadRequest)

	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/metadata/%d", metadata.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/metadata/%d", metadata.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
}

func TestDeleteRestaurantRemovesCollectedData(t *testing.T) {
	router, restaurantStore := newTestRouter(t)
	mediaDir := t.TempDir()
	restaurantStore.SetMediaDir(mediaDir)
	created := createTestRestaurant(t, router)

	body, contentType := multipartPhotoBody(t, map[string]string{"caption": "Room"}, "room.png", testPNG)
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), contentType, body.Bytes(), nil)
	requireStatus(t, writer, http.StatusCreated)
	var photo store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photo))
	storedFile := filepath.Join(mediaDir, photo.Path)
	assert.FileExists(t, storedFile)

	payload, _ := json.Marshal(map[string]string{"author": "Casey", "body": "Nice."})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	payload, _ = json.Marshal(map[string]string{"key": "parking", "value": "street"})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusOK)

	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/restaurant/delete/%d", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)

	// The restaurant and everything collected for it are gone.
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)
	photos, err := restaurantStore.ListPhotos(created.ID)
	require.NoError(t, err)
	assert.Empty(t, photos)
	reviews, err := restaurantStore.ListReviews(created.ID)
	require.NoError(t, err)
	assert.Empty(t, reviews)
	metadatas, err := restaurantStore.ListMetadata(created.ID)
	require.NoError(t, err)
	assert.Empty(t, metadatas)

	// The stored photo file was cleaned up too.
	_, err = os.Stat(storedFile)
	assert.True(t, os.IsNotExist(err), "photo file should be removed with the restaurant: %v", err)
}

func TestDetailPageRendersCollectedData(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	payload, _ := json.Marshal(map[string]string{"url": "https://example.com/room.jpg", "caption": "The room"})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	payload, _ = json.Marshal(map[string]any{"author": "Casey", "rating": 5, "body": "Superb."})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusCreated)

	payload, _ = json.Marshal(map[string]string{"key": "parking", "value": "validated"})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/metadata", created.ID), "application/json", payload, nil)
	requireStatus(t, writer, http.StatusOK)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	html := writer.Body.String()
	assert.Contains(t, html, `<img src="/api/v1/photo/`)
	assert.Contains(t, html, "The room")
	assert.Contains(t, html, "Casey")
	assert.Contains(t, html, "Superb.")
	assert.Contains(t, html, "<dt>parking</dt>")
	assert.Contains(t, html, "<dd>validated</dd>")
}

func TestPhotoIngestIsIdempotentByURL(t *testing.T) {
	router, restaurantStore := newTestRouter(t)
	created := createTestRestaurant(t, router)

	first, _ := json.Marshal(map[string]string{"url": "https://example.com/dining.jpg", "caption": "From the web"})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", first, nil)
	requireStatus(t, writer, http.StatusCreated)
	var photo store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photo))

	// Re-ingesting the same URL returns the stored row instead of adding a
	// duplicate, and fills fields that were still blank.
	retry, _ := json.Marshal(map[string]string{"url": "https://example.com/dining.jpg", "source": "agent-x"})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "application/json", retry, nil)
	requireStatus(t, writer, http.StatusOK)
	var retried store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &retried))
	assert.Equal(t, photo.ID, retried.ID)
	assert.Equal(t, "From the web", retried.Caption)
	assert.Equal(t, "agent-x", retried.Source)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var photos []store.RestaurantPhoto
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photos))
	assert.Len(t, photos, 1)

	// Uploads without a URL have no natural key: repeated uploads of the
	// same bytes are allowed to create separate rows.
	mediaDir := t.TempDir()
	restaurantStore.SetMediaDir(mediaDir)
	for range 2 {
		body, contentType := multipartPhotoBody(t, nil, "a.png", testPNG)
		writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), contentType, body.Bytes(), nil)
		requireStatus(t, writer, http.StatusCreated)
	}
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/photos", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &photos))
	assert.Len(t, photos, 3)
}

func TestReviewIngestIsIdempotentBySource(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	first, _ := json.Marshal(map[string]any{
		"author":     "Casey Kim",
		"rating":     4,
		"body":       "Exceptional tasting menu.",
		"source_url": "https://review.example/r/1",
	})
	writer := performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", first, nil)
	requireStatus(t, writer, http.StatusCreated)
	var review store.RestaurantReview
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &review))

	// Re-ingesting the same (source_url, author) keeps the stored row and
	// its populated fields; only unset fields get filled.
	retry, _ := json.Marshal(map[string]any{
		"author":     "Casey Kim",
		"body":       "A contradicting rewrite.",
		"source_url": "https://review.example/r/1",
	})
	writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", retry, nil)
	requireStatus(t, writer, http.StatusOK)
	var retried store.RestaurantReview
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &retried))
	assert.Equal(t, review.ID, retried.ID)
	assert.Equal(t, "Exceptional tasting menu.", retried.Body)
	assert.Equal(t, 4, retried.Rating)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var reviews []store.RestaurantReview
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &reviews))
	assert.Len(t, reviews, 1)

	// Reviews without a source URL always insert.
	anon, _ := json.Marshal(map[string]string{"author": "Anonymous", "body": "No attribution."})
	for range 2 {
		writer = performRequest(router, http.MethodPost, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "application/json", anon, nil)
		requireStatus(t, writer, http.StatusCreated)
	}
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/reviews", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &reviews))
	assert.Len(t, reviews, 3)
}
