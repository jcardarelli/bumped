package store

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createNamedRestaurant(t *testing.T, s *Store, name string) Restaurant {
	t.Helper()
	r := sampleRestaurant()
	r.Name = name
	created, err := s.Create(r)
	require.NoError(t, err)
	return created
}

func TestCoverageEmptyRestaurant(t *testing.T) {
	s := newTestStore(t)
	created := createNamedRestaurant(t, s, "Empty")

	coverage, err := s.Coverage(created.ID)
	require.NoError(t, err)
	assert.Equal(t, created.ID, coverage.RestaurantID)
	assert.Equal(t, KindCoverage{}, coverage.Photos)
	assert.Equal(t, KindCoverage{}, coverage.Reviews)
	assert.Equal(t, KindCoverage{}, coverage.Metadata)
}

func TestCoverageCountsPerKind(t *testing.T) {
	s := newTestStore(t)
	created := createNamedRestaurant(t, s, "Collected")

	photo1, _, err := s.CreatePhoto(RestaurantPhoto{RestaurantID: created.ID, URL: "https://example.com/a.jpg"})
	require.NoError(t, err)
	photo2, _, err := s.CreatePhoto(RestaurantPhoto{RestaurantID: created.ID, URL: "https://example.com/b.jpg"})
	require.NoError(t, err)
	review, _, err := s.CreateReview(RestaurantReview{RestaurantID: created.ID, Author: "Casey", Body: "Great"})
	require.NoError(t, err)
	_, err = s.UpsertMetadata(created.ID, "collected_by", "agent-a")
	require.NoError(t, err)
	_, err = s.UpsertMetadata(created.ID, "collected_at", "2027-01-02")
	require.NoError(t, err)

	coverage, err := s.Coverage(created.ID)
	require.NoError(t, err)
	// created_at has one-second resolution, so both photos share a
	// timestamp; the last-collected time is simply the newer row's.
	assert.Equal(t, KindCoverage{Count: 2, LastCollectedAt: photo2.CreatedAt}, coverage.Photos)
	assert.GreaterOrEqual(t, photo2.CreatedAt, photo1.CreatedAt)
	assert.Equal(t, KindCoverage{Count: 1, LastCollectedAt: review.CreatedAt}, coverage.Reviews)
	assert.Equal(t, 2, coverage.Metadata.Count)
	assert.NotEmpty(t, coverage.Metadata.LastCollectedAt)
}

func TestGapsRanksEmptiestFirst(t *testing.T) {
	s := newTestStore(t)
	empty := createNamedRestaurant(t, s, "Empty")
	one := createNamedRestaurant(t, s, "One Review")
	two := createNamedRestaurant(t, s, "Two Reviews")

	_, _, err := s.CreateReview(RestaurantReview{RestaurantID: one.ID, Author: "A", Body: "x"})
	require.NoError(t, err)
	for _, author := range []string{"A", "B"} {
		_, _, err := s.CreateReview(RestaurantReview{RestaurantID: two.ID, Author: author, Body: "x"})
		require.NoError(t, err)
	}

	gaps, err := s.Gaps("reviews", 20)
	require.NoError(t, err)
	require.Len(t, gaps, 3)
	assert.Equal(t, []int{empty.ID, one.ID, two.ID}, []int{gaps[0].RestaurantID, gaps[1].RestaurantID, gaps[2].RestaurantID})
	assert.Equal(t, []string{"Empty", "One Review", "Two Reviews"}, []string{gaps[0].Name, gaps[1].Name, gaps[2].Name})
	assert.Equal(t, []int{0, 1, 2}, []int{gaps[0].Count, gaps[1].Count, gaps[2].Count})
	assert.Empty(t, gaps[0].LastCollectedAt, "never-collected restaurants report an empty last-collected time")
	assert.NotEmpty(t, gaps[1].LastCollectedAt)
}

func TestGapsRanksStalestFirstOnTie(t *testing.T) {
	s := newTestStore(t)
	fresh := createNamedRestaurant(t, s, "Fresh")
	stale := createNamedRestaurant(t, s, "Stale")

	_, _, err := s.CreateReview(RestaurantReview{RestaurantID: fresh.ID, Author: "A", Body: "x"})
	require.NoError(t, err)
	review, _, err := s.CreateReview(RestaurantReview{RestaurantID: stale.ID, Author: "A", Body: "x"})
	require.NoError(t, err)
	// Backdate the stale restaurant's only review so the count tie is
	// broken by last-collected time (created_at is otherwise assigned by
	// the database at insert time, within the same second for both).
	_, err = s.db.Exec("UPDATE restaurant_reviews SET created_at = ? WHERE id = ?", "2020-01-01 00:00:00", review.ID)
	require.NoError(t, err)

	gaps, err := s.Gaps("reviews", 20)
	require.NoError(t, err)
	require.Len(t, gaps, 2)
	assert.Equal(t, stale.ID, gaps[0].RestaurantID)
	assert.Equal(t, "2020-01-01 00:00:00", gaps[0].LastCollectedAt)
	assert.Equal(t, fresh.ID, gaps[1].RestaurantID)
}

func TestGapsPerKindAndLimit(t *testing.T) {
	s := newTestStore(t)
	a := createNamedRestaurant(t, s, "A")
	b := createNamedRestaurant(t, s, "B")
	c := createNamedRestaurant(t, s, "C")

	_, _, err := s.CreatePhoto(RestaurantPhoto{RestaurantID: b.ID, URL: "https://example.com/b.jpg"})
	require.NoError(t, err)
	_, err = s.UpsertMetadata(c.ID, "key", "value")
	require.NoError(t, err)

	photoGaps, err := s.Gaps("photos", 1)
	require.NoError(t, err)
	require.Len(t, photoGaps, 1)
	assert.Equal(t, a.ID, photoGaps[0].RestaurantID, "limit caps the ranking at the emptiest restaurant")

	metadataGaps, err := s.Gaps("metadata", 20)
	require.NoError(t, err)
	require.Len(t, metadataGaps, 3)
	assert.Equal(t, c.ID, metadataGaps[2].RestaurantID, "the one restaurant with metadata ranks last for that kind")
	assert.Equal(t, 1, metadataGaps[2].Count)

	clamped, err := s.Gaps("reviews", 0)
	require.NoError(t, err)
	assert.Len(t, clamped, 1, "limits below 1 clamp to 1")
}

func TestGapsUnknownKind(t *testing.T) {
	s := newTestStore(t)
	_, err := s.Gaps("menus", 20)
	assert.ErrorIs(t, err, ErrUnknownKind)
	_, err = s.Gaps("", 20)
	assert.ErrorIs(t, err, ErrUnknownKind)
}
