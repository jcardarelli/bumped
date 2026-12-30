package embed

import (
	"context"
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPackUnpackRoundTrip(t *testing.T) {
	vector := []float32{0, -1, 1, 0.5, math.Pi, float32(math.Inf(1))}
	packed := Pack(vector)
	assert.Len(t, packed, len(vector)*4)

	got, err := Unpack(packed)
	require.NoError(t, err)
	assert.Equal(t, vector, got, "round trip must be bit-exact (including +/-Inf)")
}

func TestPackEmpty(t *testing.T) {
	packed := Pack(nil)
	assert.Empty(t, packed)
	got, err := Unpack(nil)
	require.NoError(t, err)
	assert.Empty(t, got)
}

func TestUnpackRejectsPartialFloat(t *testing.T) {
	_, err := Unpack([]byte{1, 2, 3})
	assert.ErrorIs(t, err, ErrInvalidVectorLength)
}

func TestCosine(t *testing.T) {
	tests := []struct {
		name string
		a, b []float32
		want float64
	}{
		{"identical", []float32{1, 2, 3}, []float32{1, 2, 3}, 1},
		{"scaled same direction", []float32{1, 1}, []float32{7, 7}, 1},
		{"orthogonal", []float32{1, 0}, []float32{0, 1}, 0},
		{"opposite", []float32{1, 1}, []float32{-1, -1}, -1},
		{"mismatched lengths", []float32{1, 2}, []float32{1}, 0},
		{"zero vector", []float32{0, 0}, []float32{1, 0}, 0},
		{"both zero", []float32{}, []float32{}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, Cosine(tt.a, tt.b), 1e-9)
		})
	}
}

func TestStaticEmbedder(t *testing.T) {
	e := NewStatic("test-model", map[string][]float32{
		"seafood": {1, 0, 0},
		"pizza":   {0, 1, 0},
	})
	assert.Equal(t, "test-model", e.Model())

	vectors, err := e.Embed(context.Background(), []string{"a seafood tower", "unknown text", "pizza slice", "PIZZA"})
	require.NoError(t, err)
	require.Len(t, vectors, 4)
	assert.Equal(t, []float32{1, 0, 0}, vectors[0], "substring match wins")
	assert.Equal(t, []float32{0, 0, 0}, vectors[1], "unknown text gets the zero vector")
	assert.Equal(t, []float32{0, 1, 0}, vectors[2], "substring matches the configured key")
	assert.Equal(t, []float32{0, 0, 0}, vectors[3], "matching is case-sensitive")

	// Returned vectors are copies: mutating them must not affect the fake.
	vectors[0][0] = 42
	again, err := e.Embed(context.Background(), []string{"seafood"})
	require.NoError(t, err)
	assert.Equal(t, []float32{1, 0, 0}, again[0])
}

func TestFromEnv(t *testing.T) {
	t.Run("disabled by default", func(t *testing.T) {
		t.Setenv("EMBED_PROVIDER", "")
		e, err := FromEnv()
		require.NoError(t, err)
		assert.Nil(t, e, "unset provider must disable embeddings, not fail")
	})

	t.Run("openai requires a key", func(t *testing.T) {
		t.Setenv("EMBED_PROVIDER", "openai")
		t.Setenv("OPENAI_API_KEY", "")
		_, err := FromEnv()
		assert.Error(t, err)
	})

	t.Run("openai configured", func(t *testing.T) {
		t.Setenv("EMBED_PROVIDER", "OpenAI ") // trimmed and lowercased
		t.Setenv("OPENAI_API_KEY", "key123")
		t.Setenv("EMBED_MODEL", "text-embedding-3-large")
		t.Setenv("EMBED_BASE_URL", "https://proxy.example/v1")
		e, err := FromEnv()
		require.NoError(t, err)
		openai, ok := e.(*OpenAI)
		require.True(t, ok)
		assert.Equal(t, "text-embedding-3-large", openai.Model())
		assert.Equal(t, "https://proxy.example/v1", openai.baseURL)
		assert.Equal(t, "key123", openai.apiKey)
	})

	t.Run("ollama defaults", func(t *testing.T) {
		t.Setenv("EMBED_PROVIDER", "ollama")
		t.Setenv("EMBED_MODEL", "")
		t.Setenv("EMBED_BASE_URL", "")
		e, err := FromEnv()
		require.NoError(t, err)
		ollama, ok := e.(*Ollama)
		require.True(t, ok)
		assert.Equal(t, DefaultOllamaModel, ollama.Model())
		assert.Equal(t, DefaultOllamaBaseURL, ollama.baseURL)
	})

	t.Run("unknown provider", func(t *testing.T) {
		t.Setenv("EMBED_PROVIDER", "weaviate")
		_, err := FromEnv()
		assert.Error(t, err)
	})
}
