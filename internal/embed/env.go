package embed

import (
	"fmt"
	"os"
	"strings"
)

// FromEnv builds the configured Embedder from environment variables:
//
//	EMBED_PROVIDER  "openai" or "ollama"; unset or empty disables embeddings
//	                (the application then serves keyword-only search)
//	EMBED_MODEL     model override; each provider has a sensible default
//	EMBED_BASE_URL  API host override (OpenAI-compatible gateway or Ollama)
//	OPENAI_API_KEY  required when EMBED_PROVIDER=openai
//
// A disabled configuration returns (nil, nil): callers treat a nil Embedder
// as "semantic search off" rather than an error.
func FromEnv() (Embedder, error) {
	provider := strings.ToLower(strings.TrimSpace(os.Getenv("EMBED_PROVIDER")))
	switch provider {
	case "":
		return nil, nil
	case "openai":
		apiKey := os.Getenv("OPENAI_API_KEY")
		if apiKey == "" {
			return nil, fmt.Errorf("EMBED_PROVIDER=openai requires OPENAI_API_KEY to be set")
		}
		return NewOpenAI(OpenAIConfig{
			BaseURL: os.Getenv("EMBED_BASE_URL"),
			APIKey:  apiKey,
			Model:   os.Getenv("EMBED_MODEL"),
		}), nil
	case "ollama":
		return NewOllama(OllamaConfig{
			BaseURL: os.Getenv("EMBED_BASE_URL"),
			Model:   os.Getenv("EMBED_MODEL"),
		}), nil
	default:
		return nil, fmt.Errorf("unknown EMBED_PROVIDER %q (want \"openai\" or \"ollama\")", provider)
	}
}
