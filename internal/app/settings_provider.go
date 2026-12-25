package app

import (
	"net/url"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/config"
)

// A provider preset only links roles until the embedding role is customized.
func (s *Settings) linkedEmbeddingProvider() string {
	embed := s.cfg.EffectiveEmbeddingProvider()
	previous := configAIProvider(s.aiProvider)
	if s.menu.changeFor("provider") == nil || s.cfg.Semantic.Independent ||
		(previous != embed && previous != aiProviderDisabled) {
		return embed
	}
	if s.inlineProvider() == "openai" {
		return config.EmbeddingProviderOpenAI
	}
	return config.EmbeddingProviderOllama
}

func (s *Settings) inlineEmbeddingProvider() string {
	if d := s.menu.changeFor("embedProvider"); d != nil {
		return d.choice
	}
	return s.linkedEmbeddingProvider()
}

// Project the two role selections without applying connection drafts or
// modifying the original config.
func (s *Settings) providerConfig() config.Config {
	c := *s.cfg
	chatChange := s.menu.changeFor("provider") != nil
	if chatChange {
		c.AI.Provider = s.inlineProvider()
		switch c.AI.Provider {
		case aiProviderDisabled:
			return c
		case "openai":
			c.OpenAI.Model = firstNonEmptyString(c.OpenAI.Model, defaultOpenAIModel)
		case "claude":
			c.Claude.Model = firstNonEmptyString(c.Claude.Model, defaultClaudeModel)
		case "ollama":
			c.Ollama.Model = firstNonEmptyString(c.Ollama.Model, defaultOllamaModel)
			c.Ollama.Host = firstNonEmptyString(c.Ollama.Host, defaultOllamaHost)
		}
	}
	if chatChange || s.menu.changeFor("embedProvider") != nil {
		c.Semantic.Provider = s.inlineEmbeddingProvider()
		if c.Semantic.Provider != s.cfg.EffectiveEmbeddingProvider() {
			c.Semantic.Model = ""
		}
		c.Semantic.Model = c.EffectiveEmbeddingModel()
		if c.EffectiveEmbeddingProvider() == "ollama" && c.EmbeddingEndpoint() == "" {
			c.Semantic.OllamaHost = defaultOllamaHost
		}
	}
	return c
}

func (s *Settings) inlineProvider() string {
	if d := s.menu.changeFor("provider"); d != nil {
		return d.choice
	}
	return configAIProvider(s.aiProvider)
}

func (n *settingsMenu) recipientsChanged() bool {
	return n.changeFor("provider") != nil || n.changeFor("openaiEndpoint") != nil || n.changeFor("ollamaEndpoint") != nil ||
		n.changeFor("embedProvider") != nil || n.changeFor("embedOpenAIEndpoint") != nil || n.changeFor("embedOllamaEndpoint") != nil
}

func (n *settingsMenu) resetConsentDraft() {
	n.undo("ai")
	n.undo("background")
}

func (s *Settings) providerScopes() map[string]string {
	p := s.inlineProvider()
	scopes := map[string]string{}
	c := s.providerConfig()
	for _, r := range s.savedValues(settingsPanelSectionAI) {
		switch {
		case r.inline == "chat" || r.inline == "reasoning":
			scopes[r.inline] = p
		case r.inline == "embedProvider":
			scopes[r.inline] = "selection"
		case r.inline == "embeddings":
			scopes[r.inline] = c.EffectiveEmbeddingProvider()
		case r.isAPIKey() || r.isEndpoint():
			// These row IDs already identify the service, including when
			// chat and embeddings use the same connection.
			scopes[r.inline] = "connection"
		}
	}
	return scopes
}

// Only the currently displayed connections participate in review and save.
// Keep other drafts in memory so cycling back restores them, including keys.
func (s *Settings) switchProvider(row settingsValue, choice string) {
	n := &s.menu
	before := s.providerScopes()
	n.resetConsentDraft()
	if row.inline == "embedProvider" {
		s.setEmbeddingProvider(choice)
	} else if choice == configAIProvider(s.aiProvider) {
		n.undo("provider")
	} else {
		n.stage(row, &inlineEdit{section: settingsPanelSectionAI, choice: choice, value: providerName(choice), review: "AI sharing and background access require fresh consent."})
	}
	// A chat preset must not silently replace an embedding connection that
	// the user has already edited in this batch.
	if row.inline == "provider" && before["embeddings"] != "" && choice != aiProviderDisabled &&
		(n.changeFor("embeddings") != nil || n.hasEmbeddingConnectionEdit()) {
		s.setEmbeddingProvider(before["embeddings"])
	}
	// Restore the selection before deriving the model and credential scopes
	// when coming back from Disabled.
	if s.inlineProvider() != aiProviderDisabled {
		if d := n.parked["embedProvider/selection"]; d != nil {
			n.put("embedProvider", d)
			delete(n.parked, "embedProvider/selection")
		}
	}
	after := s.providerScopes()
	if n.parked == nil {
		n.parked = make(map[string]*inlineEdit)
	}
	for kind, scope := range before {
		if d := n.changeFor(kind); d != nil && after[kind] != scope {
			n.parked[kind+"/"+scope] = d
			n.undo(kind)
		}
	}
	for kind, scope := range after {
		id := kind + "/" + scope
		if d := n.parked[id]; d != nil {
			n.put(kind, d)
			delete(n.parked, id)
		}
	}
}

func (s *Settings) setEmbeddingProvider(choice string) {
	if choice == s.linkedEmbeddingProvider() {
		s.menu.undo("embedProvider")
		return
	}
	s.menu.put("embedProvider", &inlineEdit{section: settingsPanelSectionAI, choice: choice, value: providerName(choice), review: "Resets cached embeddings and AI permissions."})
}

func (n *settingsMenu) hasEmbeddingConnectionEdit() bool {
	return n.changeFor("embedOpenAIEndpoint") != nil || n.changeFor("embedOllamaEndpoint") != nil || n.changeFor("embedOpenAIKey") != nil
}

func (r settingsValue) isAPIKey() bool {
	return r.inline == "openaiKey" || r.inline == "claudeKey" || r.inline == "embedOpenAIKey"
}
func (r settingsValue) isEndpoint() bool {
	return r.inline == "openaiEndpoint" || r.inline == "ollamaEndpoint" || r.inline == "embedOpenAIEndpoint" || r.inline == "embedOllamaEndpoint"
}

func endpointURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || aipolicy.Validate(raw) != nil {
		return nil, false
	}
	return u, true
}

// Old URLs can contain secrets in paths, query strings or user info. Keep
// unfamiliar paths out of the read-only list, input defaults and review.
func endpointLabel(raw string) string {
	u, ok := endpointURL(raw)
	if !ok {
		return "Hidden URL"
	}
	if u.Path != "" && u.Path != "/" && u.Path != "/v1" && u.Path != "/v1/" {
		return u.Scheme + "://" + u.Host + "/…"
	}
	return raw
}

func keyLabel(key string) string {
	if strings.TrimSpace(key) == "" {
		return "Not set"
	}
	return "••••••••"
}

func (s *Settings) addProviderRows(add func(string, string, string, string, int, string)) {
	c := s.providerConfig()
	p := s.inlineProvider()
	original := providerName(configAIProvider(s.aiProvider))
	if s.aiSetupPreset == aiSetupPresetOpenAICompatible {
		original = "OpenAI-compatible"
	}
	add("Provider", original, "← → switch provider. For OpenAI-compatible services choose OpenAI and edit Endpoint. Enter opens setup before editing.", "", 0, "provider")
	if p != aiProviderDisabled {
		model := firstNonEmptyString(c.Ollama.Model, defaultOllamaModel)
		switch p {
		case "openai":
			model = firstNonEmptyString(c.OpenAI.Model, defaultOpenAIModel)
		case "claude", "anthropic":
			model = firstNonEmptyString(c.Claude.Model, defaultClaudeModel)
		}
		add("Chat model", model, "Used for chat, classification and writing.", "chat", 0, "chat")
		if p == "openai" {
			add("Reasoning", s.agentReasoningEffort, "Change chat reasoning effort.", "reasoning", 0, "reasoning")
		}
		switch p {
		case "openai":
			add("Endpoint", endpointLabel(firstNonEmptyString(c.OpenAI.BaseURL, defaultOpenAIBaseURL)), "OpenAI or compatible base URL. A new host needs a new API key.", "", 0, "openaiEndpoint")
			status := keyLabel(c.OpenAI.APIKey)
			if s.needsOpenAIKey() {
				status = "Key required"
			}
			add("API key", status, "Enter replaces the chat API key. Saved keys stay hidden.", "", 0, "openaiKey")
		case "claude", "anthropic":
			add("Endpoint", "https://api.anthropic.com", "Claude uses a fixed endpoint.", "", 0, "fixedEndpoint")
			add("API key", keyLabel(c.Claude.APIKey), "Enter replaces the Claude API key. Saved keys stay hidden.", "", 0, "claudeKey")
		case "ollama":
			add("Endpoint", endpointLabel(firstNonEmptyString(c.Ollama.Host, defaultOllamaHost)), "Ollama server URL, including the port.", "", 0, "ollamaEndpoint")
		}

		s.applyChatConnections(&c)
		add("Embed provider", providerName(s.linkedEmbeddingProvider()), "← → Ollama or OpenAI. Chat stays unchanged.", "", 0, "embedProvider")
		add("Embeddings", c.EffectiveEmbeddingModel(), "Change the model used for semantic search.", "embeddings", 0, "embeddings")
		if c.EffectiveEmbeddingProvider() == "openai" {
			add("Embed endpoint", endpointLabel(c.EmbeddingEndpoint()), "OpenAI-compatible embedding URL. A separate endpoint needs its own key.", "", 0, "embedOpenAIEndpoint")
			status := keyLabel(c.EmbeddingAPIKey())
			if s.menu.changeFor("embedOpenAIEndpoint") != nil {
				status = "Key required"
			}
			add("Embed API key", status, "Enter replaces only the embedding key. The chat key stays unchanged.", "", 0, "embedOpenAIKey")
		} else {
			add("Embed endpoint", endpointLabel(firstNonEmptyString(c.EmbeddingEndpoint(), defaultOllamaHost)), "Ollama server for embeddings only. No API key is needed.", "", 0, "embedOllamaEndpoint")
		}
	}
	add("AI sharing", settingSwitch(s.menu.ai && !s.menu.recipientsChanged()), "Review recipients and change AI access.", "ai", 0, "ai")
	add("Background AI", settingSwitch(s.menu.background && !s.menu.recipientsChanged()), "Allow automatic indexing and classification.", "background", 0, "background")
	if p != aiProviderDisabled {
		add("Test connection", s.menu.checks.label(), "", testConnectionAction, 0, "")
	}
}

func (s *Settings) needsOpenAIKey() bool {
	d := s.menu.changeFor("openaiEndpoint")
	if d == nil {
		return false
	}
	return !aipolicy.SameRecipient(firstNonEmptyString(s.cfg.OpenAI.BaseURL, defaultOpenAIBaseURL), d.choice)
}

func (s *Settings) applyChatConnections(c *config.Config) {
	if s.menu.pending == nil {
		return
	}
	for kind, d := range s.menu.pending.edits {
		switch kind {
		case "openaiEndpoint":
			c.OpenAI.BaseURL = d.choice
		case "ollamaEndpoint":
			c.Ollama.Host = d.choice
		case "openaiKey":
			c.OpenAI.APIKey = d.choice
		case "claudeKey":
			c.Claude.APIKey = d.choice
		}
	}
}

// Bind dedicated credentials to the embedding URL after resolving inherited
// chat values. Map iteration order must never choose the destination.
func (s *Settings) applyConnections(c *config.Config) {
	s.applyChatConnections(c)
	n := &s.menu
	if d := n.changeFor("embedOpenAIEndpoint"); d != nil {
		c.Semantic.OpenAIBaseURL = d.choice
		c.Semantic.OpenAIAPIKey = ""
	}
	if d := n.changeFor("embedOllamaEndpoint"); d != nil {
		c.Semantic.OllamaHost = d.choice
	}
	if d := n.changeFor("embedOpenAIKey"); d != nil {
		c.Semantic.OpenAIBaseURL = c.EmbeddingEndpoint()
		c.Semantic.OpenAIAPIKey = d.choice
	}
	if n.changeFor("embedProvider") != nil || n.hasEmbeddingConnectionEdit() {
		c.Semantic.Independent = true
	}
	if s.menu.recipientsChanged() {
		c.Sharing.AI, c.Sharing.Background = "", ""
		// An explicit agent credential must not follow an inherited host
		// or provider to a different service.
		if strings.TrimSpace(c.AI.Agent.APIKey) != "" {
			old := chatAgentProviderConfig(s.cfg)
			next := chatAgentProviderConfig(c)
			if old.Provider != next.Provider {
				c.AI.Agent.Provider = old.Provider
			}
			if old.BaseURL != next.BaseURL && c.AI.Agent.BaseURL == "" {
				c.AI.Agent.BaseURL = old.BaseURL
			}
		}
	}
}

func (s *Settings) needsReplacementKey(c *config.Config, embedding bool) bool {
	if embedding && c.Semantic.OpenAIBaseURL != "" {
		d := s.menu.changeFor("embedOpenAIKey")
		return d != nil && d.keyEndpoint != c.EmbeddingEndpoint()
	}
	if d := s.menu.changeFor("openaiKey"); d != nil {
		return d.keyEndpoint != firstNonEmptyString(c.OpenAI.BaseURL, defaultOpenAIBaseURL)
	}
	return s.needsOpenAIKey()
}

func (s *Settings) connectionError(c *config.Config) string {
	if c.EffectiveEmbeddingProvider() == "openai" && c.Semantic.OpenAIBaseURL != "" && s.needsReplacementKey(c, true) {
		return "Re-enter the Embed API key for this endpoint."
	}
	if c.EffectiveEmbeddingProvider() == "openai" && c.EmbeddingAPIKey() == "" && (s.menu.changeFor("embedOpenAIEndpoint") != nil || s.menu.changeFor("embedProvider") != nil) {
		return "Enter an Embed API key for the embedding endpoint."
	}
	if s.needsReplacementKey(c, false) {
		return "Enter an API key for the new OpenAI host."
	}
	if s.menu.changeFor("provider") != nil {
		switch c.AI.Provider {
		case "openai":
			if strings.TrimSpace(c.OpenAI.APIKey) == "" {
				return "Enter an OpenAI API key before saving."
			}
		case "claude":
			if strings.TrimSpace(c.Claude.APIKey) == "" {
				return "Enter a Claude API key before saving."
			}
		}
	}
	return ""
}
