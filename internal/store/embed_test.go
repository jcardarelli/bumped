package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jcardarelli/bumped/internal/embed"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testVectors powers the Static embedder in these tests: documents whose
// text contains a key receive that key's vector (substring matching, see
// internal/embed.Static).
var testVectors = map[string][]float32{
	"seafood": {1, 0, 0},
	"pasta":   {0.9, 0.1, 0},
	"sushi":   {0, 1, 0},
}

// failingEmbedder always fails; used to exercise degradation paths.
type failingEmbedder struct{ msg string }

func (f failingEmbedder) Model() string { return "fail-model" }
func (f failingEmbedder) Embed(context.Context, []string) ([][]float32, error) {
	return nil, errors.New(f.msg)
}

func storedEmbedding(t *testing.T, s *Store, id int) ([]byte, string) {
	t.Helper()
	var vec []byte
	var model string
	require.NoError(t, s.DB().QueryRow("SELECT embedding, embedding_model FROM restaurants WHERE id = ?", id).Scan(&vec, &model))
	return vec, model
}

func TestSaveEmbeddingRoundTrip(t *testing.T) {
	s := newTestStore(t)

	created, err := s.Create(Restaurant{Name: "X", Address: "a", Chef: "c"})
	require.NoError(t, err)

	vec := []float32{1.5, -2.25, 0}
	require.NoError(t, s.SaveEmbedding(created.ID, "test-model", vec))

	stored, model := storedEmbedding(t, s, created.ID)
	got, err := embed.Unpack(stored)
	require.NoError(t, err)
	assert.Equal(t, vec, got)
	assert.Equal(t, "test-model", model)

	assert.ErrorIs(t, s.SaveEmbedding(created.ID+1000, "test-model", vec), ErrNotFound)
}

func TestSemanticSearchRanksFiltersAndSkipsCorrupt(t *testing.T) {
	s := newTestStore(t)

	seafood, err := s.Create(Restaurant{Name: "Seafood Tower", Address: "a", Chef: "c", Info: "raw fish counter"})
	require.NoError(t, err)
	pasta, err := s.Create(Restaurant{Name: "Pasta Palace", Address: "b", Chef: "c", Info: "handmade noodles"})
	require.NoError(t, err)
	other, err := s.Create(Restaurant{Name: "Other Model Diner", Address: "c", Chef: "c"})
	require.NoError(t, err)
	corrupt, err := s.Create(Restaurant{Name: "Corrupt Cafe", Address: "d", Chef: "c"})
	require.NoError(t, err)

	require.NoError(t, s.SaveEmbedding(seafood.ID, "test-model", []float32{1, 0, 0}))
	require.NoError(t, s.SaveEmbedding(pasta.ID, "test-model", []float32{0.9, 0.1, 0}))
	require.NoError(t, s.SaveEmbedding(other.ID, "different-model", []float32{1, 0, 0}))
	// A truncated blob cannot be unpacked; the search must skip it, not fail.
	_, err = s.DB().Exec("UPDATE restaurants SET embedding = x'0102', embedding_model = 'test-model' WHERE id = ?", corrupt.ID)
	require.NoError(t, err)

	scored, err := s.SemanticSearch([]float32{1, 0, 0}, "test-model", 10)
	require.NoError(t, err)
	require.Len(t, scored, 2, "rows from other models and corrupt vectors are excluded")
	assert.Equal(t, "Seafood Tower", scored[0].Restaurant.Name)
	assert.InDelta(t, 1.0, scored[0].Score, 1e-6)
	assert.Equal(t, "Pasta Palace", scored[1].Restaurant.Name)
	assert.InDelta(t, 0.9939, scored[1].Score, 1e-3) // 0.9 / sqrt(0.82)

	limited, err := s.SemanticSearch([]float32{1, 0, 0}, "test-model", 1)
	require.NoError(t, err)
	require.Len(t, limited, 1)
	assert.Equal(t, "Seafood Tower", limited[0].Restaurant.Name)

	empty, err := s.SemanticSearch([]float32{1}, "no-such-model", 10)
	require.NoError(t, err)
	assert.Empty(t, empty)
}

func TestPendingEmbeddingsCursor(t *testing.T) {
	s := newTestStore(t)

	for range 5 {
		_, err := s.Create(Restaurant{Name: "N", Address: "a", Chef: "c"})
		require.NoError(t, err)
	}

	first, err := s.PendingEmbeddings(0, "test-model", 3)
	require.NoError(t, err)
	require.Len(t, first, 3)
	assert.Equal(t, []int{first[0].ID, first[1].ID, first[2].ID}, []int{1, 2, 3})

	second, err := s.PendingEmbeddings(first[2].ID, "test-model", 3)
	require.NoError(t, err)
	require.Len(t, second, 2)
	assert.Equal(t, 4, second[0].ID)

	// Saving one removes it from the pending list.
	require.NoError(t, s.SaveEmbedding(4, "test-model", []float32{1}))
	remaining, err := s.PendingEmbeddings(0, "test-model", 10)
	require.NoError(t, err)
	ids := make([]int, 0, len(remaining))
	for _, r := range remaining {
		ids = append(ids, r.ID)
	}
	assert.Equal(t, []int{1, 2, 3, 5}, ids)
}

func TestBackfillEmbeddings(t *testing.T) {
	s := newTestStore(t)

	// Create rows BEFORE configuring the embedder so no asynchronous
	// enqueue jobs interfere with the deterministic backfill assertions.
	seafood, err := s.Create(Restaurant{Name: "Seafood Tower", Address: "a", Chef: "c", Info: "a seafood place"})
	require.NoError(t, err)
	pasta, err := s.Create(Restaurant{Name: "Pasta Palace", Address: "b", Chef: "c", Info: "pasta handmade"})
	require.NoError(t, err)
	sushi, err := s.Create(Restaurant{Name: "Sushi Bar", Address: "c", Chef: "c", Info: "omakase sushi"})
	require.NoError(t, err)
	unknown, err := s.Create(Restaurant{Name: "Mystery Diner", Address: "d", Chef: "c"})
	require.NoError(t, err)

	e := embed.NewStatic("test-model", testVectors)
	s.SetEmbedder(e)

	require.NoError(t, s.BackfillEmbeddings(context.Background(), 2))

	for _, tc := range []struct {
		id   int
		want []float32
	}{
		{seafood.ID, testVectors["seafood"]},
		{pasta.ID, testVectors["pasta"]},
		{sushi.ID, testVectors["sushi"]},
		{unknown.ID, []float32{0, 0, 0}}, // zero vector, shaped like the lexically first key
	} {
		stored, model := storedEmbedding(t, s, tc.id)
		got, err := embed.Unpack(stored)
		require.NoError(t, err, "restaurant %d", tc.id)
		assert.Equal(t, tc.want, got, "restaurant %d", tc.id)
		assert.Equal(t, "test-model", model)
	}

	// A second pass finds nothing left to do.
	require.NoError(t, s.BackfillEmbeddings(context.Background(), 2))

	// A model swap marks the row stale again and the backfill re-embeds it.
	_, err = s.DB().Exec("UPDATE restaurants SET embedding_model = 'older-model' WHERE id = ?", seafood.ID)
	require.NoError(t, err)
	pending, err := s.PendingEmbeddings(0, "test-model", 10)
	require.NoError(t, err)
	require.Len(t, pending, 1)
	assert.Equal(t, seafood.ID, pending[0].ID)

	require.NoError(t, s.BackfillEmbeddings(context.Background(), 2))
	_, model := storedEmbedding(t, s, seafood.ID)
	assert.Equal(t, "test-model", model)

	// Without an embedder, backfill reports ErrNoEmbedder instead of panicking.
	bare := newTestStore(t)
	assert.ErrorIs(t, bare.BackfillEmbeddings(context.Background(), 2), ErrNoEmbedder)
}

func TestEnqueueEmbedOnWrite(t *testing.T) {
	s := newTestStore(t)
	s.SetEmbedder(embed.NewStatic("test-model", testVectors))

	created, err := s.Create(Restaurant{Name: "Seafood Spot", Address: "a", Chef: "c", Info: "fresh seafood"})
	require.NoError(t, err)

	var stored []byte
	require.Eventually(t, func() bool {
		stored, _ = storedEmbedding(t, s, created.ID)
		return len(stored) > 0
	}, 2*time.Second, 25*time.Millisecond, "create should trigger a background embedding")

	got, err := embed.Unpack(stored)
	require.NoError(t, err)
	assert.Equal(t, testVectors["seafood"], got)

	// Updating toward another keyword re-embeds asynchronously.
	_, err = s.Update(created.ID, Patch{Info: ptr("pasta nightly special")})
	require.NoError(t, err)

	require.Eventually(t, func() bool {
		stored, _ = storedEmbedding(t, s, created.ID)
		got, err := embed.Unpack(stored)
		return err == nil && len(got) == 3 && got[1] == testVectors["pasta"][1]
	}, 2*time.Second, 25*time.Millisecond, "update should re-embed with the new document")
}

func TestSearchRankedModes(t *testing.T) {
	ctx := context.Background()

	newSeededStore := func(t *testing.T) (*Store, Restaurant, Restaurant) {
		t.Helper()
		s := newTestStore(t)
		seafood, err := s.Create(Restaurant{Name: "Seafood Tower", Address: "a", Chef: "c", Info: "raw fish counter"})
		require.NoError(t, err)
		pasta, err := s.Create(Restaurant{Name: "Pasta Palace", Address: "b", Chef: "c", Info: "handmade noodles"})
		require.NoError(t, err)
		return s, seafood, pasta
	}

	t.Run("keyword only", func(t *testing.T) {
		s, _, _ := newSeededStore(t)
		results, err := s.SearchRanked(ctx, "seafood", ModeKeyword, 10)
		require.NoError(t, err)
		require.Len(t, results, 1)
		assert.Equal(t, "Seafood Tower", results[0].Name)
	})

	t.Run("semantic and hybrid recall beyond keywords", func(t *testing.T) {
		s, seafood, pasta := newSeededStore(t)
		s.SetEmbedder(embed.NewStatic("test-model", testVectors))
		require.NoError(t, s.SaveEmbedding(seafood.ID, "test-model", testVectors["seafood"]))
		require.NoError(t, s.SaveEmbedding(pasta.ID, "test-model", testVectors["pasta"]))

		// "seafood" embeds to {1,0,0}; Pasta Palace never matches the
		// keyword but sits close to the query vector.
		semantic, err := s.SearchRanked(ctx, "seafood", ModeSemantic, 10)
		require.NoError(t, err)
		require.Len(t, semantic, 2)
		assert.Equal(t, "Seafood Tower", semantic[0].Name, "exact vector match ranks first")
		assert.Equal(t, "Pasta Palace", semantic[1].Name)

		hybrid, err := s.SearchRanked(ctx, "seafood", ModeHybrid, 10)
		require.NoError(t, err)
		require.Len(t, hybrid, 2)
		assert.Equal(t, "Seafood Tower", hybrid[0].Name, "recalled by both lists outranks single-list recall")
		assert.Equal(t, "Pasta Palace", hybrid[1].Name, "hybrid must include semantic-only recall")
	})

	t.Run("hybrid degrades without an embedder", func(t *testing.T) {
		s, _, _ := newSeededStore(t)
		results, err := s.SearchRanked(ctx, "seafood", ModeHybrid, 10)
		require.NoError(t, err)
		require.Len(t, results, 1, "hybrid falls back to keyword-only")
		assert.Equal(t, "Seafood Tower", results[0].Name)

		_, err = s.SearchRanked(ctx, "seafood", ModeSemantic, 10)
		assert.ErrorIs(t, err, ErrNoEmbedder, "strict semantic mode must report the misconfiguration")
	})

	t.Run("failing embedder degrades hybrid but fails semantic", func(t *testing.T) {
		s, _, _ := newSeededStore(t)
		s.SetEmbedder(failingEmbedder{msg: "boom"})

		results, err := s.SearchRanked(ctx, "seafood", ModeHybrid, 10)
		require.NoError(t, err)
		require.Len(t, results, 1, "hybrid falls back to keyword results when embedding fails")

		_, err = s.SearchRanked(ctx, "seafood", ModeSemantic, 10)
		assert.ErrorContains(t, err, "boom", "semantic mode propagates embedding failures")
	})
}

func TestFuseRRFTieBreaksByID(t *testing.T) {
	keyword := []Restaurant{{ID: 2, Name: "kw"}}
	semantic := []ScoredRestaurant{{Restaurant: Restaurant{ID: 1, Name: "sem"}, Score: 0.9}}

	fused := fuseRRF(keyword, semantic, 0)
	require.Len(t, fused, 2)
	assert.Equal(t, []int{1, 2}, []int{fused[0].ID, fused[1].ID}, "equal RRF scores break by ID")

	trimmed := fuseRRF(keyword, semantic, 1)
	require.Len(t, trimmed, 1)
	assert.Equal(t, 1, trimmed[0].ID)
}
