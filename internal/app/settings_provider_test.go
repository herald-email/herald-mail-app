package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func focusAIValue(t *testing.T, s *Settings, label string) {
	t.Helper()
	batchKey(t, s, tea.KeyHome)
	for _, row := range s.savedValues(settingsPanelSectionAI) {
		if row.label == label {
			return
		}
		batchKey(t, s, tea.KeyDown)
	}
	t.Fatalf("missing %s", label)
}

func providerSave(t *testing.T, s *Settings) *config.Config {
	t.Helper()
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatalf("save failed: %s", s.panelStatus)
	}
	msg := cmd().(SettingsSavedMsg)
	if !msg.Inline {
		t.Fatal("expected inline save")
	}
	return msg.Config
}

func TestSettingsInlineProviderSwitch(t *testing.T) {
	cfg := ollamaAppConfig("http://localhost:11434", "local", "local-embed")
	cfg.GrantSharing(true, true, true)
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Provider")
	batchKey(t, s, tea.KeyRight)
	if view := stripANSI(s.renderPanel()); !strings.Contains(view, "OpenAI") || !strings.Contains(view, "API key") || strings.Contains(view, "Provider preset") {
		t.Fatal("provider did not switch in place")
	}
	focusAIValue(t, s, "Endpoint")
	replaceInlineText(t, s, "https://models.example.test/v1")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "new-secret-value")
	if strings.Contains(stripANSI(s.renderPanel()), "new-secret-value") {
		t.Fatal("typing exposed API key")
	}
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Chat model")
	replaceInlineText(t, s, "team/chat")
	batchKey(t, s, tea.KeyDown)
	focusAIValue(t, s, "Embeddings")
	replaceInlineText(t, s, "team/embed")
	batchKey(t, s, tea.KeyEnter, 'r')
	if v := stripANSI(s.renderPanel()); strings.Contains(v, "new-secret-value") || !strings.Contains(v, "models.example.test") {
		t.Fatal("incorrect review")
	}
	batchKey(t, s, tea.KeyEscape)
	c := providerSave(t, s)
	if c.AI.Provider != "openai" || c.OpenAI.APIKey != "new-secret-value" || c.OpenAI.BaseURL != "https://models.example.test/v1" || c.OpenAI.Model != "team/chat" || c.EffectiveEmbeddingProvider() != "openai" || c.EffectiveEmbeddingModel() != "team/embed" {
		t.Fatal("incomplete batch")
	}
	if c.Sharing.AI != "" || c.Sharing.Background != "" || c.Sharing.MCP != cfg.Sharing.MCP || c.Ollama != cfg.Ollama || cfg.OpenAI.APIKey != "" {
		t.Fatal("cross-provider change or stale grants")
	}
}

func TestSettingsInlineProviderEndpoint(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "existing-secret"
	cfg.GrantSharing(true, true, true)
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Endpoint")
	for _, bad := range []string{"localhost:123", "https://user:pass@host.test", "https://example.test?token=bad", "ftp://bad.test"} {
		replaceInlineText(t, s, bad)
		batchKey(t, s, tea.KeyEnter)
		if s.panelStatus == "" || s.menu.pending != nil {
			t.Fatal("accepted invalid URL")
		}
		batchKey(t, s, tea.KeyEscape)
	}
	replaceInlineText(t, s, "https://remote.example.test/v1")
	batchKey(t, s, tea.KeyEnter)
	if _, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}); cmd != nil || s.done || !strings.Contains(s.panelStatus, "API key") {
		t.Fatal("sent stored credentials to a different destination")
	}
	focusAIValue(t, s, "API key")
	replaceInlineText(t, s, "replacement-secret")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "AI sharing")
	batchKey(t, s, tea.KeySpace, tea.KeyDown, tea.KeySpace, 'r')
	v := stripANSI(s.renderPanel())
	if strings.Contains(v, "existing-secret") || strings.Contains(v, "replacement-secret") || !strings.Contains(v, "remote.example.test") {
		t.Fatal("incorrect review of new recipients")
	}
	for i := 0; i < 30 && strings.Contains(s.keyHints(), "enter more"); i++ {
		batchKey(t, s, tea.KeyDown)
	}
	c := saveInline(t, s)
	if c.CheckSharing("ai") != nil || c.CheckSharing("background") != nil || c.OpenAI.APIKey != "replacement-secret" {
		t.Fatal("wrong renewed consent")
	}
}

func TestSettingsInlineProviderKeyIsolation(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "original-key"
	cfg.Claude.APIKey = "claude-key"
	cfg.Semantic.Provider = "ollama"
	cfg.GrantSharing(true, true, true)
	s := inlineRow(t, cfg, settingsPanelSectionAI, "API key")
	replaceInlineText(t, s, "replacement-key")
	batchKey(t, s, tea.KeyEnter, tea.KeyHome, tea.KeyRight)
	if !strings.Contains(stripANSI(s.renderPanel()), "Claude") {
		t.Fatal("missing Claude")
	}
	focusAIValue(t, s, "API key")
	replaceInlineText(t, s, "discard-this")
	batchKey(t, s, tea.KeyEscape, tea.KeyHome, tea.KeyLeft)
	c := providerSave(t, s)
	if c.OpenAI.APIKey != "replacement-key" || c.Claude.APIKey != cfg.Claude.APIKey || c.Sharing != cfg.Sharing || c.Semantic != cfg.Semantic {
		t.Fatal("lost scoped key or changed another provider")
	}
}

func TestSettingsInlineProviderOllama(t *testing.T) {
	cfg := ollamaAppConfig("http://localhost:11434", "local", "local-embed")
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Endpoint")
	replaceInlineText(t, s, "http://localhost:11435")
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("no save")
	}
	msg := cmd().(SettingsSavedMsg)
	if !msg.ValidateOllamaModels || msg.Config.Ollama.Host != "http://localhost:11435" {
		t.Fatal("must validate changed Ollama host")
	}
}

func TestSettingsInlineProviderCycle(t *testing.T) {
	cfg := ollamaAppConfig("http://localhost:11434", "old-chat", "old-embed")
	cfg.Claude.APIKey = "claude-existing"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Provider")
	batchKey(t, s, tea.KeyRight, tea.KeyDown)
	replaceInlineText(t, s, "cloud-chat")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "API key")
	replaceInlineText(t, s, "cloud-key")
	batchKey(t, s, tea.KeyEnter, tea.KeyHome, tea.KeyRight)
	if strings.Contains(stripANSI(s.renderPanel()), "cloud-chat") {
		t.Fatal("OpenAI-only model moved to Claude")
	}
	focusAIValue(t, s, "API key")
	replaceInlineText(t, s, "claude-only")
	c := providerSave(t, s)
	if c.AI.Provider != "claude" || c.Claude.APIKey != "claude-only" || c.Claude.Model == "cloud-chat" || c.OpenAI != cfg.OpenAI {
		t.Fatal("saved inactive credentials or model")
	}
}

func TestSettingsInlineProviderInvalidatesPendingGrant(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "original-key"
	cfg.GrantSharing(false, false, true)
	s := inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	batchKey(t, s, tea.KeySpace)
	focusAIValue(t, s, "Endpoint")
	replaceInlineText(t, s, "https://other.example.test/v1")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "new-provider-key")
	c := providerSave(t, s)
	if c.Sharing.AI != "" || c.Sharing.Background != "" || c.Sharing.MCP != cfg.Sharing.MCP {
		t.Fatal("pending grants crossed destinations")
	}
}

func TestSettingsInlineProviderAgentKey(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "old-key"
	cfg.AI.Agent.APIKey = "agent-only"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Endpoint")
	replaceInlineText(t, s, "https://gateway.test/v1")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "new-key")
	next := providerSave(t, s)
	agent := chatAgentProviderConfig(next)
	if agent.BaseURL != defaultOpenAIBaseURL || agent.APIKey != "agent-only" {
		t.Fatal("agent credential changed destinations")
	}
}
