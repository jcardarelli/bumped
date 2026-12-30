package embed

import (
	"context"
	"sort"
	"strings"
)

// Static is a deterministic Embedder for tests and local experimentation.
// Each input text is matched against the configured keys as a substring
// (keys are checked in lexical order for determinism) and receives the
// matching vector; texts that match no key receive a zero vector shaped
// like the first configured one.
type Static struct {
	model   string
	keys    []string
	vectors map[string][]float32
}

// NewStatic builds a Static embedder. The vectors map is copied; later
// mutations by the caller do not affect it.
func NewStatic(model string, vectors map[string][]float32) *Static {
	keys := make([]string, 0, len(vectors))
	for key := range vectors {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	copied := make(map[string][]float32, len(vectors))
	for key, vector := range vectors {
		item := make([]float32, len(vector))
		copy(item, vector)
		copied[key] = item
	}
	return &Static{model: model, keys: keys, vectors: copied}
}

// Model implements Embedder.
func (s *Static) Model() string { return s.model }

// Embed implements Embedder. Unknown texts get a zero vector (cosine 0
// against everything) so ranking stays well-defined.
func (s *Static) Embed(_ context.Context, texts []string) ([][]float32, error) {
	// Unknown texts get a zero vector shaped like the lexically first
	// configured one (keys are sorted, so this is deterministic).
	shape := 0
	if len(s.keys) > 0 {
		shape = len(s.vectors[s.keys[0]])
	}

	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		matched := false
		for _, key := range s.keys {
			if strings.Contains(text, key) {
				vectors[i] = append([]float32(nil), s.vectors[key]...)
				matched = true
				break
			}
		}
		if !matched {
			vectors[i] = make([]float32, shape)
		}
	}
	return vectors, nil
}
