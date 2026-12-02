package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsReturnMenuBindsActiveCategoryAfterCancel(t *testing.T) {
	cfg := &config.Config{}
	cfg.Theme.Name = "herald-dark"
	s := NewSettings(SettingsModePanel, cfg)
	s.panelSection = settingsPanelSectionThemeSelection
	s.buildForm()
	for cycle := 0; cycle < 3; cycle++ {
		s.themeName = "herald-light" // unsaved edit must be discarded
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
		if s.themeName != "herald-dark" || cfg.Theme.Name != "herald-dark" {
			t.Fatal("cancel changed saved theme")
		}
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyUp})
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
		if s.panelSection != settingsPanelSectionKeyboard {
			t.Fatalf("cycle %d: opened %q instead of highlighted Keyboard", cycle, s.panelSection)
		}
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
		if s.panelSection != settingsPanelSectionThemeSelection {
			t.Fatalf("cycle %d: opened %q instead of Theme Selection", cycle, s.panelSection)
		}
	}
}

func TestSettingsReturnAccountsBindsActiveChoiceAfterCancel(t *testing.T) {
	s := NewSettings(SettingsModePanel, identitySettingsFixture())
	s.panelSection = settingsPanelSectionAccounts
	options := s.accountListOptions()
	if len(options) < 2 {
		t.Fatal("fixture needs two account options")
	}
	s.accountsMenuChoice = options[0].Value
	s.buildForm()
	if !s.openSelectedAccountFromList() {
		t.Fatal("open initial account")
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.panelSection != settingsPanelSectionAccounts {
		t.Fatal("cancel did not return to accounts")
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.selectedAccountID != strings.TrimPrefix(options[1].Value, "account:") {
		t.Fatalf("edited wrong account: %s", s.selectedAccountID)
	}
	if s.accountsMenuChoice != options[1].Value {
		t.Fatalf("opened %q instead of highlighted %q", s.accountsMenuChoice, options[1].Value)
	}
}

func TestSettingsReturnMenuSubsequentSaveUsesEditedField(t *testing.T) {
	cfg := &config.Config{}
	cfg.Compose.Signature.Text = "Saved signature"
	s := NewSettings(SettingsModePanel, cfg)
	s.panelSection = settingsPanelSectionThemeSelection
	s.buildForm()
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	// Theme Selection -> Theme Editor -> Signature, using real form navigation.
	for i := 0; i < 2; i++ {
		s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.panelSection != settingsPanelSectionSign {
		t.Fatalf("opened %q instead of Signature", s.panelSection)
	}
	s = updateSettingsForTest(t, s, keyRunes(" plus edit"))
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyTab})
	_, messages := updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, msg := range messages {
		if saved, ok := msg.(SettingsSavedMsg); ok {
			if saved.Config == nil || !strings.Contains(saved.Config.Compose.Signature.Text, "plus edit") || !saved.ReturnToMenu {
				t.Fatal("save did not use current field value")
			}
			if cfg.Compose.Signature.Text != "Saved signature" {
				t.Fatal("form changed saved configuration before parent accepted save")
			}
			return
		}
	}
	t.Fatal("missing SettingsSavedMsg")
}
