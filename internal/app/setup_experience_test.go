package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsFirstRunExplainsOnlySelectedRoute(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	initial := renderSettingsViewForTest(t, s, 80, 24)
	if strings.Count(initial, "Recommended") > 1 || !strings.Contains(initial, "browser") {
		t.Errorf("expected one Google route explanation:\n%s", initial)
	}
	s = updateSettingsForTest(t, s, keyCode(tea.KeyDown))
	view := renderSettingsViewForTest(t, s, 80, 24)
	if strings.Contains(view, "Recommended") || strings.Contains(view, "fastest setup") || !strings.Contains(view, "Standard IMAP") || !strings.Contains(view, "SMTP") {
		t.Fatalf("selected IMAP route should explain server requirements:\n%s", view)
	}
	s.form.NextGroup()
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		view = renderSettingsViewForTest(t, s, size[0], size[1])
		if !strings.Contains(view, "Email address") || strings.Count(view, "Standard IMAP") != 1 || strings.Contains(view, "Recommended") || strings.Contains(view, "Custom IMAP") {
			t.Fatalf("IMAP details should keep the same route at %v:\n%s", size, view)
		}
	}
}

func TestSettingsFirstRunVerificationShowsAccount(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.provider, s.email = "imap", "mara+office@example.test"
	s.buildForm()
	s.form.NextGroup()
	s.form.NextGroup()
	view := renderSettingsViewForTest(t, s, 80, 24)
	for _, want := range []string{"Verify access", "Standard IMAP", s.email} {
		if strings.Count(view, want) != 1 {
			t.Errorf("expected one %q on the verification step:\n%s", want, view)
		}
	}
	cfg := &config.Config{}
	cfg.Credentials.Username = s.email
	s = NewSettingsWithOptions(SettingsModeWizard, cfg, SettingsOptions{FirstRunPreferencesOnly: true})
	view = renderSettingsViewForTest(t, s, 80, 24)
	for _, want := range []string{"Advanced settings", "Enter Herald", "Customize setup", cfg.Credentials.Username} {
		if strings.Count(view, want) != 1 {
			t.Errorf("expected one %q after validation:\n%s", want, view)
		}
	}
}

func TestAccountSwitcherDistinguishesActiveAndSelected(t *testing.T) {
	b := newAccountAwareStubBackend([]backend.AccountInfo{
		{SourceID: "work-mail", AccountID: "work", DisplayName: "Work Mail", Provider: "imap", Address: "work@example.test"},
		{SourceID: "personal-mail", AccountID: "personal", DisplayName: "Personal", Provider: "imap", Address: "me@example.test"},
	})
	b.snapshots = accountSwitcherSnapshots(b.accounts)
	m := accountSwitcherTestModel(b)
	b.activeSource = "work-mail"
	m.windowWidth, m.windowHeight = 80, 24
	m.handleKeyMsg(shortcutKeyPressMsg("alt+A"))
	m.handleKeyMsg(keyCode(tea.KeyDown))
	panel := stripANSI(m.renderAccountSwitcherPanel())
	assertFitsWidth(t, 80, panel)
	for _, want := range []string{"Active: Work Mail", "> Personal", "me@example.test"} {
		if !strings.Contains(panel, want) {
			t.Fatalf("missing %q:\n%s", want, panel)
		}
	}
	for _, duplicate := range []string{"up/down move", "enter switch", "Source:", "Account: personal", "esc close"} {
		if strings.Contains(panel, duplicate) {
			t.Fatalf("redundant shortcut or identifier %q in panel:\n%s", duplicate, panel)
		}
	}
	m.handleKeyMsg(keyCode(tea.KeyEsc))
	if m.showAccountSwitcher || m.activeSourceID != "work-mail" {
		t.Fatal("cancelling should leave the active account unchanged")
	}
}

func TestSettingsThemePickerPreviewsWithoutApplying(t *testing.T) {
	cfg := &config.Config{}
	cfg.Theme.Name = "inherited"
	s := openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, cfg), "Theme Selection")
	s = updateSettingsForTest(t, s, keyCode(tea.KeyDown))
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		view := renderSettingsViewForTest(t, s, size[0], size[1])
		for _, want := range []string{"Current Theme", "Herald dark", "> Mara", "Team", "Warning", "Enter: open"} {
			if !strings.Contains(view, want) {
				t.Fatalf("theme sample missing %q at %v:\n%s", want, size, view)
			}
		}
	}
	if s.themeName == "inherited" || cfg.Theme.Name != "inherited" {
		t.Fatal("preview must use the highlighted theme without changing the saved name")
	}
	s = updateSettingsForTest(t, s, keyCode(tea.KeyEsc))
	if s.panelSection != settingsPanelSectionMenu || cfg.Theme.Name != "inherited" || s.themeName != "inherited" {
		t.Fatalf("Esc must restore saved theme, got %q (saved %q)", s.themeName, cfg.Theme.Name)
	}
}
