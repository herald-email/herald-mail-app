package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCompactCommands(t *testing.T) {
	for _, profile := range []string{"default", "vim", "custom"} {
		cfg := &config.Config{}
		cfg.Keyboard.Profile = profile
		resolver := NewKeyboardResolver(cfg)
		for _, key := range []struct{ scope, key, command string }{{keyboardScopeGlobal, "f8", "layout.toggle"}, {"timeline", "f9", "mail.attachments_toggle"}} {
			if got, ok := resolver.Resolve(key.scope, "normal", key.key); !ok || got != key.command {
				t.Errorf("%s %s: got %q, want %s", profile, key.key, got, key.command)
			}
		}
	}
}

func TestLayoutPinResizeRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "profile.yaml")
	const original = "# source\nvendor: imap\n"
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	start := func(w, h int) *Model {
		m := makeSizedModel(t, w, h)
		m.SetConfigPath(path)
		m.timeline.selectedEmail = &models.EmailData{MessageID: "a"}
		m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "one.pdf"}, {Filename: "two.txt"}}}
		m.timeline.bodyMessageID = "a"
		m.timeline.selectedAttachment = 1
		m.setFocusedPanel(panelPreview)
		return m
	}
	m := start(220, 50)
	if m.compactLayout(50) || !m.compactLayout(24) || m.attachmentsFolded() {
		t.Fatal("wrong initial layout")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if !m.attachmentsFolded() {
		t.Fatal("F9 should fold the files")
	}
	for _, h := range []int{18, 25, 15, 50} {
		m.Update(tea.WindowSizeMsg{Width: 220, Height: h})
		if !m.attachmentsFolded() || m.timeline.selectedAttachment != 1 {
			t.Fatalf("resize lost the choice at height %d", h)
		}
	}
	m = start(220, 50)
	if !m.attachmentsFolded() || m.compactLayout(50) {
		t.Fatal("file-only choice lost on restart")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyF8})
	if !m.compactLayout(50) {
		t.Fatal("F8 should pin compact")
	}
	m.timeline.fullScreen = true
	m.setFocusedPanel(panelTimeline)
	m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	m = start(80, 18)
	if !m.compactLayout(50) || m.attachmentsFolded() {
		t.Fatal("explicit layout and full-screen file choices lost on restart")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyF8})
	m = start(80, 18)
	if m.compactLayout(18) {
		t.Fatal("comfortable pin lost")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != original {
		t.Fatal("display shortcuts must not rewrite account data")
	}
}

func TestLayoutProfileRoutesAndInput(t *testing.T) {
	m := makeSizedModel(t, 220, 50)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: vim\nbindings:\n  global:\n    normal:\n      X: layout.toggle\n  timeline:\n    normal:\n      Z: mail.attachments_toggle\n")); err != nil {
		t.Fatal(err)
	}
	m.timeline.selectedEmail = &models.EmailData{MessageID: "a"}
	m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "one.pdf"}}}
	m.timeline.bodyMessageID = "a"
	m.setFocusedPanel(panelPreview)
	if m.attachmentToggleKey() != "Z" {
		t.Fatalf("hint uses %q", m.attachmentToggleKey())
	}
	m.Update(keyRunes("Z"))
	if !m.attachmentsFolded() {
		t.Fatal("custom toggle failed")
	}
	m.Update(keyRunes("X"))
	if !m.compactLayout(50) {
		t.Fatal("custom density key failed")
	}
	m.timeline.attachmentSavePrompt = true
	m.timeline.attachmentSaveInput.Focus()
	m.Update(keyRunes("Z"))
	if !m.attachmentsFolded() || !strings.Contains(m.timeline.attachmentSaveInput.Value(), "Z") {
		t.Fatal("file prompt must receive text")
	}
}

func TestLayoutSettingsResetAndFailure(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "p.yaml")
	m := makeSizedModel(t, 220, 50)
	m.SetConfigPath(profile)
	m.Update(tea.KeyPressMsg{Code: tea.KeyF8})
	m.openSettingsPanel()
	if m.settingsPanel.layoutPrefs.Mode != "compact" {
		t.Fatal("Settings failed to load current density")
	}
	m.settingsPanel.menu.selectCategory(settingsPanelSectionLayout)
	m.Update(LayoutSavedMsg{Preferences: config.LayoutPreferences{Mode: "auto", Attachments: "auto"}})
	if !m.showSettings || string(m.settingsPanel.menu.matches()[m.settingsPanel.menu.cursor].section) != string(settingsPanelSectionLayout) || m.compactLayout(25) || !m.compactLayout(24) {
		t.Fatal("Auto reset must restore the Layout category and follow height")
	}
	next := makeSizedModel(t, 220, 50)
	next.SetConfigPath(profile)
	if next.compactLayout(25) || !next.compactLayout(24) || next.attachmentsFolded() {
		t.Fatal("Auto reset lost on restart")
	}
	m.SetConfigPath(filepath.Join(dir, "absent", "profile.yaml"))
	m.Update(LayoutSavedMsg{Preferences: config.LayoutPreferences{Mode: "compact"}})
	if !m.compactLayout(50) || !strings.Contains(m.settingsPanel.panelStatus, "session") || strings.Contains(m.settingsPanel.panelStatus, "Layout saved.") {
		t.Errorf("failed save silently lost: %s", m.settingsPanel.panelStatus)
	}
}

func TestLayoutAutomaticResizeDoesNotWrite(t *testing.T) {
	path := filepath.Join(t.TempDir(), "demo.yaml")
	m := makeSizedModel(t, 80, 24)
	m.SetConfigPath(path)
	for _, height := range []int{15, 18, 24, 25, 50} {
		m.Update(tea.WindowSizeMsg{Width: 220, Height: height})
		if m.attachmentsFolded() != (height <= 24) {
			t.Errorf("%d: wrong fold", height)
		}
	}
	if _, err := os.Stat(path + ".layout.yaml"); !os.IsNotExist(err) {
		t.Fatalf("automatic resize unexpectedly touched layout file: %v", err)
	}
}

func TestLayoutWriteFailureInFullScreen(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.SetConfigPath(filepath.Join(t.TempDir(), "absent", "profile.yaml"))
	m.timeline.selectedEmail = &models.EmailData{MessageID: "a"}
	m.timeline.body = &models.EmailBody{TextPlain: "Hello.", Attachments: []models.Attachment{{Filename: "one.pdf"}}}
	m.timeline.bodyMessageID = "a"
	m.timeline.fullScreen = true
	m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if got := m.renderFullScreenEmail(); !strings.Contains(got, "session") || !strings.Contains(got, "esc") {
		t.Errorf("missing session-only warning or exit hint in %q", m.timelineFullScreenFooter(78, 1, 20))
	}
}

func TestLayoutDemoSessionFeedback(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.demoMode = true
	m.Update(tea.KeyPressMsg{Code: tea.KeyF8})
	if !strings.Contains(m.statusMessage, "comfortable") || !strings.Contains(m.statusMessage, "demo") {
		t.Fatalf("feedback should explain the setting in this demo: %s", m.statusMessage)
	}
}
