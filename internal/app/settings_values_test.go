package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/memory"
)

func TestSettingsValuesBrowseBeforeEditing(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "do-not-show-this-key"
	cfg.OpenAI.Model = "custom-chat"
	cfg.Semantic.Provider = "openai"
	cfg.OpenAI.EmbeddingModel = "custom-embed"
	cfg.GrantSharing(true, false, true)
	s := NewSettings(SettingsModePanel, cfg)
	s.setSize(80, 24)
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	view := stripANSI(s.renderPanel())
	for _, want := range []string{"OpenAI", "custom-chat", "custom-embed", "On", "Off"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in saved values:\n%s", want, view)
		}
	}
	if strings.Contains(view, cfg.OpenAI.APIKey) {
		t.Fatal("key exposed")
	}
	for _, code := range []rune{tea.KeyEnter, tea.KeyDown} {
		s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: code})
	}
	if view := stripANSI(s.renderPanel()); !strings.Contains(view, "› Chat model") || strings.Contains(view, "Provider preset") {
		t.Fatalf("expected a selected setting before editing:\n%s", view)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeySpace})
	if !strings.Contains(stripANSI(s.renderPanel()), "custom-chat") {
		t.Fatal("model must start at its saved value")
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	if !strings.Contains(stripANSI(s.renderPanel()), "› Chat model") {
		t.Fatal("lost row after cancel")
	}
}

func TestSettingsMemoriesLoadsWithoutBlocking(t *testing.T) {
	cfg := &config.Config{Memories: memory.DefaultSettings()}
	cfg.Memories.Directory = t.TempDir()
	s := NewSettings(SettingsModePanel, cfg)
	s.setSize(120, 42)
	s.menu.selectCategory(settingsPanelSectionMemories)
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.form == nil {
		_, cmd = s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	if !strings.Contains(stripANSI(s.renderPanel()), "Memory records: loading") {
		t.Fatal("the first display must precede store reads")
	}
	pumpSettingsCommandForTest(t, s, cmd, 0)
	if !strings.Contains(stripANSI(s.renderPanel()), "Memory records: total 0") {
		t.Fatal("missing counts after asynchronous read")
	}
}

func TestSettingsValuesIsolatedSaves(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "keep-this"
	cfg.OpenAI.Model = "original"
	cfg.OpenAI.BaseURL = "https://example.test/my-key"
	cfg.GrantSharing(true, false, true)
	for _, action := range []string{"chat", "embeddings", "ai", "background"} {
		t.Run(action, func(t *testing.T) {
			s := NewSettings(SettingsModePanel, cfg)
			s.setSize(80, 24)
			s.menu.selectCategory(settingsPanelSectionAI)
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyRight})
			for i, r := range s.savedValues(settingsPanelSectionAI) {
				if r.action == action {
					s.menu.row = i
					break
				}
			}
			open := tea.KeyPressMsg{Code: tea.KeyEnter}
			if action == "chat" || action == "embeddings" {
				open.Code = tea.KeySpace
			}
			s, _ = updateAndPumpSettingsForTest(t, s, open)
			if s.menu.edit.action != action || strings.Contains(stripANSI(s.renderPanel()), "private") || strings.Contains(stripANSI(s.renderPanel()), "my-key") {
				t.Fatal("incorrect editor or exposed credentials")
			}
			if action == "ai" || action == "background" {
				if got := s.buildConfig(); got.Sharing != cfg.Sharing {
					t.Fatal("opening an editor changed an existing grant")
				}
				s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyLeft})
			} else {
				s = updateSettingsForTest(t, s, keyRunes("x"))
			}
			s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
			saveKey := tea.KeyPressMsg{Code: tea.KeyEnter}
			if action == "chat" || action == "embeddings" {
				saveKey = tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
			}
			_, messages := updateAndPumpSettingsForTest(t, s, saveKey)
			for _, m := range messages {
				if msg, ok := m.(SettingsSavedMsg); ok {
					got := msg.Config
					if got.OpenAI.APIKey != cfg.OpenAI.APIKey || got.Sharing.MCP != cfg.Sharing.MCP {
						t.Fatal("unrelated data changed")
					}
					switch action {
					case "chat":
						if got.OpenAI.Model == cfg.OpenAI.Model || got.Sharing != cfg.Sharing {
							t.Fatal("chat save changed unrelated permissions or lost edits")
						}
					case "embeddings":
						if got.Semantic.Model == "" || got.OpenAI.EmbeddingModel != got.Semantic.Model || got.Sharing != cfg.Sharing {
							t.Fatal("invalid embedding edit")
						}
					case "ai":
						if got.Sharing.AI != "" || got.Sharing.Background != "" {
							t.Fatal("AI not revoked")
						}
					case "background":
						if got.CheckSharing("background") != nil || got.Sharing.AI != cfg.Sharing.AI {
							t.Fatal("background decision not applied")
						}
					}
					return
				}
			}
			t.Fatal("missing save")
		})
	}
}

func TestSettingsMemoriesDiscardsLateCounts(t *testing.T) {
	s := NewSettings(SettingsModePanel, &config.Config{Memories: memory.DefaultSettings()})
	s.setSize(80, 24)
	s.menu.selectCategory(settingsPanelSectionMemories)
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	s.Update(enter)
	s.Update(enter)
	old := s.form
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	s.Update(enter)
	defer s.cancelMemoryStats()
	s.Update(settingsMemoryStatsMsg{form: old, stats: memory.StoreStats{Total: 77}})
	if s.memoryStoreStats.Total == 77 || !s.memoryStatsLoading {
		t.Fatal("old result reached a new editor")
	}
	s.Update(settingsMemoryStatsMsg{form: s.form, stats: memory.StoreStats{Unavailable: true}})
	if !strings.Contains(s.memoryStoreStatsLine(), "unavailable") {
		t.Fatal("expected recoverable unavailable state")
	}
}

func replaceInlineText(t *testing.T, s *Settings, v string) {
	t.Helper()
	open := tea.KeyPressMsg{Code: tea.KeyEnter}
	if r, ok := s.textRow(); ok && r.isModel() {
		open.Code = tea.KeySpace
	}
	s.Update(open)
	if s.form != nil || !strings.Contains(s.keyHints(), "typing") && !strings.Contains(s.keyHints(), "stage") {
		t.Fatalf("not editing in the panel: %s", s.keyHints())
	}
	s.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	s.Update(tea.PasteMsg{Content: v})
}

func TestSettingsInlineTextBatch(t *testing.T) {
	cfg := ollamaAppConfig("http://ollama.test", "old-chat", "old-embed")
	cfg.AI.Provider = "openai"
	cfg.OpenAI.Model = "prior"
	cfg.OpenAI.APIKey = "unchanged"
	cfg.Semantic.Provider = "openai"
	cfg.Semantic.Model = "prior-embedding"
	cfg.GrantSharing(true, true, true)
	s := inlineRow(t, cfg, settingsPanelSectionSync, "IMAP IDLE")
	batchKey(t, s, tea.KeySpace, tea.KeyTab, tea.KeyUp, tea.KeyUp, tea.KeyTab, tea.KeyDown)
	replaceInlineText(t, s, "org/chat")
	for _, ch := range "-r/jk:1" {
		s.Update(keyRunes(string(ch)))
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if s.done || s.form != nil || !strings.Contains(stripANSI(s.renderPanel()), "org/chat-r/jk:1") {
		t.Fatal("typed shortcuts escaped text entry or moving down lost text")
	}
	focusAIValue(t, s, "Embeddings")
	replaceInlineText(t, s, "org/embed-v2")
	s.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	s.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	s.Update(keyRunes("x"))
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("missing save")
	}
	msg := cmd().(SettingsSavedMsg)
	c := msg.Config
	if !msg.Inline || msg.ValidateOllamaModels || c.OpenAI.Model != "org/chat-r/jk:1" || c.Semantic.Model != "org/embed-vx2" || c.OpenAI.EmbeddingModel != c.Semantic.Model || c.Sync.Idle == cfg.Sync.Idle {
		t.Fatal("wrong combined save")
	}
	if c.Sharing != cfg.Sharing || c.OpenAI.APIKey != cfg.OpenAI.APIKey || c.Ollama.Model != cfg.Ollama.Model || c.Ollama.EmbeddingModel != "old-embed" || cfg.OpenAI.Model != "prior" {
		t.Fatal("unrelated fields changed")
	}
}

func TestSettingsInlineTextCancelAndValidate(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "claude"
	cfg.Claude.Model = "prior"
	cfg.Semantic.Provider = "ollama"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Chat model")
	replaceInlineText(t, s, "  draft-chat ")
	batchKey(t, s, tea.KeyEnter)
	replaceInlineText(t, s, "discard")
	batchKey(t, s, tea.KeyEscape, tea.KeyDown)
	focusAIValue(t, s, "Embeddings")
	replaceInlineText(t, s, "  ")
	s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if s.done || !strings.Contains(stripANSI(s.renderPanel()), "required") {
		t.Fatal("saved empty model")
	}
	s.Update(tea.PasteMsg{Content: "new-embed"})
	batchKey(t, s, tea.KeyEnter, 'r')
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "draft-chat") || strings.Contains(v, "discard") || !strings.Contains(v, "new-embed") {
		t.Fatal(v)
	}
	c := saveInline(t, s)
	if c.Claude.Model != "draft-chat" || c.Semantic.Model != "new-embed" || c.Ollama.EmbeddingModel != "new-embed" || c.OpenAI.EmbeddingModel != "" {
		t.Fatal("incorrect mixed provider mapping")
	}
}

func TestSettingsInlineTextMemory(t *testing.T) {
	cfg := &config.Config{}
	cfg.Memories.Obsidian.Enabled = true
	s := inlineRow(t, cfg, settingsPanelSectionMemories, "Directory")
	replaceInlineText(t, s, "~/Local notes")
	batchKey(t, s, tea.KeyDown)
	replaceInlineText(t, s, "INBOX, Work, inbox")
	batchKey(t, s, tea.KeyDown, tea.KeyDown)
	replaceInlineText(t, s, "~/Vault")
	batchKey(t, s, tea.KeyEnter, 'r')
	c := saveInline(t, s)
	if c.Memories.Directory != "~/Local notes" || strings.Join(c.Memories.Sources.Folders, ",") != "INBOX,Work" || c.Memories.Obsidian.VaultPath != "~/Vault" {
		t.Fatal("memory paths or folders lost")
	}
}

func TestSettingsInlineTextOllamaRetry(t *testing.T) {
	cfg := ollamaAppConfig("http://ollama.test", "chat", "embed")
	m := makeSizedModel(t, 80, 24)
	m.SetConfig(cfg)
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Chat model")
	m.settingsPanel = s
	m.showSettings = true
	replaceInlineText(t, s, "missing")
	batchKey(t, s, tea.KeyEnter, tea.KeyTab, tea.KeyDown, tea.KeyDown, tea.KeyTab, tea.KeyDown, tea.KeySpace)
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	msg := cmd().(SettingsSavedMsg)
	if !msg.ValidateOllamaModels {
		t.Fatal("skipped local model validation")
	}
	m.Update(msg)
	m.Update(OllamaModelValidationMsg{Config: msg.Config, ReturnToMenu: true, Result: aicheck.Result{Missing: []aicheck.MissingModel{{Role: "chat", Name: "missing"}}}})
	if m.settingsPanel != s || s.done || m.cfg.Ollama.Model != "chat" || m.cfg.Sync.Idle != cfg.Sync.Idle || !strings.Contains(stripANSI(s.renderPanel()), "2 unsaved") {
		t.Fatal("failed validation applied or dropped changes")
	}
}
