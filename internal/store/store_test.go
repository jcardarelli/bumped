package store

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(filepath.Join(t.TempDir(), "test.db"))
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })
	return s
}

func sampleRestaurant() Restaurant {
	return Restaurant{
		Name:    "Joe's Pizza",
		Stars:   3,
		Address: "123 Main St",
		Chef:    "Joe",
		State:   "NY",
		Website: "https://joes.example.com",
		Info:    "cash only",
		Hours:   "9AM-9PM",
		Staff:   []string{"Joe", "Mario"},
	}
}

func ptr[T any](v T) *T {
	return &v
}

func TestEncodeListField(t *testing.T) {
	assert.Equal(t, "", EncodeListField(nil), "nil list should encode as empty string")
	assert.Equal(t, "", EncodeListField([]string{}))
	assert.JSONEq(t, `["a","b"]`, EncodeListField([]string{"a", "b"}))
}

func TestStoreCRUDRoundTrip(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(sampleRestaurant())
	require.NoError(t, err)
	assert.Greater(t, created.ID, 0)
	require.Len(t, created.Staff, 2, "staff should round trip")

	got, err := s.Get(created.ID)
	require.NoError(t, err)
	want := sampleRestaurant()
	want.ID = created.ID
	assert.Equal(t, want, got)

	updated, err := s.Update(created.ID, Patch{Stars: ptr(1)})
	require.NoError(t, err)
	assert.Equal(t, 1, updated.Stars)
	assert.Equal(t, "Joe's Pizza", updated.Name)

	// Update returns the row as persisted, not a computed approximation.
	reloaded, err := s.Get(created.ID)
	require.NoError(t, err)
	assert.Equal(t, reloaded, updated)

	// Updating a missing restaurant reports ErrNotFound rather than writing.
	_, err = s.Update(created.ID+1000, Patch{Stars: ptr(2)})
	assert.ErrorIs(t, err, ErrNotFound)

	require.NoError(t, s.Delete(created.ID))
	_, err = s.Get(created.ID)
	assert.ErrorIs(t, err, ErrNotFound)
	assert.ErrorIs(t, s.Delete(created.ID), ErrNotFound, "deleting twice must report ErrNotFound")
}

func TestStoreCreateStoresEmptyListsAsEmptyStrings(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(Restaurant{Name: "Minimal", Address: "a", Chef: "c"})
	require.NoError(t, err)

	var staff, photos, menus string
	require.NoError(t, s.DB().QueryRow("SELECT staff, photos, menus FROM restaurants WHERE id = ?", created.ID).Scan(&staff, &photos, &menus))
	assert.Empty(t, staff, "nil lists must be stored as '', not 'null'")
	assert.Empty(t, photos)
	assert.Empty(t, menus)
}

func TestStoreListStateFilter(t *testing.T) {
	s := newTestStore(t)

	for _, r := range []Restaurant{
		{Name: "A", Address: "x", Chef: "c", State: "NY"},
		{Name: "B", Address: "x", Chef: "c", State: "CA"},
		{Name: "C", Address: "x", Chef: "c", State: "NY"},
	} {
		_, err := s.Create(r)
		require.NoError(t, err)
	}

	all, err := s.List("")
	require.NoError(t, err)
	assert.Len(t, all, 3)

	ny, err := s.List("NY")
	require.NoError(t, err)
	assert.Len(t, ny, 2)
	for _, r := range ny {
		assert.Equal(t, "NY", r.State)
	}
}

func TestStoreListReturnsNonNilSlice(t *testing.T) {
	s := newTestStore(t)

	listed, err := s.List("")
	require.NoError(t, err)
	assert.NotNil(t, listed, "empty result must serialize as [] rather than null")
}
