package config

import "strings"

// EmbeddingEndpoint inherits the existing provider connection until the
// embedding role is given its own destination.
func (c *Config) EmbeddingEndpoint() string {
	if c.EffectiveEmbeddingProvider() == EmbeddingProviderOpenAI {
		return valueOr(c.Semantic.OpenAIBaseURL, valueOr(c.OpenAI.BaseURL, "https://api.openai.com/v1"))
	}
	return valueOr(c.Semantic.OllamaHost, strings.TrimSpace(c.Ollama.Host))
}

// Never forward a general-purpose credential to a separate embedding URL.
func (c *Config) EmbeddingAPIKey() string {
	if c.EffectiveEmbeddingProvider() != EmbeddingProviderOpenAI {
		return ""
	}
	if c.Semantic.OpenAIAPIKey != "" || c.Semantic.OpenAIBaseURL != "" {
		return c.Semantic.OpenAIAPIKey
	}
	return c.OpenAI.APIKey
}
