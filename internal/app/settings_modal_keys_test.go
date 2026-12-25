package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsAccountsFilterTreatsShortcutsAsText(t *testing.T) {
	for _, key := range []string{"e", "d", "D", "\\", "|"} {
		t.Run(key, func(t *testing.T) {
			cfg := &config.Config{Sources: []config.SourceConfig{
				{ID: "work-mail", Kind: "mail", AccountID: "work", DisplayName: "Design"},
				{ID: "home-mail", Kind: "mail", AccountID: "home", DisplayName: "Home"},
			}}
			s := NewSettings(SettingsModePanel, cfg)
			s.panelSection = settingsPanelSectionAccounts
			s.accountsMenuChoice = "account:work"
			s.buildForm()
			checkSettingsFilterInput(t, s, key)
		})
	}
}

func TestSettingsSyncFilterTreatsShortcutsAsText(t *testing.T) {
	for _, key := range []string{"W", "P", "C"} {
		t.Run(key, func(t *testing.T) {
			s := openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, nil), "Sync & Cleanup")
			for range 2 {
				s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyTab})
			}
			checkSettingsFilterInput(t, s, key)
		})
	}
}

func checkSettingsFilterInput(t *testing.T, s *Settings, key string) {
	t.Helper()
	section := s.panelSection
	s = updateSettingsForTest(t, s, keyRunes("/"))
	if !settingsFocusedFieldIsFilteringForTest(t, s) {
		t.Fatal("expected active filter")
	}
	s = updateSettingsForTest(t, s, keyRunes(key))
	if s.done || s.panelSection != section || s.accountDeletePending || s.deleteAccount {
		t.Fatalf("typing %q in the %s filter triggered a shortcut", key, section)
	}
	if view := renderSettingsViewForTest(t, s, 80, 24); !strings.Contains(view, "/"+key) {
		t.Fatalf("expected %q in the filter, got:\n%s", key, view)
	}
}

func TestSettingsSyncExplainsToolShortcutsAndZeroValues(t *testing.T) {
	s := openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, nil), "Sync & Cleanup")
	view := renderSettingsViewForTest(t, s, 120, 44)
	for _, want := range []string{"W  Automation rules", "P  Custom prompts", "C  Cleanup rules", "0 = 60s", "0 = disabled"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected Sync & Cleanup guidance %q, got:\n%s", want, view)
		}
	}
	if strings.Contains(view, "(minutes)0") || strings.Contains(view, "(hours)0") {
		t.Fatalf("zero-value instructions merged with a label:\n%s", view)
	}
}

func TestSettingsSyncUsesActiveValuesAndPreservesSeconds(t *testing.T) {
	cfg := &config.Config{}
	cfg.Sync.Interval, cfg.Sync.Idle = 90, true
	cfg.Sync.PollIntervalMinutes, cfg.Sync.IDLEEnabled = 5, false
	s := openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, cfg), "Sync & Cleanup")
	if !s.syncIDLE || !strings.Contains(renderSettingsViewForTest(t, s, 120, 44), "90s") {
		t.Fatal("Sync should show the current 90-second interval and active IMAP IDLE")
	}
	if got := s.buildConfig(); got.Sync != cfg.Sync {
		t.Fatal("unchanged settings modified a custom interval or IDLE preference")
	}
	s.syncPollStr, s.syncIDLE = "8", false
	got := s.buildConfig()
	if got.Sync.PollIntervalMinutes != 8 || got.Sync.Interval != 480 || got.Sync.Idle || got.Sync.IDLEEnabled {
		t.Fatalf("polling and saved preferences disagree: %+v", got.Sync)
	}
	s = openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, got), "Sync & Cleanup")
	if s.syncPollStr != "8" || s.syncIDLE {
		t.Fatal("saved sync settings did not round-trip")
	}
	s.syncPollStr, s.syncIDLE = "0", true
	after := s.buildConfig()
	if after.Sync.Interval != 60 || after.Sync.PollIntervalMinutes != 0 || !after.Sync.Idle || !after.Sync.IDLEEnabled {
		t.Fatalf("expected default fallback interval and IDLE: %+v", after.Sync)
	}
}
