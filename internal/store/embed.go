package store

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"

	"github.com/jcardarelli/bumped/internal/embed"
)

// ErrNoEmbedder signals that semantic search was requested but no embedder
// is configured on the Store.
var ErrNoEmbedder = errors.New("no embedder configured")

// SearchMode selects how SearchRanked recalls candidates.
type SearchMode int

const (
	// ModeKeyword uses FTS5 BM25 ranking only.
	ModeKeyword SearchMode = iota
	// ModeHybrid fuses keyword and semantic recall with Reciprocal Rank
	// Fusion. It degrades to keyword-only when no embedder is configured
	// or the embedding call fails, so search keeps working while an
	// embedding provider is down or unconfigured.
	ModeHybrid
	// ModeSemantic uses embedding cosine similarity only. It returns
	// ErrNoEmbedder when no embedder is configured and propagates
	// embedding failures instead of degrading silently.
	ModeSemantic
)

// ScoredRestaurant pairs a restaurant with its relevance score.
type ScoredRestaurant struct {
	Restaurant
	Score float64
}

// SetEmbedder configures the embedding provider used for semantic search
// and for background embedding of new and changed rows. Passing nil
// disables embeddings. Configure once at startup, before serving traffic.
func (s *Store) SetEmbedder(e embed.Embedder) {
	s.embedder = e
}

// enqueueEmbed schedules a best-effort background embedding of r. Errors
// are logged rather than surfaced: a failed embedding must never fail the
// write that triggered it, and the startup backfill repairs gaps later. A
// row deleted before the job runs is ignored.
func (s *Store) enqueueEmbed(r Restaurant) {
	if s.embedder == nil || r.ID <= 0 {
		return
	}
	e := s.embedder
	doc := searchDoc(r)
	id := r.ID
	go func() {
		defer func() {
			if p := recover(); p != nil {
				log.Printf("panic embedding restaurant %d: %v", id, p)
			}
		}()
		vectors, err := e.Embed(context.Background(), []string{doc})
		if err != nil {
			log.Printf("Error embedding restaurant %d: %v", id, err)
			return
		}
		if len(vectors) != 1 || len(vectors[0]) == 0 {
			log.Printf("Error embedding restaurant %d: embedder returned %d unusable vectors", id, len(vectors))
			return
		}
		if err := s.SaveEmbedding(id, e.Model(), vectors[0]); err != nil && !errors.Is(err, ErrNotFound) {
			log.Printf("Error saving embedding for restaurant %d: %v", id, err)
		}
	}()
}

// SaveEmbedding stores vec for restaurant id under the given model,
// returning ErrNotFound when the row does not exist.
func (s *Store) SaveEmbedding(id int, model string, vec []float32) error {
	result, err := s.db.Exec(
		`UPDATE restaurants SET embedding = ?, embedding_model = ? WHERE id = ?`,
		embed.Pack(vec), model, id,
	)
	if err != nil {
		return err
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rowsAffected == 0 {
		return ErrNotFound
	}
	return nil
}

// PendingEmbeddings lists up to limit restaurants with ID greater than
// afterID whose stored embedding is missing or was produced by a different
// model, ordered by ID. The cursor pattern lets BackfillEmbeddings advance
// even when individual saves fail.
func (s *Store) PendingEmbeddings(afterID int, model string, limit int) ([]Restaurant, error) {
	if limit < 1 {
		limit = 64
	}
	rows, err := s.db.Query(
		"SELECT "+Columns+" FROM restaurants WHERE id > ? AND embedding_model <> ? ORDER BY id LIMIT ?",
		afterID, model, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	restaurants := make([]Restaurant, 0)
	for rows.Next() {
		restaurant, err := ScanRestaurant(rows)
		if err != nil {
			return nil, err
		}
		restaurants = append(restaurants, restaurant)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return restaurants, nil
}

// BackfillEmbeddings embeds every restaurant whose stored embedding is
// missing or stale (produced by a different model), in batches of batchSize
// (default 64). It returns nil when everything is embedded; a cancelled ctx
// aborts mid-run. Rows deleted between listing and saving are skipped.
func (s *Store) BackfillEmbeddings(ctx context.Context, batchSize int) error {
	if s.embedder == nil {
		return ErrNoEmbedder
	}
	cursor := 0
	for {
		pending, err := s.PendingEmbeddings(cursor, s.embedder.Model(), batchSize)
		if err != nil {
			return err
		}
		if len(pending) == 0 {
			return nil
		}

		docs := make([]string, len(pending))
		for i, r := range pending {
			docs[i] = searchDoc(r)
		}
		vectors, err := s.embedder.Embed(ctx, docs)
		if err != nil {
			return fmt.Errorf("embedding batch: %w", err)
		}
		if len(vectors) != len(pending) {
			return fmt.Errorf("embedder returned %d vectors for %d texts", len(vectors), len(pending))
		}

		for i, r := range pending {
			if err := s.SaveEmbedding(r.ID, s.embedder.Model(), vectors[i]); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		cursor = pending[len(pending)-1].ID

		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
}

// SemanticSearch returns the limit restaurants most similar to queryVec by
// cosine similarity, restricted to rows embedded by model. Rows with
// corrupt vectors are skipped (and logged) rather than failing the search;
// vectors of a different dimension simply score 0. Ties break by ID for
// deterministic output.
func (s *Store) SemanticSearch(queryVec []float32, model string, limit int) ([]ScoredRestaurant, error) {
	if limit < 1 {
		limit = 1
	}

	rows, err := s.db.Query(
		`SELECT id, embedding FROM restaurants WHERE embedding_model = ? AND embedding <> x'' ORDER BY id`,
		model,
	)
	if err != nil {
		return nil, err
	}

	type candidate struct {
		id    int
		score float64
	}
	candidates := make([]candidate, 0)
	for rows.Next() {
		var (
			id       int
			vecBytes []byte
		)
		if err := rows.Scan(&id, &vecBytes); err != nil {
			rows.Close()
			return nil, err
		}
		vec, err := embed.Unpack(vecBytes)
		if err != nil {
			log.Printf("Skipping corrupt embedding for restaurant %d: %v", id, err)
			continue
		}
		candidates = append(candidates, candidate{id: id, score: embed.Cosine(queryVec, vec)})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].score != candidates[j].score {
			return candidates[i].score > candidates[j].score
		}
		return candidates[i].id < candidates[j].id
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}

	scored := make([]ScoredRestaurant, 0, len(candidates))
	for _, c := range candidates {
		restaurant, err := s.Get(c.id)
		if errors.Is(err, ErrNotFound) {
			continue
		}
		if err != nil {
			return nil, err
		}
		scored = append(scored, ScoredRestaurant{Restaurant: restaurant, Score: c.score})
	}
	return scored, nil
}

// SearchRanked runs the search pipeline selected by mode: keyword-only
// FTS5 recall, semantic-only cosine recall, or hybrid fusion of both. See
// the SearchMode constants for degradation behavior.
func (s *Store) SearchRanked(ctx context.Context, query string, mode SearchMode, limit int) ([]Restaurant, error) {
	switch mode {
	case ModeKeyword:
		return s.Search(query, limit)

	case ModeSemantic:
		if s.embedder == nil {
			return nil, ErrNoEmbedder
		}
		queryVec, err := s.embedQuery(ctx, query)
		if err != nil {
			return nil, err
		}
		scored, err := s.SemanticSearch(queryVec, s.embedder.Model(), limit)
		if err != nil {
			return nil, err
		}
		restaurants := make([]Restaurant, 0, len(scored))
		for _, sr := range scored {
			restaurants = append(restaurants, sr.Restaurant)
		}
		return restaurants, nil

	case ModeHybrid:
		keyword, err := s.Search(query, limit)
		if err != nil {
			return nil, err
		}
		if s.embedder == nil {
			return keyword, nil
		}
		queryVec, err := s.embedQuery(ctx, query)
		if err != nil {
			log.Println("semantic search failed, falling back to keyword results:", err)
			return keyword, nil
		}
		scored, err := s.SemanticSearch(queryVec, s.embedder.Model(), limit)
		if err != nil {
			log.Println("semantic search failed, falling back to keyword results:", err)
			return keyword, nil
		}
		return fuseRRF(keyword, scored, limit), nil

	default:
		return nil, fmt.Errorf("unknown search mode %d", int(mode))
	}
}

// embedQuery embeds the user's query text, validating the embedder's
// response shape.
func (s *Store) embedQuery(ctx context.Context, query string) ([]float32, error) {
	vectors, err := s.embedder.Embed(ctx, []string{query})
	if err != nil {
		return nil, err
	}
	if len(vectors) != 1 || len(vectors[0]) == 0 {
		return nil, fmt.Errorf("embedder returned %d vectors for 1 text", len(vectors))
	}
	return vectors[0], nil
}

// rrfK is the Reciprocal Rank Fusion constant; 60 is the conventional
// value, damping the lead of top ranks so cross-list agreement matters more
// than any single list's ordering.
const rrfK = 60

// fuseRRF merges a keyword list and a semantic list into one ranking using
// Reciprocal Rank Fusion: every entry accumulates 1/(rrfK+rank) across the
// lists it appears in, so an item recalled by both methods outranks one
// recalled by a single method at the same position. Ties break by ID. The
// result is trimmed to limit (limit <= 0 keeps everything).
func fuseRRF(keyword []Restaurant, semantic []ScoredRestaurant, limit int) []Restaurant {
	type fused struct {
		restaurant Restaurant
		score      float64
	}

	byID := make(map[int]fused)
	for rank, r := range keyword {
		entry := byID[r.ID]
		entry.restaurant = r
		entry.score += 1 / float64(rrfK+rank+1)
		byID[r.ID] = entry
	}
	for rank, sr := range semantic {
		entry, ok := byID[sr.ID]
		if !ok {
			entry.restaurant = sr.Restaurant
		}
		entry.score += 1 / float64(rrfK+rank+1)
		byID[sr.ID] = entry
	}

	fusedList := make([]fused, 0, len(byID))
	for _, entry := range byID {
		fusedList = append(fusedList, entry)
	}
	sort.Slice(fusedList, func(i, j int) bool {
		if fusedList[i].score != fusedList[j].score {
			return fusedList[i].score > fusedList[j].score
		}
		return fusedList[i].restaurant.ID < fusedList[j].restaurant.ID
	})
	if limit > 0 && len(fusedList) > limit {
		fusedList = fusedList[:limit]
	}

	restaurants := make([]Restaurant, 0, len(fusedList))
	for _, entry := range fusedList {
		restaurants = append(restaurants, entry.restaurant)
	}
	return restaurants
}
