package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func inlineRow(t *testing.T, cfg *config.Config, section settingsPanelSection, name string) *Settings {
	t.Helper()
	s := NewSettings(SettingsModePanel, cfg)
	s.setSize(80, 24)
	s.menu.selectCategory(section)
	s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	for _, row := range s.savedValues(section) {
		if row.label == name {
			return s
		}
		s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	t.Fatalf("missing row %q", name)
	return nil
}

func saveInline(t *testing.T, s *Settings) *config.Config {
	t.Helper()
	if s.form != nil {
		t.Fatal("opened a form")
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("missing save")
	}
	msg, ok := cmd().(SettingsSavedMsg)
	if !ok || !msg.ReturnToMenu || msg.Config == nil {
		t.Fatal("expected inline save")
	}
	return msg.Config
}

func TestSettingsInlineChanges(t *testing.T) {
	cfg := &config.Config{}
	cfg.Sync.Interval = 90
	cfg.AI.Provider = "openai"
	cfg.GrantSharing(true, true, true)
	for _, tc := range []struct {
		section settingsPanelSection
		row     string
		key     rune
		check   func(*config.Config) bool
	}{
		{settingsPanelSectionSync, "IMAP IDLE", tea.KeySpace, func(c *config.Config) bool { return c.Sync.Idle && c.Sync.IDLEEnabled && c.Sync.Interval == 90 }},
		{settingsPanelSectionSync, "Poll interval", tea.KeyRight, func(c *config.Config) bool { return c.Sync.Interval == 120 && c.Sync.PollIntervalMinutes == 2 }},
		{settingsPanelSectionSync, "Offline cache", tea.KeyLeft, func(c *config.Config) bool { return c.Cache.StoragePolicy == config.CacheStoragePolicyLightweight }},
		{settingsPanelSectionSync, "Auto-cleanup", tea.KeyRight, func(c *config.Config) bool { return c.Cleanup.ScheduleHours == 1 }},
		{settingsPanelSectionMemories, "Memories", tea.KeyLeft, func(c *config.Config) bool { c.Memories.ApplyDefaults(); return !c.Memories.Enabled }},
		{settingsPanelSectionMemories, "Obsidian", tea.KeyRight, func(c *config.Config) bool { return c.Memories.Obsidian.Enabled }},
		{settingsPanelSectionMemories, "Extraction", tea.KeyRight, func(c *config.Config) bool { return c.Memories.UpdateRules.Cadence == "compose_open" }},
		{settingsPanelSectionCalendar, "Week starts on", tea.KeyRight, func(c *config.Config) bool { return c.Calendar.WeekStart == config.CalendarWeekStartSunday }},
		{settingsPanelSectionKeyboard, "Profile", tea.KeyRight, func(c *config.Config) bool { return c.Keyboard.Profile == keyboardProfileVim }},
		{settingsPanelSectionAI, "Reasoning", tea.KeyRight, func(c *config.Config) bool { return c.AI.Agent.ReasoningEffort != "" }},
		{settingsPanelSectionThemeSelection, "Image style", tea.KeyRight, func(c *config.Config) bool { return c.Theme.ImageStyle == "original" }},
		{settingsPanelSectionThemeSelection, "Theme", tea.KeyRight, func(c *config.Config) bool { return c.Theme.Name != "" && c.Theme.Name != "inherited" }},
	} {
		t.Run(tc.row, func(t *testing.T) {
			s := inlineRow(t, cfg, tc.section, tc.row)
			s.Update(tea.KeyPressMsg{Code: tc.key})
			if s.form != nil || !strings.Contains(stripANSI(s.renderPanel()), "enter save") {
				t.Fatalf("missing preview for %s", tc.row)
			}
			c := saveInline(t, s)
			if c == cfg || c.Sharing != cfg.Sharing || !tc.check(c) {
				t.Fatalf("wrong change for %s", tc.row)
			}
		})
	}
}

func TestSettingsInlineConsent(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.BaseURL = "https://api.test/private"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "Background AI")
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if !strings.Contains(stripANSI(s.renderPanel()), "Turn on AI sharing first") {
		t.Fatal("missing prerequisite")
	}
	s = inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "api.test") || strings.Contains(v, "private") || !strings.Contains(v, "enter allow") || cfg.Sharing.AI != "" {
		t.Fatalf("unexpected consent preview: %s", v)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if !s.menu.details || s.form != nil || cfg.Sharing.AI != "" || strings.Contains(stripANSI(s.renderPanel()), "enter allow") {
		t.Fatal("cancel changed selection or consent")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	c := saveInline(t, s)
	if c.CheckSharing("ai") != nil || c.Sharing.Background != "" || c.Sharing.MCP != "" {
		t.Fatal("wrong AI scope")
	}
	c.GrantSharing(true, true, true)
	s = inlineRow(t, c, settingsPanelSectionAI, "AI sharing")
	s.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	off := saveInline(t, s)
	if off.Sharing.AI != "" || off.Sharing.Background != "" || off.Sharing.MCP != c.Sharing.MCP {
		t.Fatal("wrong revocation")
	}
	s = inlineRow(t, off, settingsPanelSectionMCP, "Client access")
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if saveInline(t, s).Sharing.MCP != "" {
		t.Fatal("MCP still granted")
	}
}

func TestSettingsInlineLongReviewAndResize(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.BaseURL = "https://" + strings.Repeat("long.", 30) + "example.test"
	cfg.Semantic.Provider = "openai"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "Off → On") || !strings.Contains(v, "enter more") {
		t.Fatalf("missing preview or review navigation: %s", v)
	}
	if _, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd != nil || s.done || cfg.Sharing.AI != "" {
		t.Fatal("grant before end of review")
	}
	s.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if s.menu.pending == nil || s.menu.pending.scroll != 0 {
		t.Fatal("lost preview or skipped review")
	}
	for i := 0; i < 40 && strings.Contains(stripANSI(s.renderPanel()), "enter more"); i++ {
		s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if !strings.Contains(stripANSI(s.renderPanel()), "enter allow") || saveInline(t, s).CheckSharing("ai") != nil {
		t.Fatal("could not finish review")
	}
}

func TestSettingsInlineReturnToOriginalAndNavigate(t *testing.T) {
	cfg := &config.Config{}
	cfg.Sync.Idle = true
	s := inlineRow(t, cfg, settingsPanelSectionSync, "IMAP IDLE")
	for _, key := range []rune{tea.KeyRight, tea.KeyLeft, tea.KeySpace, tea.KeyDown, tea.KeyRight, tea.KeyLeft, tea.KeyTab} {
		s.Update(tea.KeyPressMsg{Code: key})
	}
	if s.form != nil || s.menu.pending != nil || s.menu.details || !cfg.Sync.Idle || cfg.Cache.StoragePolicy != "" {
		t.Fatal("restoring the original value should leave the row clean")
	}
	s = inlineRow(t, cfg, settingsPanelSectionMCP, "Client access")
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "all accounts") || !strings.Contains(v, "enter allow") || cfg.Sharing.MCP != "" {
		t.Fatalf("wrong MCP review: %s", v)
	}
	c := saveInline(t, s)
	if c.CheckSharing("mcp") != nil || c.Sharing.AI != "" {
		t.Fatal("MCP grant scope changed")
	}
	next := NewSettings(SettingsModePanel, c)
	next.menu.restoreFocus(s.panelSection, s.menu)
	if !next.menu.details || next.menu.matches()[next.menu.cursor].section != settingsPanelSectionMCP || !next.menu.mcp {
		t.Fatal("lost saved MCP selection")
	}
}

func TestSettingsInlineBottomHints(t *testing.T) {
	s := inlineRow(t, &config.Config{}, settingsPanelSectionSync, "IMAP IDLE")
	if h := s.keyHints(); !strings.Contains(h, "space") || strings.Contains(h, "←/esc") {
		t.Errorf("stale switch help: %s", h)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if h := s.keyHints(); !strings.Contains(h, "save") || !strings.Contains(h, "cancel") || strings.Contains(h, "categories") {
		t.Errorf("stale preview help: %s", h)
	}
}

func batchKey(t *testing.T, s *Settings, keys ...rune) {
	t.Helper()
	for _, code := range keys {
		if _, cmd := s.Update(tea.KeyPressMsg{Code: code}); cmd != nil || s.done || s.form != nil {
			t.Fatalf("unexpected action on key %v", code)
		}
	}
}

func TestSettingsInlineBatchAcrossCategories(t *testing.T) {
	cfg := &config.Config{}
	cfg.Sync.Interval = 90
	s := inlineRow(t, cfg, settingsPanelSectionSync, "Poll interval")
	batchKey(t, s, tea.KeyRight, tea.KeyDown, tea.KeySpace, tea.KeyDown, tea.KeyRight)
	view := stripANSI(s.renderPanel())
	for _, want := range []string{"90s → 2 min", "Off → On", "Full archive", "3 unsaved"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in %s", want, view)
		}
	}
	batchKey(t, s, tea.KeyEscape, tea.KeyTab, tea.KeyDown, tea.KeyTab, tea.KeySpace, tea.KeyTab)
	s.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	if cfg.Sync.Interval != 90 || cfg.Sync.Idle || cfg.Cache.StoragePolicy != "" || !strings.Contains(stripANSI(s.renderPanel()), "3 unsaved") {
		t.Fatal("draft leaked or lost")
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("no batch save from sidebar")
	}
	msg, ok := cmd().(SettingsSavedMsg)
	if !ok || msg.Config.Sync.Interval != 120 || !msg.Config.Sync.Idle || msg.Config.Memories.Enabled || msg.Config.Cache.StoragePolicy != "" {
		t.Fatal("wrong settings in batch")
	}
}

func TestSettingsInlineBatchConsent(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.BaseURL = "https://endpoint.test/private"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	batchKey(t, s, tea.KeySpace, tea.KeyDown, tea.KeySpace, tea.KeyTab, tea.KeyDown, tea.KeyTab, tea.KeySpace, tea.KeyEnter)
	view := stripANSI(s.renderPanel())
	if !strings.Contains(view, "Review changes") || !strings.Contains(view, "endpoint.test") || strings.Contains(view, "private") || cfg.Sharing.AI != "" {
		t.Fatalf("missing permission review: %s", view)
	}
	batchKey(t, s, tea.KeyEscape)
	if !strings.Contains(stripANSI(s.renderPanel()), "3 unsaved") {
		t.Fatal("lost edits on return from review")
	}
	batchKey(t, s, tea.KeyEnter)
	for i := 0; i < 30 && strings.Contains(stripANSI(s.renderPanel()), "enter more"); i++ {
		batchKey(t, s, tea.KeyDown)
	}
	got := saveInline(t, s)
	for _, kind := range []string{"ai", "background", "mcp"} {
		if got.CheckSharing(kind) != nil {
			t.Fatalf("lost %s", kind)
		}
	}
}

func TestSettingsInlineBatchDiscard(t *testing.T) {
	cfg := &config.Config{}
	s := inlineRow(t, cfg, settingsPanelSectionSync, "IMAP IDLE")
	batchKey(t, s, tea.KeySpace, tea.KeyUp, tea.KeyRight, tea.KeyTab, tea.KeyEscape)
	if !strings.Contains(stripANSI(s.renderPanel()), "Discard") {
		t.Fatal("expected discard prompt")
	}
	batchKey(t, s, tea.KeyEscape, tea.KeyTab)
	if !strings.Contains(stripANSI(s.renderPanel()), "2 unsaved") {
		t.Fatal("draft lost")
	}
	batchKey(t, s, tea.KeyTab, tea.KeyEscape, 'y')
	if s.menu.pending != nil || cfg.Sync.Idle || cfg.Sync.Interval != 0 {
		t.Fatal("discard failed")
	}
}

func TestSettingsInlineBatchWriteFailure(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.cfg = &config.Config{}
	m.configPath = t.TempDir() + "/missing/settings.yaml"
	m.showSettings = true
	s := inlineRow(t, m.cfg, settingsPanelSectionSync, "IMAP IDLE")
	m.settingsPanel = s
	batchKey(t, s, tea.KeySpace, tea.KeyUp, tea.KeyRight)
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no save")
	}
	m.applySettingsSaved(cmd().(SettingsSavedMsg))
	if m.cfg.Sync.Idle || m.settingsPanel != s || s.done || !strings.Contains(stripANSI(s.renderPanel()), "2 unsaved") {
		t.Fatal("write failure must keep draft and original config")
	}
}

func TestSettingsInlineBatchFilterAndDeferredConsent(t *testing.T) {
	path := t.TempDir() + "/config.yaml"
	cfg := ollamaAppConfig("http://localhost:11434", "chat", "embed")
	cfg.GrantSharing(false, false, false)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	s := inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	batchKey(t, s, tea.KeySpace, tea.KeyDown, tea.KeySpace)
	s.Update(keyRunes("/"))
	for _, r := range "memory" {
		s.Update(keyRunes(string(r)))
	}
	batchKey(t, s, tea.KeyEnter)
	if s.menu.matches()[s.menu.cursor].section != settingsPanelSectionMemories {
		t.Fatal("wrong filtered category")
	}
	batchKey(t, s, tea.KeyHome, tea.KeySpace, tea.KeyEnter)
	if !strings.Contains(stripANSI(s.renderPanel()), "Review changes") {
		t.Fatal("no review of grants outside the filter")
	}
	for i := 0; i < 50 && strings.Contains(stripANSI(s.renderPanel()), "enter more"); i++ {
		batchKey(t, s, tea.KeyDown)
	}
	got := saveInline(t, s)
	if got.CheckSharing("ai") == nil || got.CheckSharing("background") == nil {
		t.Fatal("permission active before persistence")
	}
	if err := got.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Memories.Enabled || loaded.CheckSharing("background") != nil || loaded.CheckSharing("ai") != nil || loaded.CheckSharing("mcp") == nil {
		t.Fatal("wrong batch after reload")
	}
}

func TestSettingsInlineConsentRejectsInvalidRecipientBeforeReview(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.BaseURL = "http://untrusted.example.test/v1"
	s := inlineRow(t, cfg, settingsPanelSectionAI, "AI sharing")
	s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if s.menu.pending != nil || !strings.Contains(s.panelStatus, "invalid AI endpoint") {
		t.Fatal("invalid recipient was staged for permission review")
	}
}
