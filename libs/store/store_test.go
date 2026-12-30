package store

import (
	"database/sql"
	"path/filepath"
	"strings"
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
	// List fields come back normalized to empty slices, never nil.
	want.Photos = []string{}
	want.Menus = []string{}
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

func TestStoreUpdatePreservesExplicitlyClearedLists(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(Restaurant{Name: "X", Address: "a", Chef: "c", Staff: []string{"Alice"}, Photos: []string{"p.jpg"}, Menus: []string{"m.pdf"}})
	require.NoError(t, err)

	emptyStaff, emptyPhotos, emptyMenus := []string{}, []string{}, []string{}
	updated, err := s.Update(created.ID, Patch{Staff: &emptyStaff, Photos: &emptyPhotos, Menus: &emptyMenus})
	require.NoError(t, err)

	// Clearing a list must not turn it into nil: JSON consumers rely on []
	// versus null carrying meaning.
	assert.NotNil(t, updated.Staff)
	assert.Empty(t, updated.Staff)
	assert.NotNil(t, updated.Photos)
	assert.Empty(t, updated.Photos)
	assert.NotNil(t, updated.Menus)
	assert.Empty(t, updated.Menus)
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

func TestSearchDocFlattensFields(t *testing.T) {
	doc := searchDoc(Restaurant{
		Name:    "Joe's Pizza",
		Chef:    "Joe",
		Address: "123 Main St",
		State:   "NY",
		Website: "https://joes.example.com",
		Info:    "cash only",
		Hours:   "9AM-9PM",
		Staff:   []string{"Mario"},
		Photos:  []string{"p.jpg"},
		Menus:   []string{"dinner.pdf"},
	})
	for _, want := range []string{"Joe's Pizza", "Joe", "123 Main St", "NY", "cash only", "9AM-9PM", "Mario", "p.jpg", "dinner.pdf"} {
		assert.Contains(t, doc, want)
	}
	assert.NotContains(t, doc, "joes.example.com", "website URLs are excluded as search noise")
}

func TestStoreSearchFindsRestaurantsAcrossFields(t *testing.T) {
	s := newTestStore(t)

	_, err := s.Create(sampleRestaurant()) // Joe's Pizza; staff Mario; info cash only
	require.NoError(t, err)
	_, err = s.Create(Restaurant{
		Name: "Seafood Tower", Address: "1 Bay St", Chef: "Ana", State: "CA",
		Info: "tasting menu focused on seafood", Staff: []string{"Kim"},
	})
	require.NoError(t, err)

	byName, err := s.Search("pizza", 10)
	require.NoError(t, err)
	require.Len(t, byName, 1)
	assert.Equal(t, "Joe's Pizza", byName[0].Name)

	byInfo, err := s.Search("seafood", 10)
	require.NoError(t, err)
	require.Len(t, byInfo, 1)
	assert.Equal(t, "Seafood Tower", byInfo[0].Name)

	byStaff, err := s.Search("Mario", 10)
	require.NoError(t, err)
	require.Len(t, byStaff, 1)
	assert.Equal(t, "Joe's Pizza", byStaff[0].Name)

	// Terms combine with AND: only docs containing every term match.
	both, err := s.Search("seafood menu", 10)
	require.NoError(t, err)
	require.Len(t, both, 1, "Seafood Tower mentions both terms")
	either, err := s.Search("pizza seafood", 10)
	require.NoError(t, err)
	assert.Empty(t, either, "no single restaurant contains both terms")

	// Matching is case-insensitive.
	upper, err := s.Search("SEAFOOD", 10)
	require.NoError(t, err)
	require.Len(t, upper, 1)
}

// TestStoreSearchFallsBackToSubstringMatching covers the fuzzy fallback:
// queries FTS5 cannot match as whole tokens still find rows via a LIKE scan
// of search_text, with wildcard characters treated literally.
func TestStoreSearchFallsBackToSubstringMatching(t *testing.T) {
	s := newTestStore(t)

	_, err := s.Create(sampleRestaurant()) // Joe's Pizza; staff Mario; info cash only
	require.NoError(t, err)
	_, err = s.Create(Restaurant{
		Name: "Osteria delle Alpi", Address: "Via Roma 12, Torino", Chef: "Marta Rossi",
	})
	require.NoError(t, err)

	// Partial terms that are not standalone FTS tokens.
	byInfix, err := s.Search("izza", 10)
	require.NoError(t, err)
	require.Len(t, byInfix, 1)
	assert.Equal(t, "Joe's Pizza", byInfix[0].Name)

	partial, err := s.Search("alpi", 10)
	require.NoError(t, err)
	require.Len(t, partial, 1)
	assert.Equal(t, "Osteria delle Alpi", partial[0].Name)

	// The fallback is also case-insensitive and ANDs multiple terms.
	upper, err := s.Search("STERIA", 10)
	require.NoError(t, err)
	require.Len(t, upper, 1)
	both, err := s.Search("alpi torino", 10)
	require.NoError(t, err)
	require.Len(t, both, 1)
	none, err := s.Search("pizza torino", 10)
	require.NoError(t, err)
	assert.Empty(t, none)

	// Exact-token queries never reach the fallback (BM25 path wins).
	exact, err := s.Search("pizza", 10)
	require.NoError(t, err)
	require.Len(t, exact, 1)

	// LIKE metacharacters in user input are literal, not wildcards.
	percent, err := s.Search("%", 10)
	require.NoError(t, err)
	assert.Empty(t, percent)
	underscore, err := s.Search("_", 10)
	require.NoError(t, err)
	assert.Empty(t, underscore)
}

// TestStoreSearchFuzzyNameHitsRankFirst covers the ESCAPE clause on the
// name-preference ORDER BY: rows whose NAME contains the metacharacter term
// must sort ahead of rows that only mention it elsewhere, even though the
// escaped pattern (%\_% etc.) would otherwise compare literally.
func TestStoreSearchFuzzyNameHitsRankFirst(t *testing.T) {
	s := newTestStore(t)

	// Created second (higher ID) so ID order alone would rank Gamma first.
	_, err := s.Create(Restaurant{Name: "Gamma Diner", Address: "x", Chef: "c",
		Info: "famous for its delta_epsilon sauce"})
	require.NoError(t, err)
	_, err = s.Create(Restaurant{Name: "Alpha_Beta Grill", Address: "y", Chef: "c"})
	require.NoError(t, err)

	// FTS5 finds no token for "_", so the substring fallback runs; the
	// name hit must come first despite the higher ID.
	results, err := s.Search("_", 10)
	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "Alpha_Beta Grill", results[0].Name,
		"name-hit preference must survive the escaped pattern")
}

// TestStoreListFieldsNeverNil locks the API contract that staff/photos/menus
// always serialize as arrays (openapi.yaml marks them required), never null.
func TestStoreListFieldsNeverNil(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(Restaurant{Name: "Bare", Address: "a", Chef: "c"})
	require.NoError(t, err)
	assert.NotNil(t, created.Staff)
	assert.NotNil(t, created.Photos)
	assert.NotNil(t, created.Menus)
	assert.Empty(t, created.Staff)

	got, err := s.Get(created.ID)
	require.NoError(t, err)
	assert.Equal(t, []string{}, got.Staff)
	assert.Equal(t, []string{}, got.Photos)
	assert.Equal(t, []string{}, got.Menus)
}

func TestStoreSearchRanksShorterDocsFirstAndHonorsLimit(t *testing.T) {
	s := newTestStore(t)

	// Both documents mention "tasting" exactly once; BM25 length
	// normalization should then favor the much shorter one.
	longInfo := "an encyclopedic evening of courses and wine pairings " + strings.Repeat("with commentary between plates. ", 15) + "closing with one tasting plate"
	_, err := s.Create(Restaurant{Name: "Long Winded Bistro", Address: "x", Chef: "c", Info: longInfo})
	require.NoError(t, err)
	_, err = s.Create(Restaurant{Name: "Tasting Bar", Address: "x", Chef: "c"})
	require.NoError(t, err)

	results, err := s.Search("tasting", 10)
	require.NoError(t, err)
	require.Len(t, results, 2)
	assert.Equal(t, "Tasting Bar", results[0].Name, "BM25 should favor the shorter document")

	limited, err := s.Search("tasting", 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
	assert.Equal(t, "Tasting Bar", limited[0].Name)
}

func TestStoreSearchStaysInSyncWithWrites(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(Restaurant{Name: "Original Name", Address: "a", Chef: "c"})
	require.NoError(t, err)

	found, err := s.Search("Original", 10)
	require.NoError(t, err)
	require.Len(t, found, 1, "created rows must be indexed")

	_, err = s.Update(created.ID, Patch{Name: ptr("Renamed Place")})
	require.NoError(t, err)

	stale, err := s.Search("Original", 10)
	require.NoError(t, err)
	assert.Empty(t, stale, "renamed-away term must leave the index")

	fresh, err := s.Search("Renamed", 10)
	require.NoError(t, err)
	require.Len(t, fresh, 1, "updates must re-index the row")

	require.NoError(t, s.Delete(created.ID))
	gone, err := s.Search("Renamed", 10)
	require.NoError(t, err)
	assert.Empty(t, gone, "deleted rows must leave the index")
}

func TestStoreSearchTreatsQueryAsLiteral(t *testing.T) {
	s := newTestStore(t)

	_, err := s.Create(Restaurant{Name: "AND OR NEAR", Address: "a", Chef: "c"})
	require.NoError(t, err)

	for _, query := range []string{
		`"unbalanced`,  // stray quote must not break parsing
		`NEAR(a b)`,    // operator syntax is matched as text
		"name: pizza",  // column filters are matched as text
		"a OR b NOT c", // boolean operators are matched as text
		`""`,           // empty quoted string
	} {
		_, err := s.Search(query, 10)
		require.NoError(t, err, "query %q must not error", query)
	}

	// A word that doubles as FTS5 syntax is still searchable as plain text.
	found, err := s.Search("NEAR", 10)
	require.NoError(t, err)
	require.Len(t, found, 1)
	assert.Equal(t, "AND OR NEAR", found[0].Name)
}

func TestStoreSearchEmptyQueryMatchesNothing(t *testing.T) {
	s := newTestStore(t)

	_, err := s.Create(sampleRestaurant())
	require.NoError(t, err)

	for _, query := range []string{"", "   ", "\t\n"} {
		results, err := s.Search(query, 10)
		require.NoError(t, err)
		assert.Empty(t, results, "query %q must match nothing", query)
	}
}

func TestStoreSearchBackfillsPreMigrationRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")

	legacy, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = legacy.Exec(`
		CREATE TABLE restaurants (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL,
			stars INTEGER NOT NULL,
			address TEXT NOT NULL,
			chef TEXT NOT NULL,
			state TEXT NOT NULL,
			website TEXT NOT NULL,
			info TEXT NOT NULL
		);
		INSERT INTO restaurants (name, stars, address, chef, state, website, info)
		VALUES ('Old Place', 1, '1 Old St', 'Old Chef', 'IL', 'https://old.example', 'Legacy row');
	`)
	require.NoError(t, err)
	require.NoError(t, legacy.Close())

	s, err := Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { _ = s.Close() })

	backfilled, err := s.Search("Legacy", 10)
	require.NoError(t, err)
	require.Len(t, backfilled, 1, "rows that predate the migration must be backfilled into the index")
	assert.Equal(t, "Old Place", backfilled[0].Name)

	_, err = s.Create(Restaurant{Name: "New Place", Address: "a", Chef: "c"})
	require.NoError(t, err)
	fresh, err := s.Search("New", 10)
	require.NoError(t, err)
	require.Len(t, fresh, 1, "writes after migration must stay indexed via triggers")
}
