package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/memory"
)

func renderSettingsRawViewForTest(t *testing.T, s *Settings, width, height int) string {
	t.Helper()
	updated, _ := s.Update(tea.WindowSizeMsg{Width: width, Height: height})
	s = updated.(*Settings)
	rendered := s.View().Content
	assertFitsWidth(t, width, rendered)
	assertFitsHeight(t, height, rendered)
	return rendered
}

func renderSettingsViewForTest(t *testing.T, s *Settings, width, height int) string {
	t.Helper()
	return ansi.Strip(renderSettingsRawViewForTest(t, s, width, height))
}

func renderSettingsViewContainingForTest(t *testing.T, s *Settings, width, height int, target string) string {
	t.Helper()
	var last string
	for i := 0; i < 20 && s.form.State != huh.StateCompleted; i++ {
		last = renderSettingsViewForTest(t, s, width, height)
		if strings.Contains(last, target) {
			return last
		}
		s.consumeFormNavigationCmd(s.form.NextGroup(), 0)
	}
	t.Fatalf("settings view containing %q not reached, last view:\n%s", target, last)
	return ""
}

func assertSettingsPanelCanReachText(t *testing.T, s *Settings, want string) *Settings {
	t.Helper()
	for i := 0; i < 36; i++ {
		rendered := renderSettingsViewForTest(t, s, 120, 42)
		normalized := strings.Join(strings.Fields(rendered), " ")
		if strings.Contains(normalized, want) {
			return s
		}
		s = updateSettingsForTest(t, s, huh.NextField())
	}
	t.Fatalf("expected settings form to reach %q while tabbing through fields", want)
	return s
}

func settingsLayoutTestMemory(id, status, freshness string, confidence float64) memory.Memory {
	return memory.Memory{
		ID:         id,
		Kind:       memory.KindTrackStatus,
		Claim:      "Memory " + id,
		Status:     status,
		Freshness:  freshness,
		Confidence: confidence,
		Evidence: []memory.Evidence{{
			SourceType: memory.SourceEmail,
			MessageID:  id + "@example.test",
		}},
	}
}

func TestSettingsWizardView_RendersHeraldChrome(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if !strings.Contains(rendered, "Herald Setup") {
		t.Fatalf("expected Herald setup title, got:\n%s", rendered)
	}
	for _, want := range []string{"Recommended", "Supported", "Gmail OAuth"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected setup messaging to include %q, got:\n%s", want, rendered)
		}
	}
	if !strings.Contains(rendered, "╭") || !strings.Contains(rendered, "╯") {
		t.Fatalf("expected bordered wizard shell, got:\n%s", rendered)
	}
}

func TestSettingsWizardFirstRunStartsWithAccountTypeChooser(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})

	if !s.alsoAddCalendar {
		t.Fatal("first-run Google path should default Google Calendar on")
	}

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"Account Type", "Gmail OAuth", "Standard IMAP", "Gmail (IMAP + App Password)", "ProtonMail Bridge", "Fastmail", "iCloud", "Outlook"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run account chooser to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Include Google Calendar", "Connect Google"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("first-run account chooser should not jump into Google details %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardFirstRunGoogleProviderIsCompactAndHasNoConnectButton(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.form.NextGroup()

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"Google account", "Mail", "Include Google Calendar"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run Google provider step to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Connect Google", "Other mail provider", "IMAP", "SMTP", "Validate IMAP and SMTP"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("first-run Google provider step should not show %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardFirstRunProviderChoiceRoutesToSelectedProviderDetails(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})

	for i := 0; i < 3; i++ {
		s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"IMAP preset", "ProtonMail Bridge", "127.0.0.1", "1143", "1025"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Proton provider details to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Google account", "Include Google Calendar", "Google address"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("provider choice should not route to Google detail %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardFirstRunProviderChoiceRebuildsDetailsAfterInitialResize(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s = updateSettingsForTest(t, s, tea.WindowSizeMsg{Width: 80, Height: 24})
	s.form.NextGroup()
	oldProvider := s.provider
	s.provider = "protonmail"
	s.syncProviderDefaults(oldProvider, s.provider)
	s.syncCalendarPairingForProviderChange(oldProvider, s.provider)

	rendered := ansi.Strip(s.View().Content)
	if s.provider != "protonmail" {
		t.Fatalf("provider = %q, want protonmail", s.provider)
	}
	for _, want := range []string{"IMAP preset", "ProtonMail Bridge", "Email address", "IMAP Host", "SMTP Host"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected selected provider details to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Google account", "Include Google Calendar", "Google address"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("selected provider details should not keep stale Google field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardFirstRunOtherProviderCanReachVerifyAccess(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.provider = "protonmail"
	s.firstRunOtherProvider = true
	s.syncProviderDefaults("gmail-oauth", s.provider)
	s.buildForm()

	for i := 0; i < 5; i++ {
		rendered := ansi.Strip(s.View().Content)
		if strings.Contains(rendered, "Verify access") {
			return
		}
		s.form.NextGroup()
	}
	t.Fatalf("expected other-provider setup to reach Verify access, got:\n%s", ansi.Strip(s.View().Content))
}

func TestSettingsWizardFirstRunProviderTabRoutesToSelectedProviderDetails(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})

	for i := 0; i < 3; i++ {
		s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyTab})

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"IMAP preset", "ProtonMail Bridge", "127.0.0.1"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Tab after provider choice to route to Proton details with %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Google account", "Include Google Calendar", "Google address"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("Tab after provider choice should not route to Google detail %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardFirstRunGoogleProviderShowsTypedEmailAfterRetry(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.email = "typo@gmial.com"
	s.form.NextGroup()
	s.ResetForRetry()

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	if !strings.Contains(rendered, "typo@gmial.com") {
		t.Fatalf("expected retry screen to preserve typed email, got:\n%s", rendered)
	}
	for _, notWant := range []string{"Account Type", "IMAP", "SMTP", "Validate IMAP and SMTP"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("first-run Google retry should not show protocol copy %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardOtherProviderShowsFallbackChoices(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.provider = "imap"
	s.buildForm()

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"Account Type", "Standard IMAP", "Gmail (IMAP + App Password)", "ProtonMail Bridge", "Fastmail", "iCloud", "Outlook"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected provider fallback to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizardView_MinimumSizeGuardAt50x15(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)

	rendered := renderSettingsViewForTest(t, s, 50, 15)

	if !strings.Contains(rendered, "Terminal too narrow") {
		t.Fatalf("expected minimum-size guard, got:\n%s", rendered)
	}
}

func TestSettingsWizard_GmailIMAPStepIncludesGuidance(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.provider = "gmail"
	s.buildForm()
	s.form.NextGroup()

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{
		"App Password",
		"imap.gmail.com",
		"smtp.gmail.com",
		"[click] App passwords",
		"Workspace",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Gmail guidance to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizardEscBackBypassesRequiredFieldValidation(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.form.NextGroup()

	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})

	rendered := renderSettingsViewForTest(t, s, 80, 24)
	if !strings.Contains(rendered, "Account Type") {
		t.Fatalf("expected Esc to return to account type without validating empty credentials, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "email address is required") {
		t.Fatalf("expected Esc back navigation to bypass required-field error, got:\n%s", rendered)
	}
}

func TestSettingsWizardShiftTabBackBypassesRequiredFieldValidation(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.form.NextGroup()

	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})

	rendered := renderSettingsViewForTest(t, s, 80, 24)
	if !strings.Contains(rendered, "Account Type") {
		t.Fatalf("expected Shift+Tab from first credentials control to return to account type, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "email address is required") {
		t.Fatalf("expected Shift+Tab back navigation to bypass required-field error, got:\n%s", rendered)
	}
}

func TestSettingsWizard_ProtonMailPresetFieldsArePrepopulated(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunAccountOnly: true})
	s.firstRunOtherProvider = true
	s.provider = "protonmail"
	s.syncProviderDefaults("gmail-oauth", s.provider)
	s.buildForm()
	s.form.NextGroup()

	rendered := renderSettingsViewForTest(t, s, 80, 24)
	for _, want := range []string{"127.0.0.1", "1143", "1025"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected ProtonMail Bridge preset field %q to be visible, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizardPreferencesOmitAdvancedSyncCleanupControls(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunPreferencesOnly: true})
	var views []string
	for i := 0; i < 12 && s.form.State != huh.StateCompleted; i++ {
		views = append(views, renderSettingsViewForTest(t, s, 120, 40))
		s.form.NextGroup()
	}
	rendered := strings.Join(views, "\n")
	for _, notWant := range []string{
		"Poll Interval",
		"Enable IMAP IDLE",
		"Reclaim offline cache storage",
		"Auto-Cleanup Schedule",
	} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected first-run preferences to omit advanced sync/cleanup control %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardPreferencesStartWithEnterHerald(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunPreferencesOnly: true})

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{"Advanced settings", "Memories", "Theme", "AI", "Keyboard", "Offline Cache", "Signature", "Enter Herald", "Customize setup"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected post-validation setup screen to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Ollama Host", "Poll Interval", "Auto-Cleanup Schedule"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected post-validation setup screen to keep %q out of the compact review, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelSyncCleanupKeepsAdvancedControls(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Sync & Cleanup")

	var views []string
	for i := 0; i < 8; i++ {
		views = append(views, renderSettingsViewForTest(t, s, 120, 40))
		s = updateSettingsForTest(t, s, huh.NextField())
	}
	rendered := strings.Join(views, "\n")
	for _, want := range []string{
		"Poll Interval",
		"Enable IMAP IDLE",
		"Lightweight previews",
		"Message bodies without attachments",
		"Full offline archive",
		"Reclaim offline cache storage",
		"Auto-Cleanup Schedule",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected in-app Sync & Cleanup to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizard_SyncCleanupUsesCompactOfflineCachePolicyLabels(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	focusSyncCleanupSettingsGroupForTest(t, s)

	rendered := renderSettingsViewForTest(t, s, 120, 40)
	normalized := strings.Join(strings.Fields(rendered), " ")
	for _, oldCopy := range []string{
		"First open/prewarm",
		"media fetches on demand",
		"No attachments - preview data",
		"Preserve all data - attachments too",
	} {
		if strings.Contains(normalized, oldCopy) {
			t.Fatalf("expected setup wizard to omit distracting copy %q, got:\n%s", oldCopy, rendered)
		}
	}
}

func TestSettingsWizard_DefaultShowsGmailOAuthAndIMAPFallbacks(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)

	var labels []string
	for _, option := range s.accountTypeOptions() {
		labels = append(labels, option.Key)
	}
	rendered := strings.Join(labels, "\n")

	for _, want := range []string{
		"Gmail OAuth",
		"Gmail (IMAP + App Password)",
		"ProtonMail Bridge",
		"Fastmail",
		"iCloud",
		"Outlook",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected default wizard account choices to include %q, got:\n%s", want, rendered)
		}
	}
	if strings.Contains(rendered, "(Experimental)") {
		t.Fatalf("expected default wizard account choices to avoid experimental labels, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "Gmail OAuth (Experimental)") {
		t.Fatalf("expected Gmail OAuth to be GA-labeled, got:\n%s", rendered)
	}
}

func TestSettingsPanel_StillShowsGmailOAuth(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)

	var labels []string
	for _, option := range s.accountTypeOptions() {
		labels = append(labels, option.Key)
	}
	rendered := strings.Join(labels, "\n")

	if !strings.Contains(rendered, "Gmail OAuth") {
		t.Fatalf("expected in-app settings panel to keep Gmail OAuth visible, got:\n%s", rendered)
	}
}

func TestSettingsPanelOpensTopLevelCategoryMenu(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{"Accounts", "AI", "Sync & Cleanup", "Memories", "Keyboard", "Theme Selection", "Theme Editor", "Signature", "MCP access"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected settings menu to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Account Type", "Email address", "AI Provider", "Keyboard Profile", "Email Signature"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected settings menu not to show category form field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsMenuSearchByTask(t *testing.T) {
	for query, section := range map[string]settingsPanelSection{
		"ai": settingsPanelSectionAI, "calendar": settingsPanelSectionCalendar,
		"mcp": settingsPanelSectionMCP, "rules": settingsPanelSectionSync,
		"cache": settingsPanelSectionSync, "embeddings": settingsPanelSectionAI,
		"identities": settingsPanelSectionAccounts,
	} {
		t.Run(query, func(t *testing.T) {
			s := NewSettings(SettingsModePanel, nil)
			s.setSize(80, 24)
			for _, c := range "/" + query {
				s = updateSettingsForTest(t, s, keyRunes(string(c)))
			}
			view := renderSettingsViewForTest(t, s, 80, 24)
			if !strings.Contains(view, "esc exit filter") || strings.Count(view, "esc exit") != 1 {
				t.Fatalf("expected a single filter-specific Esc hint:\n%s", view)
			}
			s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
			if s.menu.details && s.form == nil {
				if s.menu.matches()[s.menu.cursor].section != section {
					t.Fatalf("/%s selected wrong category", query)
				}
				return
			}
			if s.panelSection != section {
				t.Fatalf("/%s opened %q instead of %q", query, s.panelSection, section)
			}
		})
	}
}

func TestSettingsSidebarKeepsSelectionAfterSave(t *testing.T) {
	m := pressSettingsPanelForTest(t, makeSizedModel(t, 80, 24))
	s := openSettingsPanelCategoryForTest(t, m.settingsPanel, "MCP access")
	s.allowMCPSharing = true
	m.applySettingsSaved(SettingsSavedMsg{Config: s.buildConfig(), ReturnToMenu: true})
	view := renderSettingsViewForTest(t, m.settingsPanel, 80, 24)
	if !strings.Contains(view, "› MCP access") || !strings.Contains(strings.Join(strings.Fields(view), " "), "Client access On") {
		t.Fatalf("saved category or new state missing:\n%s", view)
	}
}

func TestSettingsSidebarKeyBindings(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	for _, k := range []tea.KeyPressMsg{keyRunes("G"), keyRunes("g"), {Code: 'n', Mod: tea.ModCtrl}} {
		s = updateSettingsForTest(t, s, k)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if !s.menu.details || s.menu.matches()[s.menu.cursor].section != settingsPanelSectionAI {
		t.Fatal("expected AI values after Ctrl+N and Enter")
	}
}

func TestSettingsMenuKeepsHintsWhenOpenedWithShift(t *testing.T) {
	m := pressSettingsPanelForTest(t, makeSizedModel(t, 80, 24))
	m.modifierHintMods = tea.ModShift
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "/: filter") {
		t.Fatalf("Settings hints replaced by unrelated actions: %s", hints)
	}
}

func TestSettingsMenuFilterUpdatesBackdrop(t *testing.T) {
	m := pressSettingsPanelForTest(t, makeSizedModel(t, 80, 24))
	_ = m.View()
	for _, c := range "/mcp" {
		m.Update(keyRunes(string(c)))
	}
	view := stripANSI(m.View().Content)
	backdrop := stripANSI(m.settingsBackdrop.Content)
	if !strings.Contains(backdrop, "esc: exit filter") || strings.Contains(backdrop, "esc: exit settings") {
		t.Errorf("footer still describes unfiltered settings:\n%s", backdrop)
	}
	if !strings.Contains(view, "herald settings mcp") {
		t.Errorf("the CLI command must stay together in the preview")
	}
}

func TestSettingsSidebarNavigationAndResize(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	view := renderSettingsViewForTest(t, s, 80, 24)
	if !strings.Contains(view, "1/11") || !strings.Contains(view, "sending identities") {
		t.Fatalf("missing list position or Accounts preview:\n%s", view)
	}
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnd})
	view = renderSettingsViewForTest(t, s, 65, 16)
	if !strings.Contains(view, "11/11") || !strings.Contains(view, "Signature") {
		t.Fatalf("short sidebar did not scroll to the selection:\n%s", view)
	}
	s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyHome})
	for _, c := range "/mcp" {
		s = updateSettingsForTest(t, s, keyRunes(string(c)))
	}
	view = renderSettingsViewForTest(t, s, 80, 24)
	if !strings.Contains(view, "1 match") || !strings.Contains(view, "MCP access") || strings.Contains(view, "Theme Editor") {
		t.Fatalf("filter did not narrow the list:\n%s", view)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	view = renderSettingsViewForTest(t, s, 220, 50)
	if !strings.Contains(view, "Theme Editor") || !strings.Contains(view, "Allow attached MCP clients access?") {
		t.Fatalf("wide editor lost sidebar or content:\n%s", view)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEscape})
	view = renderSettingsViewForTest(t, s, 80, 24)
	if !strings.Contains(view, "1 match") || !strings.Contains(view, "MCP access") {
		t.Fatalf("Esc lost the active category:\n%s", view)
	}
	for _, c := range "/unknown" {
		s = updateSettingsForTest(t, s, keyRunes(string(c)))
	}
	s, _ = updateAndPumpSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyEnter})
	if view = renderSettingsViewForTest(t, s, 80, 24); !strings.Contains(view, "No matching settings") || s.panelSection != settingsPanelSectionMenu {
		t.Fatalf("expected empty result and recovery hint:\n%s", view)
	}
}

func TestSettingsPanelMemoriesCategoryShowsMemoryFieldsOnly(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg := &config.Config{}
	cfg.Memories = memory.DefaultSettings()
	cfg.Memories.Directory = "memories"
	cfg.Memories.Obsidian.VaultPath = "~/Library/Mobile Documents/iCloud~md~obsidian/Documents/Life organizer"

	s := NewSettings(SettingsModePanel, cfg)
	s = openSettingsPanelCategoryForTest(t, s, "Memories")
	if s.memoryDirectory != cfg.Memories.Directory {
		t.Fatal("settings did not retain configured memory directory")
	}

	rendered := renderSettingsViewForTest(t, s, 120, 42)
	normalized := strings.Join(strings.Fields(rendered), " ")
	for _, want := range []string{
		"Herald Memories",
		"Memory directory",
		"Source folders",
		"Obsidian-friendly output",
		"Memory tasks",
		"6 exposed templates",
	} {
		if !strings.Contains(normalized, want) {
			t.Fatalf("expected Memories settings to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{
		"People destination",
		"Chat retrieval threshold",
	} {
		if strings.Contains(normalized, notWant) {
			t.Fatalf("expected setup page to hide advanced field %q, got:\n%s", notWant, rendered)
		}
	}
	for _, want := range []string{
		"Extract memories from cached mail",
		"Show Compose Radar nudges",
	} {
		taskView := renderSettingsViewContainingForTest(t, s, 120, 42, want)
		if !strings.Contains(taskView, want) {
			t.Fatalf("expected memory task view to include %q, got:\n%s", want, taskView)
		}
	}
	for _, want := range []string{
		"Automatic extraction trigger",
		"Manual - only when explicitly refreshed",
		"Prompt template inventory",
		"Advanced Rules",
		"Low-confidence memories",
		"Chat retrieval threshold",
		"Retention days",
	} {
		_ = renderSettingsViewContainingForTest(t, s, 120, 42, want)
	}
	s.memoryObsidianEnabled = true
	s.buildForm()
	for _, want := range []string{
		"Obsidian Output",
		"Show YAML headers",
		"Frontmatter mode",
		"Link mode",
		"Tag mode",
		"People destination",
	} {
		_ = renderSettingsViewContainingForTest(t, s, 120, 42, want)
	}
	for _, notWant := range []string{"Email address", "AI Provider", "Keyboard Profile", "Email Signature"} {
		if strings.Contains(normalized, notWant) {
			t.Fatalf("expected Memories settings to skip unrelated field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelMemoriesCategoryShowsStoreCounts(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Memories = memory.DefaultSettings()
	cfg.Memories.Directory = dir
	cfg.Memories.UpdateRules.LowConfidenceDisposition = memory.LowConfidenceReview
	cfg.Memories.UpdateRules.MatchThreshold = 0.80
	store, err := memory.NewFileStoreWithClock(dir, func() time.Time {
		return time.Date(2026, 6, 6, 12, 0, 0, 0, time.UTC)
	})
	if err != nil {
		t.Fatalf("NewFileStoreWithClock: %v", err)
	}
	for _, candidate := range []memory.Memory{
		settingsLayoutTestMemory("active", memory.StatusActive, memory.FreshnessFresh, 0.95),
		settingsLayoutTestMemory("stale", memory.StatusStale, memory.FreshnessStale, 0.90),
		settingsLayoutTestMemory("conflict", memory.StatusConflict, memory.FreshnessFresh, 0.92),
		settingsLayoutTestMemory("low", memory.StatusActive, memory.FreshnessFresh, 0.50),
	} {
		if _, _, err := store.Append(context.Background(), candidate); err != nil {
			t.Fatalf("Append(%s): %v", candidate.ID, err)
		}
	}

	s := NewSettings(SettingsModePanel, cfg)
	s = openSettingsPanelCategoryForTest(t, s, "Memories")

	rendered := renderSettingsViewForTest(t, s, 120, 42)
	normalized := strings.Join(strings.Fields(rendered), " ")
	if !strings.Contains(normalized, "Memory records: total 4 / stale 1 / review 2") {
		t.Fatalf("expected memory store counts in Settings, got:\n%s", rendered)
	}
}

func TestSettingsPanelSignatureCategorySkipsUnrelatedFields(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Signature")

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if !strings.Contains(rendered, "Email Signature") {
		t.Fatalf("expected Signature category to show signature field, got:\n%s", rendered)
	}
	for _, notWant := range []string{"Account Type", "AI Provider", "Poll Interval"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected Signature category to skip unrelated field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelAICategorySkipsAccountValidation(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "AI")

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if !strings.Contains(rendered, "AI Setup") {
		t.Fatalf("expected AI category to show compact AI setup presets without account fields, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "MCP access") || !strings.Contains(rendered, "permissions") {
		t.Fatalf("missing directions to permissions and standalone MCP access:\n%s", rendered)
	}
	for _, notWant := range []string{"Email address", "Password", "IMAP Host", "Email Signature"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected AI category to skip unrelated field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelKeyboardCategorySkipsUnrelatedFields(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Keyboard")

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if !strings.Contains(rendered, "Keyboard Profile") {
		t.Fatalf("expected Keyboard category to show keyboard profile, got:\n%s", rendered)
	}
	for _, notWant := range []string{"Account Type", "AI Provider", "Email Signature"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected Keyboard category to skip unrelated field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelKeyboardDefaultHidesCustomKeymap(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Keyboard")

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if !strings.Contains(rendered, "Keyboard Profile") {
		t.Fatalf("expected Keyboard category to show keyboard profile, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "Custom Keymap") {
		t.Fatalf("expected default keyboard profile to hide custom keymap, got:\n%s", rendered)
	}
}

func TestSettingsPanelKeyboardCustomShowsCustomKeymap(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.keyboardProfile = keyboardProfileCustom
	s.customKeymap = "~/.config/herald/keymaps/work.yaml"
	s = openSettingsPanelCategoryForTest(t, s, "Keyboard")

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{"Keyboard Profile", "Custom YAML", "Custom Keymap", "~/.config/herald/keymaps/work.yaml"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected custom keyboard profile to show %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsPanelKeyboardSelectingCustomShowsCustomKeymap(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s.customKeymap = "~/.config/herald/keymaps/work.yaml"
	s = openSettingsPanelCategoryForTest(t, s, "Keyboard")

	for i := 0; i < 3; i++ {
		s = updateSettingsForTest(t, s, tea.KeyPressMsg{Code: tea.KeyDown})
	}
	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{"Custom YAML", "Custom Keymap", "~/.config/herald/keymaps/work.yaml"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected selected custom keyboard profile to show %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsPanelThemeSelectionCategoryShowsPickerAndInstallOnly(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Theme Selection")

	var views []string
	for i := 0; i < 4; i++ {
		views = append(views, renderSettingsViewForTest(t, s, 100, 32))
		s = updateSettingsForTest(t, s, huh.NextField())
	}
	rendered := strings.Join(views, "\n--- next field ---\n")

	for _, want := range []string{
		"Current Theme",
		"Image style",
		"Install local theme YAML",
		"Save changes",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Theme Selection category to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{
		"Theme Role",
		"Foreground",
		"Background",
		"Foreground Picker",
		"Background Picker",
		"Live preview",
		"Save As New Theme",
	} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected Theme Selection category to skip editor field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelThemeEditorCategoryShowsRoleEditorOnly(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "Theme Editor")

	var views []string
	for i := 0; i < 10; i++ {
		views = append(views, renderSettingsViewForTest(t, s, 100, 32))
		s = updateSettingsForTest(t, s, huh.NextField())
	}
	rendered := strings.Join(views, "\n--- next field ---\n")

	for _, want := range []string{
		"Theme Role",
		"Foreground",
		"Background",
		"Foreground Picker",
		"Background Picker",
		"xterm-256",
		"RGB",
		"Live preview",
		"Save As New Theme",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Theme Editor category to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Current Theme", "Install local theme YAML", "Account Type", "AI Provider", "Email Signature"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected Theme Editor category to skip unrelated field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardThemeStepOnlyShowsThemePicker(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)

	var views []string
	for i := 0; i < 12; i++ {
		view := renderSettingsViewForTest(t, s, 100, 32)
		if strings.Contains(view, "Current Theme") {
			for j := 0; j < 8; j++ {
				views = append(views, renderSettingsViewForTest(t, s, 100, 32))
				s = updateSettingsForTest(t, s, huh.NextField())
			}
			break
		}
		s.form.NextGroup()
	}
	if len(views) == 0 {
		t.Fatalf("expected setup wizard to include a Theme step")
	}
	rendered := strings.Join(views, "\n--- next field ---\n")

	for _, want := range []string{"Current Theme", "Inherited", "Herald dark", "Herald light"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected setup wizard Theme step to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{
		"Install local theme YAML",
		"Theme Role",
		"Foreground",
		"Background",
		"Live preview",
		"Reset selected role",
		"Reset all theme overrides",
		"Save As New Theme",
	} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected setup wizard Theme step to hide advanced field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardPreferencesThemeStepOnlyShowsThemePicker(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunPreferencesOnly: true})
	s.firstRunCustomizePreferences = true
	s.buildForm()

	var views []string
	for i := 0; i < 12; i++ {
		view := renderSettingsViewForTest(t, s, 100, 32)
		if strings.Contains(view, "Current Theme") {
			for j := 0; j < 8; j++ {
				views = append(views, renderSettingsViewForTest(t, s, 100, 32))
				s = updateSettingsForTest(t, s, huh.NextField())
			}
			break
		}
		s.form.NextGroup()
	}
	if len(views) == 0 {
		t.Fatalf("expected first-run preferences to include a Theme step")
	}
	rendered := strings.Join(views, "\n--- next field ---\n")

	for _, want := range []string{"Current Theme", "Inherited", "Herald dark", "Herald light"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run preferences Theme step to include %q, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{
		"Install local theme YAML",
		"Theme Role",
		"Foreground",
		"Background",
		"Live preview",
		"Reset selected role",
		"Reset all theme overrides",
		"Save As New Theme",
	} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("expected first-run preferences Theme step to hide advanced field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsWizardDoesNotShowPanelCategoryMenu(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if strings.Contains(rendered, "Accounts") || strings.Contains(rendered, "Sync & Cleanup") {
		t.Fatalf("expected first-run wizard to remain linear without panel category menu, got:\n%s", rendered)
	}
	if !strings.Contains(rendered, "Account Type") {
		t.Fatalf("expected first-run wizard to still start at account type, got:\n%s", rendered)
	}
}

func TestSettingsPanelMenuHintsExplainOpenFilterAndExit(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)

	rendered := renderSettingsViewForTest(t, s, 80, 24)
	normalized := strings.Join(strings.Fields(rendered), " ")

	for _, want := range []string{"enter open", "/ filter", "esc exit"} {
		if !strings.Contains(normalized, want) {
			t.Fatalf("expected settings menu hints to include %q, got:\n%s", want, rendered)
		}
	}
	if strings.Contains(normalized, "enter submit") {
		t.Fatalf("expected settings menu hints to avoid submit wording, got:\n%s", rendered)
	}
}

func TestModelSettingsBottomHintsReflectSettingsMenuAndCategory(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()

	updated := pressSettingsPanelForTest(t, m)
	menuHints := stripANSI(updated.renderKeyHints())
	for _, want := range []string{"enter: open category", "/: filter", "esc: exit settings"} {
		if !strings.Contains(menuHints, want) {
			t.Fatalf("expected settings menu bottom hints to include %q, got:\n%s", want, menuHints)
		}
	}
	if strings.Contains(menuHints, "S: settings") {
		t.Fatalf("expected settings menu bottom hints to replace the underlying tab hints, got:\n%s", menuHints)
	}

	opened := openSettingsPanelCategoryForTest(t, updated.settingsPanel, "Signature")
	updated.settingsPanel = opened
	categoryHints := stripANSI(updated.renderKeyHints())
	for _, want := range []string{"tab: fields", "enter: edit/select", "esc: back to settings menu"} {
		if !strings.Contains(categoryHints, want) {
			t.Fatalf("expected settings category bottom hints to include %q, got:\n%s", want, categoryHints)
		}
	}
}

func pressSettingsPanelForTest(t *testing.T, m *Model) *Model {
	t.Helper()
	model, _ := m.handleKeyMsg(keyRunes("S"))
	updated := model.(*Model)
	if !updated.showSettings || updated.settingsPanel == nil {
		t.Fatalf("expected S to open settings panel")
	}
	return updated
}

func TestSettingsPanelOpensFromCalendarAndPreservesContext(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.activeTab = tabCalendar
	m.calendarAvailable = true
	m.calendarView = calendarViewWeek
	m.calendarFocus = calendarFocusRail
	m.calendarCursor = 2
	m.calendarRailCursor = 1
	m.calendarHiddenCollections = map[string]bool{"work": true}

	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "S: settings") {
		t.Fatalf("expected Calendar key hints to advertise settings, got:\n%s", hints)
	}

	updated := pressSettingsPanelForTest(t, m)

	if updated.activeTab != tabCalendar {
		t.Fatalf("activeTab = %v, want calendar", updated.activeTab)
	}
	if updated.calendarView != calendarViewWeek {
		t.Fatalf("calendarView = %q, want %q", updated.calendarView, calendarViewWeek)
	}
	if updated.calendarFocus != calendarFocusRail {
		t.Fatalf("calendarFocus = %v, want rail", updated.calendarFocus)
	}
	if updated.calendarCursor != 2 || updated.calendarRailCursor != 1 {
		t.Fatalf("calendar cursor state changed: event=%d rail=%d", updated.calendarCursor, updated.calendarRailCursor)
	}
	if !updated.calendarHiddenCollections["work"] {
		t.Fatalf("calendar filter state was not preserved")
	}

	model, _ := updated.Update(SettingsCancelledMsg{})
	closed := model.(*Model)
	if closed.showSettings || closed.settingsPanel != nil {
		t.Fatalf("expected settings to close after cancellation")
	}
	if closed.activeTab != tabCalendar || closed.calendarView != calendarViewWeek || closed.calendarFocus != calendarFocusRail {
		t.Fatalf("calendar context changed after closing settings: tab=%v view=%q focus=%v", closed.activeTab, closed.calendarView, closed.calendarFocus)
	}
	if closed.calendarCursor != 2 || closed.calendarRailCursor != 1 || !closed.calendarHiddenCollections["work"] {
		t.Fatalf("calendar selection/filter state changed after closing settings")
	}
}

func TestSettingsOverlayReusesBackdropDuringPanelNavigation(t *testing.T) {
	m := makeSizedModel(t, 120, 40)
	m.activeTab = tabCalendar
	m.calendarAvailable = true
	m.calendarView = calendarViewAgenda
	m.calendarEvents = testCalendarEvents()
	m.calendarAgendaStart, m.calendarAgendaEnd = calendarAgendaWindowFor(m.calendarEvents[0].Start)

	updated := pressSettingsPanelForTest(t, m)
	_ = updated.View()
	if !updated.settingsBackdrop.Valid || updated.settingsBackdrop.Content == "" {
		t.Fatalf("expected first settings render to populate backdrop cache")
	}
	firstBackdrop := updated.settingsBackdrop.Content

	model, _ := updated.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	updated = model.(*Model)
	_ = updated.View()
	if !updated.settingsBackdrop.Valid {
		t.Fatalf("expected settings backdrop cache to remain valid after panel navigation")
	}
	if updated.settingsBackdrop.Content != firstBackdrop {
		t.Fatalf("settings backdrop was re-rendered during ordinary settings navigation")
	}

	model, _ = updated.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	updated = model.(*Model)
	_ = updated.View()
	if !updated.settingsBackdrop.Valid || updated.settingsBackdrop.Content == firstBackdrop {
		t.Fatalf("expected resize to invalidate and refresh settings backdrop cache")
	}
}

func findRenderedText(lines []string, needle string) (int, int) {
	for row, line := range lines {
		if col := strings.Index(line, needle); col >= 0 {
			return row, col
		}
	}
	return -1, -1
}

func lineHasHorizontalRule(line string) bool {
	return strings.Count(line, "─") >= 8
}

func TestSettingsPanelRendersCompactCenteredModalOverCurrentView(t *testing.T) {
	m := makeSizedModel(t, 220, 50)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()

	updated := pressSettingsPanelForTest(t, m)

	rendered := updated.View().Content
	assertFitsWidth(t, 220, rendered)
	assertFitsHeight(t, 50, rendered)
	lines := strings.Split(stripANSI(rendered), "\n")
	if len(lines) < 40 {
		t.Fatalf("expected settings overlay to preserve full terminal view, got %d lines:\n%s", len(lines), stripANSI(rendered))
	}
	if !strings.Contains(lines[0], "Herald") {
		t.Fatalf("expected current view to remain visible behind settings, got first line %q", lines[0])
	}
	titleRow, titleCol := findRenderedText(lines, "Accounts")
	if titleRow < 8 {
		t.Fatalf("expected settings content to be vertically centered in a compact modal, row=%d:\n%s", titleRow, stripANSI(rendered))
	}
	if titleCol < 40 || titleCol > 100 {
		t.Fatalf("expected settings content to be horizontally centered in a compact modal, col=%d:\n%s", titleCol, stripANSI(rendered))
	}
}

func TestSettingsPanelInternalFooterHintHasDividerAndLowerRow(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()

	updated := pressSettingsPanelForTest(t, m)

	rendered := stripANSI(updated.View().Content)
	lines := strings.Split(rendered, "\n")
	hintIdx := indexLineContaining(lines, "↑ up")
	if hintIdx < 1 {
		t.Fatalf("expected settings internal footer hint, got:\n%s", rendered)
	}
	if !lineHasHorizontalRule(lines[hintIdx-1]) {
		t.Fatalf("expected settings divider immediately above footer hint, got previous line %q:\n%s", lines[hintIdx-1], rendered)
	}
	if hintIdx+2 >= len(lines) || !strings.Contains(lines[hintIdx+2], "╰") {
		t.Fatalf("expected settings footer hint to move one row lower while preserving bottom padding; following lines=%q / %q:\n%s", lines[min(hintIdx+1, len(lines)-1)], lines[min(hintIdx+2, len(lines)-1)], rendered)
	}
}

func TestSettingsPanelFitsAt80ColsAsModal(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()

	updated := pressSettingsPanelForTest(t, m)

	rendered := updated.View().Content
	assertFitsWidth(t, 80, rendered)
	assertFitsHeight(t, 24, rendered)
	lines := strings.Split(strings.TrimRight(stripANSI(rendered), "\n"), "\n")
	if len(lines) > 24 {
		t.Fatalf("expected settings modal to fit 80x24 height, got %d lines:\n%s", len(lines), stripANSI(rendered))
	}
	if !strings.Contains(lines[0], "Herald") {
		t.Fatalf("expected settings modal to keep the current view visible at 80x24, got first line %q", lines[0])
	}
	titleRow, _ := findRenderedText(lines, "Accounts")
	if titleRow < 2 {
		t.Fatalf("expected settings modal to leave a vertical margin at 80x24, row=%d:\n%s", titleRow, stripANSI(rendered))
	}
}

func TestSettingsAccountsListIntroDoesNotOrphanHeraldAt80Cols(t *testing.T) {
	existing := &config.Config{Sources: []config.SourceConfig{
		{ID: "work-mail", Kind: "mail", AccountID: "work", DisplayName: "Work", Credentials: config.CredentialsConfig{Username: "work@example.com"}},
	}}
	s := NewSettings(SettingsModePanel, existing)
	s.panelSection = settingsPanelSectionAccounts
	s.buildForm()

	rendered := renderSettingsViewForTest(t, s, 80, 24)
	for _, line := range strings.Split(rendered, "\n") {
		if strings.Trim(line, " │") == "Herald" {
			t.Fatalf("accounts intro should not wrap Herald onto an orphan line at 80 columns, got:\n%s", rendered)
		}
	}
}

func TestSettingsPanelSignatureFieldKeepsFooterAt80x24(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	focusSignatureSettingsGroup(t, s)

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{"Email Signature", "enter new line", "tab next"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected settings signature panel to include %q at 80x24, got:\n%s", want, rendered)
		}
	}
	for _, line := range strings.Split(rendered, "\n") {
		if strings.Contains(line, "╰") && strings.Contains(line, "╯") {
			return
		}
	}
	t.Fatalf("expected settings signature panel to keep the bottom border at 80x24, got:\n%s", rendered)
}

func TestSettingsPanelAICustomModelGuidanceKeepsBottomBorderAt80x24(t *testing.T) {
	existing := &config.Config{}
	existing.AI.Provider = "ollama"
	existing.Ollama.Host = defaultOllamaHost
	existing.Ollama.Model = "llama3.2:3b"
	existing.Ollama.EmbeddingModel = "nomic-embed-text"
	existing.Semantic.Provider = config.EmbeddingProviderOllama
	existing.Semantic.Model = "nomic-embed-text"
	s := NewSettings(SettingsModePanel, existing)
	s = openSettingsPanelCategoryForTest(t, s, "AI")

	rendered := renderSettingsViewContainingForTest(t, s, 80, 24, "Model recommendations")

	for _, want := range []string{"Model recommendations", "gemma3:4b", "translation"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected AI settings guidance to include %q at 80x24, got:\n%s", want, rendered)
		}
	}
	for _, line := range strings.Split(rendered, "\n") {
		if strings.HasSuffix(strings.Trim(line, " │"), "-") {
			t.Fatalf("expected AI settings model names not to hyphen-wrap at 80x24, got line %q in:\n%s", line, rendered)
		}
		if strings.Contains(line, "╰") && strings.Contains(line, "╯") {
			return
		}
	}
	t.Fatalf("expected AI settings custom model guidance to keep the bottom border at 80x24, got:\n%s", rendered)
}

func TestSettingsPanelUsesMinimumSizeGuardWhenTooSmall(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()
	opened := pressSettingsPanelForTest(t, m)

	model, _ := opened.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	resized := model.(*Model)

	if resized.windowWidth != 50 || resized.windowHeight != 15 {
		t.Fatalf("expected parent model to track settings resize, got %dx%d", resized.windowWidth, resized.windowHeight)
	}
	rendered := resized.View().Content
	assertFitsWidth(t, 50, rendered)
	assertFitsHeight(t, 15, rendered)
	if !strings.Contains(stripANSI(rendered), "Terminal too narrow") {
		t.Fatalf("expected minimum-size guard instead of clipped settings form, got:\n%s", stripANSI(rendered))
	}
}

func TestSettingsPanelResizeKeepsBackdropAndModalInSync(t *testing.T) {
	m := makeSizedModel(t, 220, 50)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()
	opened := pressSettingsPanelForTest(t, m)

	model, _ := opened.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	resized := model.(*Model)

	if resized.windowWidth != 80 || resized.windowHeight != 24 {
		t.Fatalf("expected parent model to track resize while settings is open, got %dx%d", resized.windowWidth, resized.windowHeight)
	}
	if resized.settingsPanel == nil || resized.settingsPanel.width != 80 || resized.settingsPanel.height != 24 {
		t.Fatalf("expected settings panel to receive resize, got %#v", resized.settingsPanel)
	}
	rendered := resized.View().Content
	assertFitsWidth(t, 80, rendered)
	assertFitsHeight(t, 24, rendered)
	lines := strings.Split(stripANSI(rendered), "\n")
	if !strings.Contains(lines[0], "Herald") {
		t.Fatalf("expected resized settings modal to keep backdrop aligned, got first line %q", lines[0])
	}
	if !strings.Contains(stripANSI(rendered), "Accounts") {
		t.Fatalf("expected settings content after resize, got:\n%s", stripANSI(rendered))
	}
}

func TestSettingsWizard_GmailSummaryUsesShortClickableLinks(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	updated, _ := s.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	s = updated.(*Settings)

	updated, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	s = updated.(*Settings)
	updated, _ = s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	s = updated.(*Settings)
	rendered := s.View().Content
	plain := ansi.Strip(rendered)

	for _, want := range []string{
		"[click] App passwords",
		"[click] Add Gmail to another client",
		"[click] Workspace IMAP setup",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("expected short clickable Gmail docs label %q, got:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "https://myaccount.google.com/apppasswords") {
		t.Fatalf("expected raw Gmail docs URL to be hidden behind a short clickable label, got:\n%s", plain)
	}
	if !strings.Contains(rendered, "\x1b]8;;https://myaccount.google.com/apppasswords") {
		t.Fatalf("expected OSC 8 hyperlink for Gmail docs, got raw view:\n%q", rendered)
	}
}

func TestSettingsWizard_AIProviderChoicesIncludeDefaultCustomAndDisabled(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.form.NextGroup()
	s.form.NextGroup()

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	for _, want := range []string{
		"AI Setup",
		"Ollama local default",
		"OpenAI default",
		"Claude API default",
		"OpenAI-compatible endpoint",
		"AI disabled",
		"Advanced manual config",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected compact AI setup choices to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizardFirstRunCustomizedAIStartsWithCompactSetupPreset(t *testing.T) {
	s := NewSettingsWithOptions(SettingsModeWizard, nil, SettingsOptions{FirstRunPreferencesOnly: true})
	s.firstRunCustomizePreferences = true
	s.buildForm()

	rendered := renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{
		"Memory Setup",
		"Herald Memories",
		"Memory directory",
		"Source folders",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run custom setup to start with memory setup field %q, got:\n%s", want, rendered)
		}
	}
	s.form.NextGroup()
	rendered = renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{
		"Memory Tasks",
		"Extract memories from cached mail",
		"Show Compose Radar nudges",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run custom memory tasks to include %q, got:\n%s", want, rendered)
		}
	}
	s.form.NextGroup()
	rendered = renderSettingsViewForTest(t, s, 100, 32)
	for _, want := range []string{
		"AI Setup",
		"Ollama local default",
		"OpenAI default",
		"Claude API default",
		"OpenAI-compatible endpoint",
		"AI disabled",
		"Advanced manual config",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected first-run custom AI presets to include %q after memory setup, got:\n%s", want, rendered)
		}
	}
	for _, notWant := range []string{"Chat Role", "Embedding Role", "Ollama Host"} {
		if strings.Contains(rendered, notWant) {
			t.Fatalf("compact AI setup chooser should not immediately show advanced field %q, got:\n%s", notWant, rendered)
		}
	}
}

func TestSettingsPanelAIAdvancedManualShowsRoleSelectorsAndInlineSave(t *testing.T) {
	s := NewSettings(SettingsModePanel, nil)
	s = openSettingsPanelCategoryForTest(t, s, "AI")
	s.aiSetupPreset = aiSetupPresetAdvancedManual
	s.aiProvider = "openai"
	s.embeddingProvider = config.EmbeddingProviderOllama
	s.buildForm()
	s.form.NextGroup()

	roleView := renderSettingsViewForTest(t, s, 120, 40)
	if !strings.Contains(roleView, "Chat Role") || !strings.Contains(roleView, "Embedding Role") {
		t.Fatalf("advanced manual should show role selectors before provider details, got:\n%s", roleView)
	}
	if strings.Contains(roleView, "OpenAI API Key") {
		t.Fatalf("advanced manual should not show provider details before role selectors, got:\n%s", roleView)
	}
	s.form.NextGroup()
	chatView := renderSettingsViewForTest(t, s, 120, 40)
	s.form.NextGroup()
	embeddingView := renderSettingsViewForTest(t, s, 120, 40)
	s.form.NextGroup()
	consentView := renderSettingsViewForTest(t, s, 120, 40)
	// The three permissions and save summary share one scrollable page.
	s = updateSettingsForTest(t, s, huh.NextField())
	backgroundView := renderSettingsViewForTest(t, s, 120, 40)
	s = updateSettingsForTest(t, s, huh.NextField())
	mcpView := renderSettingsViewForTest(t, s, 120, 40)
	s = updateSettingsForTest(t, s, huh.NextField())
	saveView := renderSettingsViewForTest(t, s, 120, 40)
	rendered := strings.Join([]string{roleView, chatView, embeddingView, consentView, backgroundView, mcpView, saveView}, "\n")

	for _, want := range []string{
		"Chat Role",
		"OpenAI / compatible",
		"Embedding Role",
		"Ollama local",
		"OpenAI API Key",
		"Ollama Host",
		"Save changes",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected advanced manual AI settings to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizard_OllamaDefaultDoesNotAskForCustomValues(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.aiProvider = "ollama-default"
	s.buildForm()
	s.form.NextGroup()
	s.form.NextGroup()

	rendered := renderSettingsViewForTest(t, s, 80, 24)

	if strings.Contains(rendered, "Ollama Host>") || strings.Contains(rendered, "Ollama Model>") {
		t.Fatalf("expected default Ollama path to hide custom fields, got:\n%s", rendered)
	}
}

func TestSettingsWizard_OllamaDefaultWarnsAboutMemoryAndShowsSafeDefaults(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.aiSetupPreset = aiSetupPresetOllamaDefault
	s.aiProvider = aiProviderOllamaDefault
	s.applyAISetupPreset()
	s.buildForm()

	rendered := renderSettingsViewContainingForTest(t, s, 100, 32, "Default chat")
	for _, want := range []string{
		"gemma3:4b",
		"nomic-embed-text-v2-moe",
		"16GB",
		"8GB",
		"slower",
		"downgrade",
		"llama3.x",
		"translation",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected Ollama default guidance to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestSettingsWizard_CustomOllamaShowsCuratedChatAndEmbeddingChoices(t *testing.T) {
	s := NewSettings(SettingsModeWizard, nil)
	s.aiSetupPreset = aiSetupPresetOllamaCustom
	s.aiProvider = aiProviderOllamaCustom
	s.applyAISetupPreset()
	s.buildForm()

	rendered := renderSettingsViewContainingForTest(t, s, 120, 40, "Model recommendations")
	for _, want := range []string{
		"Chat Model",
		"gemma3:4b",
		"qwen3.5:0.8b",
		"llama3.2:1b",
		"llama3.2:3b",
		"translation",
		"Embedding Model",
		"nomic-embed-text-v2-moe",
		"nomic-embed-text",
		"all-minilm",
		"mxbai-embed-large",
		"bge-m3",
		"Custom model name",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected custom Ollama choices to include %q, got:\n%s", want, rendered)
		}
	}
}
