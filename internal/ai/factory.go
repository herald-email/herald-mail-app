package ai

import (
	"fmt"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/config"
)

// NewFromConfig constructs the right AIClient based on cfg.AI.Provider.
// Returns (nil, nil) when no AI credentials are configured.
//
// IMPORTANT: This function returns a true nil interface value when no AI is
// configured, NOT a typed nil pointer. Callers must check: if client == nil { ... }
func NewFromConfig(cfg *config.Config) (AIClient, error) {
	if err := cfg.ValidateAIRecipients(); err != nil {
		return nil, err
	}
	fingerprint := cfg.SharingFingerprint("ai")
	reviewFingerprint := cfg.GoogleReviewFingerprint("ai")
	guard := func(client *ManagedClient) AIClient {
		client.consent = func(background bool) error {
			if cfg.SharingFingerprint("ai") != fingerprint || (cfg.RequiresGoogleDataReview() && cfg.GoogleReviewFingerprint("ai") != reviewFingerprint) {
				return fmt.Errorf("AI destinations changed; rebuild client after consent")
			}
			if err := cfg.CheckSharing("ai"); err != nil {
				return err
			}
			if background {
				return cfg.CheckSharing("background")
			}
			return nil
		}
		return client
	}
	embeddingProvider := cfg.EffectiveEmbeddingProvider()
	embeddingModel := cfg.EffectiveEmbeddingModel()
	embeddingURL := cfg.EmbeddingEndpoint()
	embeddingKey := cfg.EmbeddingAPIKey()
	if cfg.AI.Provider != "disabled" && embeddingProvider == config.EmbeddingProviderOpenAI && embeddingKey == "" && (cfg.Semantic.OpenAIBaseURL != "" || cfg.AI.Provider != "openai") {
		return nil, fmt.Errorf("OpenAI embeddings require an API key")
	}
	wrapLocal := func(client AIClient) AIClient {
		if client == nil {
			return nil
		}
		return guard(NewManagedClient(client, ManagedConfig{
			MaxConcurrency:                  cfg.AI.LocalMaxConcurrency,
			QueueLimit:                      cfg.AI.BackgroundQueueLimit,
			PauseBackgroundWhileInteractive: cfg.AI.PauseBackgroundWhileInteractive,
		}))
	}
	wrapExternal := func(client AIClient) AIClient {
		if client == nil {
			return nil
		}
		return guard(NewManagedClient(client, ManagedConfig{
			MaxConcurrency:                  cfg.AI.ExternalMaxConcurrency,
			QueueLimit:                      cfg.AI.BackgroundQueueLimit,
			PauseBackgroundWhileInteractive: false,
		}))
	}
	newOllamaEmbedding := func() AIClient {
		if embeddingURL == "" {
			return nil
		}
		ollama := New(embeddingURL, cfg.Ollama.Model)
		if embeddingModel != "" {
			ollama.SetEmbeddingModel(embeddingModel)
		}
		return wrapLocal(ollama)
	}
	newOpenAIEmbedding := func() AIClient {
		if embeddingKey == "" {
			return nil
		}
		openai := NewOpenAICompatClient(embeddingKey, embeddingURL, cfg.OpenAI.Model)
		if embeddingModel != "" {
			openai.SetEmbeddingModel(embeddingModel)
		}
		return wrapExternal(openai)
	}
	embeddingClient := func() AIClient {
		switch embeddingProvider {
		case config.EmbeddingProviderOpenAI:
			return newOpenAIEmbedding()
		default:
			return newOllamaEmbedding()
		}
	}

	switch strings.ToLower(strings.TrimSpace(cfg.AI.Provider)) {
	case "disabled":
		return nil, nil

	case "claude", "anthropic":
		if cfg.Claude.APIKey == "" {
			return nil, nil
		}
		claude := wrapExternal(NewClaudeClient(cfg.Claude.APIKey, cfg.Claude.Model))
		if embedding := embeddingClient(); embedding != nil {
			return NewCompositeClient(claude, embedding), nil
		}
		return claude, nil

	case "openai":
		if cfg.OpenAI.APIKey == "" {
			return nil, nil
		}
		openaiBase := NewOpenAICompatClient(cfg.OpenAI.APIKey, strings.TrimSpace(cfg.OpenAI.BaseURL), cfg.OpenAI.Model)
		if embeddingProvider == config.EmbeddingProviderOpenAI && embeddingModel != "" {
			openaiBase.SetEmbeddingModel(embeddingModel)
		}
		openai := wrapExternal(openaiBase)
		if embeddingProvider != config.EmbeddingProviderOpenAI || cfg.Semantic.OpenAIBaseURL != "" || cfg.Semantic.OpenAIAPIKey != "" {
			if embedding := embeddingClient(); embedding != nil {
				return NewCompositeClient(openai, embedding), nil
			}
		}
		return openai, nil

	default: // "ollama" or empty
		if cfg.Ollama.Host == "" {
			return nil, nil
		}
		c := New(strings.TrimSpace(cfg.Ollama.Host), cfg.Ollama.Model)
		if embeddingProvider == config.EmbeddingProviderOllama && embeddingModel != "" {
			c.SetEmbeddingModel(embeddingModel)
		}
		ollama := wrapLocal(c)
		if embeddingProvider != config.EmbeddingProviderOllama || cfg.Semantic.OllamaHost != "" {
			if embedding := embeddingClient(); embedding != nil {
				return NewCompositeClient(ollama, embedding), nil
			}
		}
		return ollama, nil
	}
}
