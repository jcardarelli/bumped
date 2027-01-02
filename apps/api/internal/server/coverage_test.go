package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/jcardarelli/bumped/libs/store"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCoverageEndpoint(t *testing.T) {
	router, restaurantStore := newTestRouter(t)
	created := createTestRestaurant(t, router)

	// A restaurant with nothing collected reports zero counts and empty
	// last-collected timestamps, not an error.
	writer := performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/coverage", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var empty store.RestaurantCoverage
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &empty))
	assert.Equal(t, created.ID, empty.RestaurantID)
	assert.Equal(t, store.KindCoverage{}, empty.Photos)
	assert.Equal(t, store.KindCoverage{}, empty.Reviews)
	assert.Equal(t, store.KindCoverage{}, empty.Metadata)

	photo, _, err := restaurantStore.CreatePhoto(store.RestaurantPhoto{RestaurantID: created.ID, URL: "https://example.com/a.jpg"})
	require.NoError(t, err)
	_, _, err = restaurantStore.CreateReview(store.RestaurantReview{RestaurantID: created.ID, Author: "Casey", Body: "Great"})
	require.NoError(t, err)
	_, err = restaurantStore.UpsertMetadata(created.ID, "collected_by", "test")
	require.NoError(t, err)

	writer = performRequest(router, http.MethodGet, fmt.Sprintf("/api/v1/restaurant/%d/coverage", created.ID), "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var coverage store.RestaurantCoverage
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &coverage))
	assert.Equal(t, store.KindCoverage{Count: 1, LastCollectedAt: photo.CreatedAt}, coverage.Photos)
	assert.Equal(t, 1, coverage.Reviews.Count)
	assert.NotEmpty(t, coverage.Reviews.LastCollectedAt)
	assert.Equal(t, 1, coverage.Metadata.Count)
	assert.NotEmpty(t, coverage.Metadata.LastCollectedAt)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/999999/coverage", "", nil, nil)
	requireStatus(t, writer, http.StatusNotFound)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurant/abc/coverage", "", nil, nil)
	requireStatus(t, writer, http.StatusBadRequest)
}

func TestGapsEndpoint(t *testing.T) {
	router, restaurantStore := newTestRouter(t)
	created := createTestRestaurant(t, router)
	other, err := restaurantStore.Create(store.Restaurant{Name: "Second", Stars: 1, Address: "2 St", Chef: "Chef", State: "IL"})
	require.NoError(t, err)

	// The seeded restaurant has a review, the created one does not, so
	// the emptiest-first ranking puts the created one first.
	_, _, err = restaurantStore.CreateReview(store.RestaurantReview{RestaurantID: other.ID, Author: "Casey", Body: "Great"})
	require.NoError(t, err)

	writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/gaps?kind=reviews", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	var gaps []store.RestaurantGap
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &gaps))
	require.Len(t, gaps, 2)
	assert.Equal(t, created.ID, gaps[0].RestaurantID)
	assert.Equal(t, 0, gaps[0].Count)
	assert.Empty(t, gaps[0].LastCollectedAt)
	assert.Equal(t, other.ID, gaps[1].RestaurantID)
	assert.Equal(t, 1, gaps[1].Count)

	writer = performRequest(router, http.MethodGet, "/api/v1/restaurants/gaps?kind=reviews&limit=1", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	gaps = nil
	require.NoError(t, json.Unmarshal(writer.Body.Bytes(), &gaps))
	require.Len(t, gaps, 1)
	assert.Equal(t, created.ID, gaps[0].RestaurantID)
}

func TestGapsEndpointValidation(t *testing.T) {
	router, _ := newTestRouter(t)

	for _, target := range []string{
		"/api/v1/restaurants/gaps",                        // kind is required
		"/api/v1/restaurants/gaps?kind=menus",             // unknown kind
		"/api/v1/restaurants/gaps?kind=photos&limit=0",    // limit below range
		"/api/v1/restaurants/gaps?kind=photos&limit=101",  // limit above range
		"/api/v1/restaurants/gaps?kind=photos&limit=many", // limit not a number
	} {
		writer := performRequest(router, http.MethodGet, target, "", nil, nil)
		assert.Equal(t, http.StatusBadRequest, writer.Code, target)
	}
}

func TestGapsEndpointEmptyDatabase(t *testing.T) {
	router, _ := newTestRouter(t)

	writer := performRequest(router, http.MethodGet, "/api/v1/restaurants/gaps?kind=photos", "", nil, nil)
	requireStatus(t, writer, http.StatusOK)
	assert.JSONEq(t, "[]", writer.Body.String(), "an empty database yields an empty array, not null")
}
