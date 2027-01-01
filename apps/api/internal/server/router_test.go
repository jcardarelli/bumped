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

	"github.com/jcardarelli/bumped/libs/embed"
	"github.com/jcardarelli/bumped/libs/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestRouter(t *testing.T) (http.Handler, *store.Store) {
	t.Helper()

	restaurantStore, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { restaurantStore.Close() })

	router, err := NewRouter(restaurantStore)
	if err != nil {
		t.Fatalf("new router: %v", err)
	}
	return router, restaurantStore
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

func createTestRestaurant(t *testing.T, router http.Handler) store.Restaurant {
	t.Helper()
	form := url.Values{
		"name":    {"Alinea"},
		"stars":   {"3"},
		"address": {"1723 N Halsted St"},
		"chef":    {"Grant Achatz"},
		"state":   {"IL"},
		"website": {"https://www.alinearestaurant.com"},
		"info":    {"Chicago tasting menu"},
		"phone":   {"+1 312-475-2755"},
	}
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusCreated)

	var created store.Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created restaurant: %v", err)
	}
	return created
}

func TestPingAndRoot(t *testing.T) {
	router, _ := newTestRouter(t)

	writer := performRequest(router, http.MethodGet, "/ping", "", nil, nil)
	assert.Equal(t, http.StatusOK, writer.Code)
	assert.Equal(t, "pong", writer.Body.String())

	writer = performRequest(router, http.MethodGet, "/", "", nil, nil)
	assert.Equal(t, http.StatusFound, writer.Code)
	assert.Equal(t, "/api/v1/restaurants", writer.Header().Get("Location"))
}

func TestRestaurantCRUD(t *testing.T) {
	router, _ := newTestRouter(t)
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
	// html/template escapes "+" as "&#43;"; match the stable digits.
	assert.Contains(t, writer.Body.String(), "312-475-2755")

	// Partial update: URL ID is authoritative and omitted fields are preserved.
	form := url.Values{"updateId": {"99999"}, "updateName": {"Updated Alinea"}, "updatePhone": {"+1 312-555-0199"}}
	writer = performRequest(router, http.MethodPatch, fmt.Sprintf("/api/v1/restaurant/update/%d", created.ID), "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusOK)

	var updated store.Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &updated); err != nil {
		t.Fatalf("decode updated restaurant: %v", err)
	}
	assert.Equal(t, created.ID, updated.ID)
	assert.Equal(t, "Updated Alinea", updated.Name)
	assert.Equal(t, "+1 312-555-0199", updated.Phone)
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

// TestGetRestaurantsJSONNegotiation covers content negotiation on the read
// endpoints: Accept preferring application/json yields JSON; browser-style
// Accept headers (and no header at all) keep the HTML pages.
func TestGetRestaurantsJSONNegotiation(t *testing.T) {
	router, _ := newTestRouter(t)
	created := createTestRestaurant(t, router)

	// List as JSON.
	writer := performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, map[string]string{"Accept": "application/json"})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "application/json")
	var listed []store.Restaurant
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &listed))
	require.Len(t, listed, 1)
	assert.Equal(t, created.Name, listed[0].Name)

	// Empty list must serialize as [] rather than null.
	router2, _ := newTestRouter(t)
	writer = performRequest(router2, http.MethodGet, "/api/v1/restaurants", "", nil, map[string]string{"Accept": "application/json"})
	requireStatus(t, writer, http.StatusOK)
	assert.JSONEq(t, "[]", writer.Body.String())

	// Detail as JSON.
	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, map[string]string{"Accept": "application/json"})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "application/json")
	var got store.Restaurant
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &got))
	assert.Equal(t, created.ID, got.ID)
	assert.Equal(t, created.Chef, got.Chef)

	// Browser-style Accept keeps HTML on both routes.
	browserAccept := "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8"
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, map[string]string{"Accept": browserAccept})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "text/html")

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d", created.ID), "", nil, map[string]string{"Accept": browserAccept})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "text/html")

	// Missing Accept header also means HTML.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "text/html")

	// Search negotiates the same way.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=Alinea", "", nil, map[string]string{"Accept": "application/json"})
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "application/json")
	var found []store.Restaurant
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &found))
	require.Len(t, found, 1)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=nothing-matches-xyz", "", nil, map[string]string{"Accept": "application/json"})
	requireStatus(t, writer, http.StatusOK)
	assert.JSONEq(t, "[]", writer.Body.String())

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=Alinea", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Header().Get("Content-Type"), "text/html")
}

func TestCreateJSON(t *testing.T) {
	router, _ := newTestRouter(t)
	body := []byte(`{"name":"Le Bernardin","stars":3,"address":"155 W 51st St","chef":"Eric Ripert","state":"NY","website":"https://example.com","info":"Seafood","phone":"+1 212-555-0100"}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	var created store.Restaurant
	if err := json.Unmarshal(writer.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created restaurant: %v", err)
	}
	assert.Equal(t, "Le Bernardin", created.Name)
	assert.Equal(t, 3, created.Stars)
	assert.Equal(t, "+1 212-555-0100", created.Phone)
}

func TestInvalidInputsReturn4xxWithoutPoisoningDB(t *testing.T) {
	router, _ := newTestRouter(t)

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

func TestMissingListFieldsAreStoredAsEmptyStrings(t *testing.T) {
	router, database := newTestRouter(t)

	// JSON create without list fields.
	body := []byte(`{"name":"JSON Place","stars":1,"address":"1 Main St","chef":"Chef One"}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	// Form create without list fields.
	form := url.Values{"name": {"Form Place"}, "stars": {"2"}, "address": {"2 Main St"}, "chef": {"Chef Two"}}
	writer = performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusCreated)

	for _, id := range []int{1, 2} {
		var hours, staff, photos, menus string
		err := database.DB().QueryRow("SELECT hours, staff, photos, menus FROM restaurants WHERE id = ?", id).Scan(&hours, &staff, &photos, &menus)
		require.NoError(t, err)
		assert.Equal(t, "", hours, "hours for id %d", id)
		assert.Equal(t, "", staff, "staff for id %d", id)
		assert.Equal(t, "", photos, "photos for id %d", id)
		assert.Equal(t, "", menus, "menus for id %d", id)
	}
}

func TestUpdateWithoutListFieldsPreservesStoredLists(t *testing.T) {
	router, database := newTestRouter(t)

	body := []byte(`{"name":"List Place","stars":1,"address":"3 Main St","chef":"Chef Three","staff":["Alice"],"photos":["a.jpg"],"menus":["dinner.pdf"]}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	// A form update that omits the list fields must not overwrite them.
	form := url.Values{"updateName": {"Renamed Place"}}
	writer = performRequest(router, http.MethodPatch, "/api/v1/restaurant/update/1", "application/x-www-form-urlencoded", []byte(form.Encode()), nil)
	requireStatus(t, writer, http.StatusOK)

	var staff, photos, menus string
	err := database.DB().QueryRow("SELECT staff, photos, menus FROM restaurants WHERE id = 1").Scan(&staff, &photos, &menus)
	require.NoError(t, err)
	assert.JSONEq(t, `["Alice"]`, staff)
	assert.JSONEq(t, `["a.jpg"]`, photos)
	assert.JSONEq(t, `["dinner.pdf"]`, menus)

	// The updated restaurant still decodes its lists.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), "Renamed Place")
}

func TestExplicitEmptyListClearsStoredList(t *testing.T) {
	router, database := newTestRouter(t)

	body := []byte(`{"name":"Clear Place","stars":1,"address":"4 Main St","chef":"Chef Four","staff":["Alice"]}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	body = []byte(`{"staff":[],"photos":[],"menus":[]}`)
	writer = performRequest(router, http.MethodPatch, "/api/v1/restaurant/update/1", "application/json", body, nil)
	requireStatus(t, writer, http.StatusOK)

	// An explicitly cleared list must serialize as [], not null: the empty
	// string stored in SQLite round-trips to nil, so the update response has
	// to carry the in-memory (cleared) values.
	assert.Contains(t, writer.Body.String(), `"staff":[]`)
	assert.Contains(t, writer.Body.String(), `"photos":[]`)
	assert.Contains(t, writer.Body.String(), `"menus":[]`)
	assert.NotContains(t, writer.Body.String(), `"staff":null`)

	var staff string
	require.NoError(t, database.DB().QueryRow("SELECT staff FROM restaurants WHERE id = 1").Scan(&staff))
	assert.Equal(t, "", staff)
}

func TestRestaurantDetailPageShowsDetailFields(t *testing.T) {
	router, _ := newTestRouter(t)

	body := []byte(`{"name":"Detail Cafe","stars":2,"address":"9 Elm St","chef":"Chef Lin","hours":"Tue-Sun 5-10pm","staff":["Alice","Bob"],"photos":["room.jpg"],"menus":["dinner.pdf"]}`)
	writer := performRequest(router, http.MethodPost, "/api/v1/restaurant/create", "application/json", body, nil)
	requireStatus(t, writer, http.StatusCreated)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	page := writer.Body.String()
	assert.Contains(t, page, "Tue-Sun 5-10pm")
	assert.Contains(t, page, "Alice")
	assert.Contains(t, page, "Bob")
	assert.Contains(t, page, "dinner.pdf")

	// Photos render from the collected-data tables rather than the legacy
	// string list, so a typed photo is what shows up on the page.
	photoBody, _ := json.Marshal(map[string]string{"url": "https://example.com/room.jpg", "caption": "The room"})
	writer = performRequest(router, http.MethodPost, "/api/v1/restaurant/1/photos", "application/json", photoBody, nil)
	requireStatus(t, writer, http.StatusCreated)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	page = writer.Body.String()
	assert.Contains(t, page, `<img src="/api/v1/photo/`)
	assert.Contains(t, page, "The room")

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

func TestSearchRestaurantsEndpoint(t *testing.T) {
	router, restaurantStore := newTestRouter(t)

	createTestRestaurant(t, router) // Alinea; info "Chicago tasting menu"
	_, err := restaurantStore.Create(store.Restaurant{
		Name: "Seafood Tower", Address: "9 Bay St", Chef: "Ana", State: "CA",
		Info: "oyster bar and tasting counter",
	})
	require.NoError(t, err)

	// The list page carries the search form.
	writer := performRequest(router, http.MethodGet, "/api/v1/restaurants", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Contains(t, writer.Body.String(), `action="/api/v1/restaurants/search"`)

	// Single match.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=Alinea", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	body := writer.Body.String()
	assert.Contains(t, body, "Alinea")
	assert.Contains(t, body, "1 result")
	assert.NotContains(t, body, "Seafood Tower")

	// Multiple matches share one ranked page.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=tasting", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	body = writer.Body.String()
	assert.Contains(t, body, "2 results")
	assert.Contains(t, body, "Alinea")
	assert.Contains(t, body, "Seafood Tower")

	// Limit caps the number of rendered rows.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=tasting&limit=1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.Equal(t, 1, strings.Count(writer.Body.String(), ">View</a>"), "limit=1 must render exactly one row")

	// No matches still renders the page.
	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=xyzzy", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	body = writer.Body.String()
	assert.Contains(t, body, "0 results")
	assert.NotContains(t, body, "Alinea")

	// Missing or blank query is a 400.
	for _, target := range []string{"/api/v1/restaurants/search", "/api/v1/restaurants/search?q=", "/api/v1/restaurants/search?q=%20%20"} {
		writer = performRequest(router, http.MethodGet, target, "", nil, nil)
		requireStatus(t, writer, http.StatusBadRequest)
		assert.Contains(t, writer.Body.String(), "q is required")
	}

	// Invalid limits are a 400.
	for _, limit := range []string{"abc", "0", "-1", "101"} {
		writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=Alinea&limit="+limit, "", nil, nil)
		requireStatus(t, writer, http.StatusBadRequest)
	}
}

func TestSearchRestaurantsEndpointModes(t *testing.T) {
	router, restaurantStore := newTestRouter(t)

	seafood, err := restaurantStore.Create(store.Restaurant{Name: "Seafood Tower", Address: "a", Chef: "c", Info: "raw fish counter"})
	require.NoError(t, err)
	pasta, err := restaurantStore.Create(store.Restaurant{Name: "Pasta Palace", Address: "b", Chef: "c", Info: "handmade noodles"})
	require.NoError(t, err)

	t.Run("semantic without configuration is 503", func(t *testing.T) {
		writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=tower&mode=semantic", "", nil, nil)
		requireStatus(t, writer, http.StatusServiceUnavailable)
		assert.Contains(t, writer.Body.String(), "not configured")
	})

	t.Run("hybrid degrades to keyword-only without configuration", func(t *testing.T) {
		writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=tower&mode=hybrid", "", nil, nil)
		requireStatus(t, writer, http.StatusOK)
		body := writer.Body.String()
		assert.Contains(t, body, "Seafood Tower")
		assert.NotContains(t, body, "Pasta Palace")
	})

	t.Run("invalid mode is 400", func(t *testing.T) {
		writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=tower&mode=bogus", "", nil, nil)
		requireStatus(t, writer, http.StatusBadRequest)
		assert.Contains(t, writer.Body.String(), "mode must be")
	})

	t.Run("semantic recall reaches beyond keywords once configured", func(t *testing.T) {
		restaurantStore.SetEmbedder(embed.NewStatic("test-model", map[string][]float32{
			"tower":   {1, 0, 0},
			"noodles": {0.9, 0.1, 0},
		}))
		require.NoError(t, restaurantStore.SaveEmbedding(seafood.ID, "test-model", []float32{1, 0, 0}))
		require.NoError(t, restaurantStore.SaveEmbedding(pasta.ID, "test-model", []float32{0.9, 0.1, 0}))

		// "noodles tower" embeds to the noodles vector; no document contains
		// both keywords, so keyword recall is empty and semantic ordering
		// drives the page: Pasta Palace (exact vector match) first.
		writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=noodles+tower&mode=semantic", "", nil, nil)
		requireStatus(t, writer, http.StatusOK)
		body := writer.Body.String()
		assert.Contains(t, body, "Pasta Palace")
		assert.Contains(t, body, "Seafood Tower")
		assert.Less(t, strings.Index(body, "Pasta Palace"), strings.Index(body, "Seafood Tower"))

		// The default mode is hybrid, which fuses the same recall here.
		writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/search?q=noodles+tower", "", nil, nil)
		requireStatus(t, writer, http.StatusOK)
		body = writer.Body.String()
		assert.Less(t, strings.Index(body, "Pasta Palace"), strings.Index(body, "Seafood Tower"))
	})
}
