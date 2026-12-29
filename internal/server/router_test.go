package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func newTestRouter(t *testing.T) *gin.Engine {
	t.Helper()
	gin.SetMode(gin.TestMode)

	database, err := OpenDatabase(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { database.Close() })

	router, err := NewRouter(database)
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	return router
}

func requireStatus(t *testing.T, writer *httptest.ResponseRecorder, want int) {
	t.Helper()
	if writer.Code != want {
		t.Fatalf("status = %d, want %d; body: %s", writer.Code, want, writer.Body.String())
	}
}

func performRequest(router http.Handler, method, target, contentType string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, bytes.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	writer := httptest.NewRecorder()
	router.ServeHTTP(writer, req)
	return writer
}

func createTestRestaurant(t *testing.T, router http.Handler) Restaurant {
	t.Helper()
	form := url.Values{
		"name":    {"Alinea"},
		"stars":   {"3"},
		"address": {"1723 N Halsted St"},
		"chef":    {"Grant Achatz"},
		"state":   {"IL"},
		"website": {"https://www.alinearestaurant.com"},
		"info":    {"Chicago tasting menu"},
	}
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusCreated)

	var created Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created restaurant: %v", err)
	}
	return created
}

func TestPingAndRoot(t *testing.T) {
	router := newTestRouter(t)

	writer := performRequest(router, http.MethodGet, "/ping", "", nil, nil)
	assert.Equal(t, http.StatusOK, writer.Code)
	assert.Equal(t, "pong", writer.Body.String())

	writer = performRequest(router, http.MethodGet, "/", "", nil, nil)
	assert.Equal(t, http.StatusFound, writer.Code)
	assert.Equal(t, "/api/v1/restaurants", writer.Header().Get("Location"))
}

func TestRestaurantCRUD(t *testing.T) {
	router := newTestRouter(t)
	created := createTestRestaurant(t, router)
	assert.Positive(t, created.ID)

	writer := performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), "Alinea")
	assert.Contains(t, writer.Body.String(), "htmx.org")
	assert.NotContains(t, writer.Body.String(), "http://localhost:8083")

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), "Grant Achatz")
	assert.Contains(t, writer.Body.String(), "Chicago tasting menu")

	// Partial update: URL ID is authoritative and omitted fields are preserved.
	form := url.Values{"updateId": {"99999"}, "updateName": {"Updated Alinea"}}
	writer = performRequest(router, http.MethodPatch, fmt.Sprintf("/api/v1/restaurant/update/%d", created.ID), "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusOK)

	var updated Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated restaurant: %v", err)
	}
	assert.Equal(t, created.ID, updated.ID)
	assert.Equal(t, "Updated Alinea", updated.Name)
	assert.Equal(t, created.Chef, updated.Chef)
	assert.Equal(t, created.Info, updated.Info)

	// htmx update returns a table row fragment.
	form = url.Values{"updateStars": {"2"}}
	writer = performRequest(router, http.MethodPatch, fmt.Sprintf("/api/v1/restaurant/update/%d", created.ID), "application/x-www-form-urlencoded", []byte(form.Encode()), map[string]string{"HX-Request": "true"})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), "<tr>")
	assert.Contains(t, writer.Body.String(), `value="2"`)

	writer = performRequest(router, http.MethodDelete, fmt.Sprintf("/api/v1/restaurant/delete/%d", created.ID), "", nil, map[string]string{"HX-Request": "true"})
	requireStatus(t, writer, http.StatusOK)
	assert.Empty(t, writer.Body.String())

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, nil)
	assert.Equal(t, http.StatusNotFound, writer.Code)
}

func TestCreateJSON(t *testing.T) {
	router := newTestRouter(t)
	body := []byte(`{"name":"Le Bernardin","stars":3,"address":"155 W 51st St","chef":"Eric Ripert","state":"NY","website":"https://example.com","info":"Seafood"}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	var created Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created restaurant: %v", err)
	}
	assert.Equal(t, "Le Bernardin", created.Name)
	assert.Equal(t, 3, created.Stars)
}

func TestInvalidInputsReturn4xxWithoutPoisoningDB(t *testing.T) {
	router := newTestRouter(t)

	for _, stars := range []string{"abc", "-1", "4", ""} {
		form := url.Values{"name": {"Bad Stars"}, "stars": {stars}, "address": {"1 Main St"}, "chef": {"Chef"}}
		writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
		assert.Equal(t, http.StatusBadRequest, writer.Code, "stars=%q", stars)
	}

	for _, field := range []string{"name", "address", "chef"} {
		form := url.Values{"name": {"Valid"}, "stars": {"1"}, "address": {"1 Main St"}, "chef": {"Chef"}}
		form.Set(field, "   ")
		writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
		assert.Equal(t, http.StatusBadRequest, writer.Code, field)
	}

	// Malformed JSON and invalid IDs also return 400 rather than crashing or 500ing.
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", []byte(`{"name":`), nil)
	assert.Equal(t, http.StatusBadRequest, writer.Code)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/not-a-number", "", nil, nil)
	assert.Equal(t, http.StatusBadRequest, writer.Code)

	// Blank update fields and nonexistent IDs must not kill the process.
	created := createTestRestaurant(t, router)
	form := url.Values{"updateName": {""}}
	writer = performRequest(router, http.MethodPatch, fmt.Sprintf("/api/v1/restaurant/update/%d", created.ID), "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	assert.Equal(t, http.StatusBadRequest, writer.Code)

	form = url.Values{"updateName": {"Still Alive"}}
	writer = performRequest(router, http.MethodPatch, "/api/v1/restaurant/update/99999", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	assert.Equal(t, http.StatusNotFound, writer.Code)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.False(t, strings.Contains(writer.Body.String(), "Bad Stars"))

	// Invalid stars on update cannot corrupt an existing row.
	form = url.Values{"updateStars": {"abc"}}
	writer = performRequest(router, http.MethodPatch, fmt.Sprintf("/api/v1/restaurant/update/%d", created.ID), "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	assert.Equal(t, http.StatusBadRequest, writer.Code)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, nil)
	assert.Equal(t, http.StatusOK, writer.Code)
}

func TestRestaurantDetailPageShowsDetailFields(t *testing.T) {
	router := newTestRouter(t)

	body := []byte(`{"name":"Detail Cafe","stars":2,"address":"9 Elm St","chef":"Chef Lin","hours":"Tue-Sun 5-10pm","staff":["Alice","Bob"],"photos":["room.jpg"],"menus":["dinner.pdf"]}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	page := writer.Body.String()
	assert.Contains(t, page, "Tue-Sun 5-10pm")
	assert.Contains(t, page, "Alice")
	assert.Contains(t, page, "Bob")
	assert.Contains(t, page, "room.jpg")
	assert.Contains(t, page, "dinner.pdf")

	// Restaurants without the detail fields should not render their sections.
	plain := createTestRestaurant(t, router)
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", plain.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	page = writer.Body.String()
	assert.NotContains(t, page, "<h2>Hours</h2>")
	assert.NotContains(t, page, "<h2>Staff</h2>")
	assert.NotContains(t, page, "<h2>Photos</h2>")
	assert.NotContains(t, page, "<h2>Menus</h2>")
}
