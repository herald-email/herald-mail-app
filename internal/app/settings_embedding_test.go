package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsInlineEmbeddingProvider(t *testing.T) {
	c := ollamaAppConfig("https://chat.test", "local-chat", "local-embed")
	c.OpenAI.APIKey = "other-key"
	c.OpenAI.BaseURL = "https://other.test/v1"
	c.OpenAI.EmbeddingModel = "default-cloud"
	c.GrantSharing(true, true, true)
	s := inlineRow(t, c, settingsPanelSectionAI, "Embed provider")
	batchKey(t, s, tea.KeyRight)
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "local-chat") || !strings.Contains(v, "default-cloud") || !strings.Contains(v, "Embed API key") {
		t.Fatal("wrong embedding rows")
	}
	focusAIValue(t, s, "Embeddings")
	replaceInlineText(t, s, "cloud-embedding")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "https://vectors.test/v1")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "hidden-embedding-key")
	if strings.Contains(stripANSI(s.renderPanel()), "hidden-embedding-key") {
		t.Fatal("key exposed")
	}
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Embed provider")
	batchKey(t, s, tea.KeyLeft)
	if v := stripANSI(s.renderPanel()); strings.Contains(v, "Embed API key") || !strings.Contains(v, "local-embed") || s.menu.pending != nil {
		t.Fatal("did not restore original embedding connection")
	}
	batchKey(t, s, tea.KeyRight, 'r')
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "cloud-embedding") || !strings.Contains(v, "vectors.test") || strings.Contains(v, "hidden-embedding-key") || strings.Contains(v, "other-key") {
		t.Fatal("bad embedding review")
	}
	batchKey(t, s, tea.KeyEscape)
	saved := providerSave(t, s)
	if saved.AI != c.AI || saved.Ollama != c.Ollama || saved.OpenAI.APIKey != c.OpenAI.APIKey || saved.OpenAI.BaseURL != c.OpenAI.BaseURL || saved.EffectiveEmbeddingProvider() != "openai" || saved.EffectiveEmbeddingModel() != "cloud-embedding" {
		t.Fatal("chat changed or embedding fields lost")
	}
	if saved.Sharing.MCP != c.Sharing.MCP || saved.Sharing.AI != "" || saved.Sharing.Background != "" || !strings.Contains(saved.SharingRecipientOrigins(), "vectors.test") {
		t.Fatal("wrong grants")
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := saved.Save(path); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || strings.Contains(string(raw), "hidden-embedding-key") {
		t.Fatal("embedding key must be protected")
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.EmbeddingAPIKey() != "hidden-embedding-key" || loaded.EffectiveEmbeddingModel() != "cloud-embedding" || loaded.EffectiveEmbeddingProvider() != "openai" || loaded.EmbeddingEndpoint() != "https://vectors.test/v1" || !loaded.Semantic.Independent {
		t.Fatal("connection lost on reload")
	}
}

func TestSettingsInlineEmbeddingSeparateOpenAI(t *testing.T) {
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.BaseURL = "https://chat.test/v1"
	c.OpenAI.APIKey = "chat-secret"
	c.GrantSharing(true, true, true)
	s := inlineRow(t, c, settingsPanelSectionAI, "Embed endpoint")
	replaceInlineText(t, s, "https://emb.test/v1")
	batchKey(t, s, tea.KeyEnter)
	if _, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}); cmd != nil || !strings.Contains(s.panelStatus, "API key") {
		t.Fatal("reused chat credential at new host")
	}
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "vector-secret")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "AI sharing")
	batchKey(t, s, tea.KeySpace, 'r')
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "emb.test") || strings.Contains(v, "secret") {
		t.Fatal("missing recipient or exposed a key")
	}
	for i := 0; i < 40 && strings.Contains(s.keyHints(), "enter more"); i++ {
		batchKey(t, s, tea.KeyDown)
	}
	saved := saveInline(t, s)
	if saved.OpenAI != c.OpenAI || saved.CheckSharing("ai") != nil || saved.CheckSharing("background") == nil || saved.EffectiveEmbeddingIdentity() == c.EffectiveEmbeddingIdentity() {
		t.Fatal("incorrect split or cache identity")
	}
}

func TestSettingsInlineEmbeddingCompactReview(t *testing.T) {
	c := ollamaAppConfig("https://chat.test", "local-chat", "local-embed")
	c.AI.Provider = "openai"
	c.Semantic.Provider = "ollama"
	c.OpenAI.APIKey = "chat-only"
	s := inlineRow(t, c, settingsPanelSectionAI, "Embed provider")
	batchKey(t, s, tea.KeyRight)
	v := stripANSI(s.renderPanel())
	for _, label := range []string{"Provider ", "Embed endpoint", "Embed API key", "Background AI", "permissions"} {
		if !strings.Contains(v, label) {
			t.Fatalf("80x24 switch hid %s", label)
		}
	}
}

func TestSettingsInlineEmbeddingConnectionBeforeChat(t *testing.T) {
	c := ollamaAppConfig("https://chat.test", "local-chat", "local-embed")
	c.AI.Provider = "openai"
	c.Semantic.Provider = "openai"
	c.OpenAI.APIKey = "chat-only"
	c.Claude.APIKey = "claude-only"
	s := inlineRow(t, c, settingsPanelSectionAI, "Embed endpoint")
	replaceInlineText(t, s, "https://vectors.test/v1")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "embed-only")
	batchKey(t, s, tea.KeyEnter, tea.KeyHome, tea.KeyRight)
	saved := providerSave(t, s)
	if saved.AI.Provider != "claude" || saved.EffectiveEmbeddingProvider() != "openai" || saved.EmbeddingEndpoint() != "https://vectors.test/v1" || saved.EmbeddingAPIKey() != "embed-only" {
		t.Fatal("changing chat replaced customized embedding connection")
	}
}
