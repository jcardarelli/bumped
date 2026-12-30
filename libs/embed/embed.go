// Package embed maps restaurant documents to fixed-dimension vectors so
// Bumped can offer semantic search alongside FTS5 keyword search. Providers
// are pluggable: an OpenAI-compatible HTTP API, a local Ollama server, or a
// deterministic static double for tests. When no provider is configured the
// rest of the application degrades gracefully to keyword-only search.
package embed

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

// Embedder produces one vector per input text, in the same order. Vectors
// from a given Model always have the same dimension; callers discover it
// from the results rather than configuring it up front.
type Embedder interface {
	// Model identifies the embedding model, stored alongside vectors so
	// rows embedded by a different model can be detected and re-embedded.
	Model() string
	// Embed maps texts to vectors. Implementations may return an error for
	// any batch; partial results must not be returned alongside an error.
	Embed(ctx context.Context, texts []string) ([][]float32, error)
}

// ErrInvalidVectorLength signals bytes that are not a multiple of 4 and
// therefore cannot hold float32 values.
var ErrInvalidVectorLength = errors.New("vector bytes length is not a multiple of 4")

// Pack encodes a vector as little-endian float32 bytes for SQLite storage.
func Pack(v []float32) []byte {
	buf := make([]byte, len(v)*4)
	for i, f := range v {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(f))
	}
	return buf
}

// Unpack decodes bytes produced by Pack. It returns ErrInvalidVectorLength
// when the byte count is not a multiple of 4.
func Unpack(b []byte) ([]float32, error) {
	if len(b)%4 != 0 {
		return nil, fmt.Errorf("%w: got %d bytes", ErrInvalidVectorLength, len(b))
	}
	v := make([]float32, len(b)/4)
	for i := range v {
		v[i] = math.Float32frombits(binary.LittleEndian.Uint32(b[i*4:]))
	}
	return v, nil
}

// Cosine reports the cosine similarity of a and b in [-1, 1]. Mismatched
// lengths or zero-norm vectors return 0 rather than an error: a corrupt or
// incomplete row should never fail an entire search.
func Cosine(a, b []float32) float64 {
	if len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		av, bv := float64(a[i]), float64(b[i])
		dot += av * bv
		normA += av * av
		normB += bv * bv
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
