package embed

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOpenAIEmbed(t *testing.T) {
	var gotPath string
	var gotAuth string
	var gotRequest openAIRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		body, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(body, &gotRequest))
		// Respond out of order on purpose: the client must restore input order.
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[
			{"index": 1, "embedding": [0.5, -0.5]},
			{"index": 0, "embedding": [1.0, 0.0]}
		]}`))
	}))
	defer server.Close()

	e := NewOpenAI(OpenAIConfig{BaseURL: server.URL, APIKey: "test-key", Model: "embed-test"})
	vectors, err := e.Embed(context.Background(), []string{"first", "second"})
	require.NoError(t, err)

	assert.Equal(t, "/embeddings", gotPath, "client appends /embeddings to the configured base URL")
	assert.Equal(t, "Bearer test-key", gotAuth)
	assert.Equal(t, "embed-test", gotRequest.Model)
	assert.Equal(t, []string{"first", "second"}, gotRequest.Input)
	assert.Equal(t, [][]float32{{1, 0}, {0.5, -0.5}}, vectors, "vectors must follow input order, not server order")
}

func TestOpenAIEmbedDefaults(t *testing.T) {
	e := NewOpenAI(OpenAIConfig{})
	assert.Equal(t, DefaultOpenAIModel, e.Model())
	assert.Equal(t, DefaultOpenAIBaseURL, e.baseURL)
}

func TestOpenAIEmbedErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()

	e := NewOpenAI(OpenAIConfig{BaseURL: server.URL, APIKey: "nope"})
	_, err := e.Embed(context.Background(), []string{"x"})
	assert.ErrorContains(t, err, "401")
}

func TestOpenAIEmbedCountMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"index":0,"embedding":[1.0]}]}`))
	}))
	defer server.Close()

	e := NewOpenAI(OpenAIConfig{BaseURL: server.URL})
	_, err := e.Embed(context.Background(), []string{"one", "two"})
	assert.ErrorContains(t, err, "1 vectors for 2 texts")
}

func TestOllamaEmbed(t *testing.T) {
	var gotPath string
	var gotRequest ollamaRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		body, _ := io.ReadAll(r.Body)
		require.NoError(t, json.Unmarshal(body, &gotRequest))
		_, _ = w.Write([]byte(`{"embeddings":[[1.0, 2.0],[3.0, 4.0]]}`))
	}))
	defer server.Close()

	e := NewOllama(OllamaConfig{BaseURL: server.URL, Model: "nomic-embed-text"})
	vectors, err := e.Embed(context.Background(), []string{"a", "b"})
	require.NoError(t, err)

	assert.Equal(t, "/api/embed", gotPath)
	assert.Equal(t, "nomic-embed-text", gotRequest.Model)
	assert.Equal(t, []string{"a", "b"}, gotRequest.Input)
	assert.Equal(t, [][]float32{{1, 2}, {3, 4}}, vectors)
}

func TestOllamaEmbedErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "model not found", http.StatusNotFound)
	}))
	defer server.Close()

	e := NewOllama(OllamaConfig{BaseURL: server.URL})
	_, err := e.Embed(context.Background(), []string{"x"})
	assert.ErrorContains(t, err, "404")
}
