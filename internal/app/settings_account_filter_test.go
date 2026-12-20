package app

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func filteredAccountsForTest(t *testing.T, width, height int, start, query string) *Settings {
	t.Helper()
	cfg := &config.Config{Sources: []config.SourceConfig{
		{ID: "work-mail", AccountID: "work", Kind: "mail", Provider: "imap", DisplayName: "Work Mail", Credentials: config.CredentialsConfig{Username: "work@example.test"}},
		{ID: "personal-mail", AccountID: "personal", Kind: "mail", Provider: "imap", DisplayName: "Personal", Credentials: config.CredentialsConfig{Username: "personal@example.test"}},
	}}
	s := NewSettings(SettingsModePanel, cfg)
	s.setSize(width, height)
	s.panelSection = settingsPanelSectionAccounts
	s.accountsMenuChoice = "account:" + start
	s.buildForm()
	// Don't run repeating blink commands while editing the query.
	for _, r := range "/" + query {
		s = updateSettingsForTest(t, s, keyRunes(string(r)))
	}
	return s
}

func TestSettingsFilteredAccountActions(t *testing.T) {
	esc := tea.KeyPressMsg{Code: tea.KeyEscape}
	for _, size := range [][2]int{{80, 18}, {80, 24}, {120, 40}} {
		for _, tc := range []struct{ start, query, id, label string }{
			{"personal", "Work", "work", "Work Mail"},
			{"work", "Personal", "personal", "Personal"},
		} {
			for _, action := range []string{"Enter", "e", "d", "\\", "D", "|"} {
				t.Run(fmt.Sprintf("%dx%d/%s/%s", size[0], size[1], tc.query, action), func(t *testing.T) {
					s := filteredAccountsForTest(t, size[0], size[1], tc.start, tc.query)
					s = updateSettingsForTest(t, s, esc)
					assertList := func() {
						t.Helper()
						view := stripANSI(s.renderPanel())
						if s.panelSection != settingsPanelSectionAccounts || !strings.Contains(view, "/"+tc.query) || !strings.Contains(view, "> "+tc.label) || strings.Contains(view, tc.start+"@example.test") {
							t.Fatalf("expected only %s highlighted under /%s:\n%s", tc.label, tc.query, view)
						}
					}
					assertList()
					key := keyRunes(action)
					if action == "Enter" {
						key = tea.KeyPressMsg{Code: tea.KeyEnter}
					}
					s, _ = updateAndPumpSettingsForTest(t, s, key)
					confirm := action != "e" && action != "Enter"
					if s.done || s.panelSection != settingsPanelSectionAccount || s.selectedAccountID != tc.id || s.accountDeletePending != confirm || s.deleteAccount {
						t.Fatalf("%q opened %q (pending=%v, done=%v), want %q (confirm=%v)", action, s.selectedAccountID, s.accountDeletePending, s.done, tc.id, confirm)
					}
					view := stripANSI(s.renderPanel())
					if !strings.Contains(view, tc.label) {
						t.Fatalf("missing account name:\n%s", view)
					}
					if confirm {
						for _, want := range []string{tc.id + "@example.test", "local cached", "generated memories", "Provider mail", "Cancel"} {
							if !strings.Contains(view, want) {
								t.Fatalf("missing %q in confirmation:\n%s", want, view)
							}
						}
					}
					s, _ = updateAndPumpSettingsForTest(t, s, esc)
					assertList()
				})
			}
		}
	}
}

func TestSettingsFilteredAccountRemovalScope(t *testing.T) {
	for _, action := range []string{"D", "|"} {
		t.Run(action, func(t *testing.T) {
			s := filteredAccountsForTest(t, 80, 18, "personal", "Work")
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
			s, _ = updateAndPumpSettingsForTest(t, s, keyRunes(action))
			if s.done || !s.accountDeletePending {
				t.Fatal("filtered fast action bypassed confirmation")
			}
			s.setSize(80, 24)
			_, msgs := updateAndPumpSettingsForTest(t, s, keyRunes("y"))
			for _, msg := range msgs {
				if saved, ok := msg.(SettingsSavedMsg); ok {
					if saved.RemovedAccountID != "work" || len(saved.RemovedSourceIDs) != 1 || saved.RemovedSourceIDs[0] != "work-mail" || len(saved.Config.Sources) != 1 || saved.Config.Sources[0].AccountID != "personal" {
						t.Fatalf("unexpected removal: %v / %v", saved.RemovedAccountID, saved.RemovedSourceIDs)
					}
					return
				}
			}
			t.Fatal("confirmation did not emit a save")
		})
	}
}

func TestSettingsAccountFilterNoMatch(t *testing.T) {
	s := filteredAccountsForTest(t, 80, 18, "personal", "none")
	for _, key := range []tea.KeyPressMsg{{Code: tea.KeyEnter}, {Code: tea.KeyUp}, keyRunes("D"), keyRunes("|"), keyRunes("d"), keyRunes("e")} {
		s = updateSettingsForTest(t, s, key)
		if s.done || s.panelSection != settingsPanelSectionAccounts || !settingsFocusedFieldIsFilteringForTest(t, s) {
			t.Fatalf("no-match action %v escaped filter", key)
		}
	}
	if !strings.Contains(s.keyHints(), "No matches") {
		t.Errorf("missing no-match feedback: %q", s.keyHints())
	}
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	if !strings.Contains(stripANSI(s.renderPanel()), "> Personal") {
		t.Fatal("empty filter did not restore the visible row")
	}
}

func TestSettingsAccountDisconnectShortPanel(t *testing.T) {
	s := filteredAccountsForTest(t, 80, 18, "personal", "")
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	s = updateSettingsForTest(t, s, keyRunes("d"))
	for _, size := range [][2]int{{80, 18}, {80, 24}, {120, 40}, {80, 18}} {
		s.setSize(size[0], size[1])
		view := stripANSI(s.renderPanel())
		for _, label := range []string{"Disconnect Personal?", "personal@example.test", "local cached", "generated memories", "Provider mail", "Cancel"} {
			if !strings.Contains(view, label) {
				t.Fatalf("missing %q at %dx%d:\n%s", label, size[0], size[1], view)
			}
		}
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.done || s.panelSection != settingsPanelSectionAccounts {
		t.Fatal("default Enter must cancel")
	}
}

func TestSettingsAccountFilterDirectEnter(t *testing.T) {
	s := filteredAccountsForTest(t, 80, 18, "personal", "Work")
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.selectedAccountID != "work" {
		t.Fatalf("direct Enter selected %q", s.selectedAccountID)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	if view := stripANSI(s.renderPanel()); !strings.Contains(view, "/Work") || !strings.Contains(view, "> Work Mail") || !strings.Contains(s.keyHints(), "confirm disconnect") {
		t.Fatalf("direct Enter lost filter on return: %q\n%s", s.keyHints(), view)
	}
}

func TestSettingsAccountFilterRestoresEmptyNavigation(t *testing.T) {
	for _, code := range []rune{'k', 'p', 'd'} {
		t.Run(string(code), func(t *testing.T) {
			s := filteredAccountsForTest(t, 80, 18, "personal", "none")
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl})
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
			if !strings.Contains(stripANSI(s.renderPanel()), "> Personal") {
				t.Fatal("no visible account after clearing an empty filter")
			}
		})
	}
}

func TestSettingsAccountDisconnectMinimumSize(t *testing.T) {
	s := filteredAccountsForTest(t, 80, 18, "personal", "Work")
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	s = updateSettingsForTest(t, s, keyRunes("d"))
	s.setSize(60, 15)
	view := stripANSI(s.renderPanel())
	for _, part := range []string{"Work Mail", "local", "Cancel"} {
		if !strings.Contains(view, part) {
			t.Fatalf("missing %s in small window:\n%s", part, view)
		}
	}
}

func TestSettingsFailedRemovalReturnsToAccounts(t *testing.T) {
	factory := newValidatedLocalBackend
	defer func() { newValidatedLocalBackend = factory }()
	attempts := 0
	newValidatedLocalBackend = func(*config.Config, string, ai.AIClient) (backend.Backend, error) {
		attempts++
		return nil, errors.New("missing storage destination")
	}
	for _, dismiss := range []tea.KeyPressMsg{{Code: tea.KeyEscape}, {Code: tea.KeyEnter}, keyRunes("q")} {
		t.Run(dismiss.String(), func(t *testing.T) {
			s := filteredAccountsForTest(t, 80, 18, "personal", "Work")
			s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
			b := &stubBackend{}
			m := New(b, nil, "", nil, false)
			m.SetConfig(s.cfg)
			m.showSettings = true
			m.settingsPanel = s
			before := attempts
			m.Update(keyRunes("D"))
			_, msgs := updateAndPumpSettingsForTest(t, s, keyRunes("y"))
			for _, msg := range msgs {
				if save, ok := msg.(SettingsSavedMsg); ok {
					m.Update(save)
				}
			}
			if attempts != before+1 || m.accountValidation == nil || !strings.Contains(m.accountValidation.Message, "missing storage destination") {
				t.Fatal("expected a failed disconnect")
			}
			m.Update(dismiss)
			if !m.showSettings || m.accountValidation != nil || m.settingsPanel == nil || m.settingsPanel.done || m.settingsPanel.panelSection != settingsPanelSectionAccounts {
				t.Fatal("dismissal left a completed form intercepting keys")
			}
			if view := stripANSI(m.settingsPanel.renderPanel()); !strings.Contains(view, "/Work") || !strings.Contains(view, "> Work Mail") {
				t.Fatalf("lost filtered target: %s", view)
			}
			m.Update(keyRunes("D"))
			if !m.settingsPanel.accountDeletePending || m.settingsPanel.deleteAccount || m.settingsPanel.selectedAccountID != "work" || attempts != before+1 {
				t.Fatal("retry must require a fresh affirmative choice")
			}
			m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			if m.backend != b || len(m.cfg.Sources) != 2 || m.settingsPanel.panelSection != settingsPanelSectionAccounts {
				t.Fatal("failed disconnect changed the mailbox")
			}
		})
	}
}

func TestSettingsDismissValidationKeepsActiveAccountEdit(t *testing.T) {
	s := filteredAccountsForTest(t, 80, 24, "personal", "Work")
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	s = updateSettingsForTest(t, s, keyRunes(" draft"))
	m := New(&stubBackend{}, nil, "", nil, false)
	m.showSettings = true
	m.settingsPanel = s
	m.accountValidation = &accountValidationState{Message: "Account check failed"}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.accountValidation != nil || m.settingsPanel != s || s.panelSection != settingsPanelSectionAccount || !strings.Contains(s.accountDisplayName, "draft") {
		t.Fatal("closing an unrelated validation error discarded an active edit")
	}
}
