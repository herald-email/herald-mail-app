package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsAccountFilterOwnsActionKeys(t *testing.T) {
	cfg := &config.Config{Sources: []config.SourceConfig{
		{ID: "dev-mail", Kind: "mail", AccountID: "dev", DisplayName: "Development", Credentials: config.CredentialsConfig{Username: "dev@example.org"}},
		{ID: "team-mail", Kind: "mail", AccountID: "team", DisplayName: "Team", Credentials: config.CredentialsConfig{Username: "team@example.org"}},
	}}
	for _, char := range []string{"e", "d", "D", "\\", "|"} {
		t.Run(char, func(t *testing.T) {
			s := NewSettings(SettingsModePanel, cfg)
			s.panelSection = settingsPanelSectionAccounts
			s.accountsMenuChoice = "account:dev"
			s.buildForm()
			s = updateSettingsForTest(t, s, keyRunes("/"))
			if !settingsFocusedFieldIsFilteringForTest(t, s) {
				t.Fatal("account filter did not open")
			}
			if hints := s.keyHints(); !strings.Contains(hints, "exit filter") || strings.Contains(hints, "delete") {
				t.Errorf("account filter must own hints: %q", hints)
			}
			// Filtering starts a repeating cursor blink. Do not execute its
			// commands recursively. Account actions change state immediately.
			s = updateSettingsForTest(t, s, keyRunes(char))
			if s.done || s.panelSection != settingsPanelSectionAccounts || s.accountDeletePending || !settingsFocusedFieldIsFilteringForTest(t, s) {
				t.Fatalf("typing %q triggered an account action in the filter", char)
			}
		})
	}
}

func TestSettingsLayoutMenuFitsAndFilters(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		s := NewSettings(SettingsModePanel, nil)
		s.setSize(size[0], size[1])
		view := stripANSI(s.renderPanel())
		if strings.Count(view, "Settings") != 1 || !strings.Contains(view, "Layout") || !strings.Contains(view, "Signature") || strings.Count(view, "\n")+1 > 20 {
			t.Errorf("%d×%d category list should have a single heading and fit all categories in 20 rows:\n%s", size[0], size[1], view)
		}
	}
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(80, 24)
	for _, r := range "/layout" {
		s = updateSettingsForTest(t, s, keyRunes(string(r)))
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.panelSection != settingsPanelSectionLayout {
		t.Fatalf("filter did not open Layout, got %q", s.panelSection)
	}
	view := renderSettingsViewForTest(t, s, 80, 24)
	for _, label := range []string{"Layout", "Auto", "24", "Compact", "Comfortable", "Folded", "Expanded", "F8", "F9", "Save"} {
		if !strings.Contains(view, label) {
			t.Errorf("missing %q on short terminal:\n%s", label, view)
			break
		}
	}
}

func TestSettingsLayoutSavesOnlyPreferences(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(80, 24)
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	down := tea.KeyPressMsg{Code: tea.KeyDown}
	for i := 0; i < len(settingsCategories)-1; i++ {
		s = updateSettingsForTest(t, s, down)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, enter)
	if s.panelSection != settingsPanelSectionLayout {
		t.Fatalf("Layout must follow Signature, got %q", s.panelSection)
	}
	for _, key := range []tea.KeyPressMsg{down, enter, down, enter} {
		s, _ = updateAndPumpSettingsForTest(t, s, key)
	}
	s, messages := updateAndPumpSettingsForTest(t, s, enter)
	want := config.LayoutPreferences{Mode: "compact", Attachments: "folded"}
	var saved *LayoutSavedMsg
	for _, msg := range messages {
		switch v := msg.(type) {
		case LayoutSavedMsg:
			saved = &v
		case SettingsSavedMsg, SettingsCancelledMsg, OAuthRequiredMsg:
			t.Fatalf("layout edit leaked into %T", v)
		}
	}
	if !s.done || saved == nil || saved.Preferences != want {
		t.Fatalf("got %#v, want saved %v", messages, want)
	}
}

func TestSettingsLayoutCancelRestoresSavedPreferences(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		s := NewSettings(SettingsModePanel, nil)
		want := config.LayoutPreferences{Mode: "comfortable", Attachments: "expanded"}
		s.setLayoutPreferences(want)
		s.setSize(80, 24)
		s.panelSection = settingsPanelSectionLayout
		s.buildForm()
		enter := tea.KeyPressMsg{Code: tea.KeyEnter}
		up := tea.KeyPressMsg{Code: tea.KeyUp}
		for _, key := range []tea.KeyPressMsg{up, enter, up, enter} {
			s, _ = updateAndPumpSettingsForTest(t, s, key)
		}
		if s.layoutPrefs.Mode != "compact" || s.layoutPrefs.Attachments != "folded" {
			t.Fatalf("wrong draft %v", s.layoutPrefs)
		}
		exit := tea.KeyPressMsg{Code: tea.KeyEsc}
		if cancel {
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyRight})
			exit = enter
		}
		s, msgs := updateAndPumpSettingsForTest(t, s, exit)
		if s.done || s.panelSection != settingsPanelSectionMenu || s.layoutPrefs != want || string(s.menu.matches()[s.menu.cursor].section) != string(settingsPanelSectionLayout) {
			t.Fatalf("cancel=%v should restore menu and %v, got %q/%q %v (%#v)", cancel, want, s.panelSection, string(s.menu.matches()[s.menu.cursor].section), s.layoutPrefs, msgs)
		}
		s, _ = updateAndPumpSettingsForTest(t, s, enter)
		if s.panelSection != settingsPanelSectionLayout || s.layoutPrefs != want {
			t.Fatalf("reopening layout lost %v", want)
		}
	}
}

func TestSettingsLayoutRebuildKeepsProfileKeys(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.layoutKeyboard = NewKeyboardResolver(nil)
	err := s.layoutKeyboard.ApplyCustomKeymap([]byte(`
extends: default
bindings:
  global:
    normal:
      f10: layout.toggle
  timeline:
    normal:
      f11: mail.attachments_toggle
`))
	if err != nil {
		t.Fatal(err)
	}
	s.setLayoutPreferences(config.LayoutPreferences{Mode: "comfortable", Attachments: "folded"})
	s.returnToAccountsList()
	s.returnToPanelMenu()
	s.panelSection = settingsPanelSectionLayout
	s.buildForm()
	view := renderSettingsViewForTest(t, s, 80, 24)
	for _, label := range []string{"F10", "F11", "> Comfortable", "> Folded"} {
		if !strings.Contains(view, label) {
			t.Fatalf("lost %q after returning from accounts:\n%s", label, view)
		}
	}
}

func TestSettingsLayoutResizeRestoresAllChoices(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(80, 24)
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyUp})
	s.setSize(80, 18)
	s.setSize(80, 24)
	view := stripANSI(s.renderPanel())
	if !strings.Contains(view, "Accounts") || !strings.Contains(view, "› Layout") {
		t.Errorf("restored menu lost rows or focus:\n%s", view)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	s.setSize(50, 15)
	s.setSize(220, 50)
	view = stripANSI(s.renderPanel())
	if !strings.Contains(view, "> Compact") || !strings.Contains(view, "  Comfortable") || !strings.Contains(view, "Expanded") || !strings.Contains(view, "┃ Attachments") {
		t.Errorf("restored Layout lost choices, edit or focus:\n%s", view)
	}
}

func TestSettingsLayoutFilterShowsOnlyOneExit(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(80, 24)
	s = updateSettingsForTest(t, s, keyRunes("/"))
	view := stripANSI(s.renderPanel())
	if strings.Contains(view, "esc exit ") && !strings.Contains(view, "esc exit filter") || !strings.Contains(s.keyHints(), "esc: exit filter") {
		t.Errorf("contradictory Escape hints:\n%s\n%s", view, s.keyHints())
	}
}

func TestSettingsLayoutEmbeddedAccountHints(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(220, 50)
	s = openSettingsPanelCategoryForTest(t, s, "Accounts")
	for _, filtering := range []bool{false, true} {
		if filtering {
			s = updateSettingsForTest(t, s, keyRunes("/"))
		}
		view := stripANSI(s.renderPanel())
		if !strings.Contains(view, "Add account") || strings.Contains(view, s.keyHints()) || strings.Count(view, "\n")+1 > 16 {
			t.Errorf("account list should fit its rows without repeating the action bar:\n%s", view)
		}
	}
}
