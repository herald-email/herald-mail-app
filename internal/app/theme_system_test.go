package app

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestThemeByNameBuiltInsAndAliases(t *testing.T) {
	tests := map[string]string{
		"":             "inherited",
		"inherited":    "inherited",
		"adaptive":     "inherited",
		"herald-dark":  "herald-dark",
		"legacy-dark":  "herald-dark",
		"legacy_dark":  "herald-dark",
		"herald-light": "herald-light",
	}
	for input, want := range tests {
		if got := ThemeByName(input).Name; got != want {
			t.Fatalf("ThemeByName(%q).Name = %q, want %q", input, got, want)
		}
	}
}

func TestSelectedBuiltInThemesResolveByName(t *testing.T) {
	for _, name := range []string{
		"red-black",
		"crimson",
		"ember",
		"ruby-noir",
		"garnet-console",
		"jade-signal",
		"viridian-glass",
		"forest-crt",
		"pine-mail",
		"amber-furnace",
		"copper-ash",
		"magma-core",
		"peacock-ink",
		"ultramarine-desk",
		"amethyst-night",
		"graphite-rose",
		"olive-circuit",
		"arctic-signal",
		"sepia-debug",
		"ayu-courier",
		"cobalt-dispatch",
		"kanagawa-post",
		"rose-pine-desk",
		"solar-paper",
		"tokyo-dusk",
		"iceberg-queue",
		"panda-packet",
		"sonokai-signal",
		"zenbones-light",
		"tomorrow-desk",
	} {
		t.Run(name, func(t *testing.T) {
			theme := ThemeByName(name)
			if theme.Name != name {
				t.Fatalf("ThemeByName(%q).Name = %q, want %q", name, theme.Name, name)
			}
			if theme.Text.Primary.Foreground == nil {
				t.Fatalf("%s primary text should own a readable foreground", name)
			}
			if theme.Text.Primary.Background == nil {
				t.Fatalf("%s primary text should own a full-screen background", name)
			}
			if theme.Chrome.StatusBar.Background == nil {
				t.Fatalf("%s status bar should own a readable background", name)
			}
			if theme.Focus.SelectionActive.Background == nil || theme.Focus.SelectionActive.Foreground == nil {
				t.Fatalf("%s active selection should use explicit foreground/background", name)
			}
		})
	}
}

func TestResolveLaunchThemeAcceptsThemeFilePath(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "launch-theme.yaml")
	if err := os.WriteFile(path, []byte(`
version: 1
name: launch-theme
inherits: herald-dark
roles:
  chrome.status_bar:
    bg: "#112233"
  focus.panel_border_focused:
    fg: "#44cc88"
`), 0o600); err != nil {
		t.Fatal(err)
	}

	theme, err := ResolveLaunchTheme(path, t.TempDir())
	if err != nil {
		t.Fatalf("ResolveLaunchTheme(file) returned error: %v", err)
	}
	if theme.Name != "launch-theme" {
		t.Fatalf("theme name = %q, want launch-theme", theme.Name)
	}
	if !reflect.DeepEqual(theme.Chrome.StatusBar.Background, lipgloss.Color("#112233")) {
		t.Fatalf("status bar bg = %#v, want #112233", theme.Chrome.StatusBar.Background)
	}
	if !reflect.DeepEqual(theme.Focus.PanelBorderFocused.Foreground, lipgloss.Color("#44cc88")) {
		t.Fatalf("focused border fg = %#v, want #44cc88", theme.Focus.PanelBorderFocused.Foreground)
	}
}

func TestDocsJadeSignalBaselineThemeIsInstallable(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "public", "examples", "themes", "jade-signal-baseline.yaml")

	doc, err := LoadThemeFromFile(path)
	if err != nil {
		t.Fatalf("LoadThemeFromFile(%s) returned error: %v", path, err)
	}
	if doc.Name != "my-jade-signal" {
		t.Fatalf("theme name = %q, want my-jade-signal", doc.Name)
	}
	if isBuiltInThemeName(doc.Name) {
		t.Fatalf("sample theme slug %q must not be reserved", doc.Name)
	}
}

func TestSelectedBuiltInThemeRenderScreenPadsBackground(t *testing.T) {
	theme := ThemeByName("solar-paper")

	rendered := theme.RenderScreen("x", 5, 3)
	lines := strings.Split(rendered, "\n")
	if len(lines) != 3 {
		t.Fatalf("rendered lines = %d, want 3: %q", len(lines), rendered)
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got != 5 {
			t.Fatalf("line %d width = %d, want 5: %q", i, got, line)
		}
	}
	if !strings.Contains(rendered, "\x1b[") {
		t.Fatalf("rendered screen should include ANSI styling for theme background: %q", rendered)
	}
}

func TestSelectedBuiltInThemeRenderScreenReappliesBackgroundAfterReset(t *testing.T) {
	theme := ThemeByName("solar-paper")
	prefix, _ := theme.screenStyleSequences()

	rendered := theme.RenderScreen("\x1b[48;5;32mhot\x1b[49m tail", 10, 1)
	resetIndex := strings.Index(rendered, "\x1b[49m")
	if resetIndex < 0 {
		t.Fatalf("rendered screen should preserve the inner background reset: %q", rendered)
	}
	afterReset := rendered[resetIndex+len("\x1b[49m"):]
	if !strings.HasPrefix(afterReset, prefix) {
		t.Fatalf("screen style was not reapplied after background reset; after reset = %q, prefix = %q", afterReset, prefix)
	}
}

func TestSelectedBuiltInThemeRenderScreenLeavesNativeImageOverlayTailsAtomic(t *testing.T) {
	theme := ThemeByName("solar-paper")
	tests := map[string]string{
		"iterm2":      "\x1b7\x1b[4;1H\x1b]1337;File=inline=1;width=12;height=2:payload\a\x1b8",
		"kitty":       "\x1b7\x1b[5;1H\x1b_Ga=T,f=100,t=d,q=2,c=10,r=4;payload\x1b\\\x1b8",
		"kitty-clear": "\x1b_Ga=d,d=A,q=2\x1b\\\x1b7\x1b[5;1H\x1b_Ga=T,f=100,t=d,q=2,c=10,r=4;payload\x1b\\\x1b8",
	}

	for name, tail := range tests {
		t.Run(name, func(t *testing.T) {
			rendered := theme.RenderScreen("body\n"+tail, 12, 2)
			lines := strings.Split(rendered, "\n")
			if len(lines) != 2 {
				t.Fatalf("rendered lines = %d, want 2: %q", len(lines), rendered)
			}
			if lines[1] != tail {
				t.Fatalf("native image overlay tail was styled, padded, or split:\ngot  %q\nwant %q", lines[1], tail)
			}
		})
	}
}

func TestResolveThemeForConfigAppliesOverrides(t *testing.T) {
	cfg := &config.Config{}
	cfg.Theme.Name = "herald-dark"
	cfg.Theme.Overrides = map[string]config.ThemeOverride{
		"chrome.tab_active": {
			Foreground: "#ffffff",
			Background: "xterm:25",
			Bold:       true,
		},
	}

	theme, warning := ResolveThemeForConfig(cfg, t.TempDir())
	if warning != "" {
		t.Fatalf("ResolveThemeForConfig warning = %q, want none", warning)
	}
	if theme.Name != "herald-dark" {
		t.Fatalf("resolved theme = %q, want herald-dark", theme.Name)
	}
	if !reflect.DeepEqual(theme.Chrome.TabActive.Foreground, lipgloss.Color("#ffffff")) {
		t.Fatalf("tab active fg = %#v, want #ffffff", theme.Chrome.TabActive.Foreground)
	}
	if !reflect.DeepEqual(theme.Chrome.TabActive.Background, lipgloss.Color("25")) {
		t.Fatalf("tab active bg = %#v, want xterm 25", theme.Chrome.TabActive.Background)
	}
	if !theme.Chrome.TabActive.Bold {
		t.Fatalf("tab active should preserve bold after override")
	}
}

func TestHeraldLightThemeHasExplicitReadableContrast(t *testing.T) {
	theme := ThemeByName("herald-light")

	if theme.Name != "herald-light" {
		t.Fatalf("theme name = %q, want herald-light", theme.Name)
	}
	if theme.Text.Primary.Foreground == nil {
		t.Fatalf("light theme primary text must not inherit terminal foreground")
	}
	if theme.Chrome.StatusBar.Background == nil || theme.Chrome.HintBar.Background == nil {
		t.Fatalf("light theme chrome must own readable status and hint backgrounds")
	}
	if theme.Focus.SelectionActive.Background == nil || theme.Focus.SelectionActive.Reverse {
		t.Fatalf("light theme active selection should use explicit foreground/background, not reverse-video")
	}
}

func TestLoadThemeFromFileValidatesRolesAndColors(t *testing.T) {
	dir := t.TempDir()
	validPath := filepath.Join(dir, "quiet-slate.yaml")
	if err := os.WriteFile(validPath, []byte(`
version: 1
name: quiet-slate
display_name: Quiet Slate
inherits: herald-dark
roles:
  focus.panel_border_focused:
    fg: "#55c2ff"
  chrome.status_bar:
    bg: "ansi:4"
`), 0o600); err != nil {
		t.Fatal(err)
	}

	doc, err := LoadThemeFromFile(validPath)
	if err != nil {
		t.Fatalf("LoadThemeFromFile(valid) failed: %v", err)
	}
	if doc.Name != "quiet-slate" || doc.DisplayName != "Quiet Slate" {
		t.Fatalf("loaded document = %#v, want quiet-slate metadata", doc)
	}

	invalidPath := filepath.Join(dir, "bad.yaml")
	if err := os.WriteFile(invalidPath, []byte(`
version: 1
name: bad
roles:
  nope.not_a_role:
    fg: "#ffffff"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadThemeFromFile(invalidPath); err == nil || !strings.Contains(err.Error(), "unknown theme role") {
		t.Fatalf("LoadThemeFromFile(invalid role) err = %v, want unknown role error", err)
	}

	badColorPath := filepath.Join(dir, "bad-color.yaml")
	if err := os.WriteFile(badColorPath, []byte(`
version: 1
name: bad-color
roles:
  chrome.status_bar:
    fg: "tomato"
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadThemeFromFile(badColorPath); err == nil || !strings.Contains(err.Error(), "invalid color") {
		t.Fatalf("LoadThemeFromFile(invalid color) err = %v, want invalid color error", err)
	}
}

func TestInstallThemeFileCopiesValidatedThemeWithPrivatePermissions(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "quiet-slate-source.yaml")
	if err := os.WriteFile(src, []byte(`
version: 1
name: quiet-slate
inherits: herald-dark
roles:
  focus.panel_border_focused:
    fg: "#55c2ff"
`), 0o644); err != nil {
		t.Fatal(err)
	}
	destDir := filepath.Join(dir, "themes")

	installed, err := InstallThemeFile(src, destDir)
	if err != nil {
		t.Fatalf("InstallThemeFile() failed: %v", err)
	}
	if filepath.Base(installed) != "quiet-slate.yaml" {
		t.Fatalf("installed path = %q, want quiet-slate.yaml", installed)
	}
	info, err := os.Stat(installed)
	if err != nil {
		t.Fatal(err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Fatalf("installed theme permissions = %04o, want 0600", got)
	}
}

func TestModelThemeStateIsPerInstance(t *testing.T) {
	first := makeSizedModel(t, 80, 24)
	second := makeSizedModel(t, 80, 24)

	cfgDark := &config.Config{}
	cfgDark.Theme.Name = "herald-dark"
	cfgLight := &config.Config{}
	cfgLight.Theme.Name = "herald-light"

	first.SetConfig(cfgDark)
	second.SetConfig(cfgLight)

	if first.theme.Name != "herald-dark" {
		t.Fatalf("first model theme = %q, want herald-dark", first.theme.Name)
	}
	if second.theme.Name != "herald-light" {
		t.Fatalf("second model theme = %q, want herald-light", second.theme.Name)
	}
	if first.theme.Name == second.theme.Name {
		t.Fatalf("model theme state should be per instance, both are %q", first.theme.Name)
	}
}

func TestSettingsThemeSelectionPreviewAppliesImmediatelyAndCancelRestores(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	cfg := &config.Config{}
	cfg.Theme.Name = "inherited"
	m.SetConfig(cfg)

	m.showSettings = true
	m.settingsPanel = NewSettings(SettingsModePanel, m.cfg)
	m.settingsPanel.panelSection = settingsPanelSection("theme-selection")
	m.settingsPanel.themeName = "herald-light"
	m.settingsPanel.buildForm()
	m.settingsPanel.setSize(80, 24)

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	updated := updatedModel.(*Model)
	if updated.theme.Name != "herald-light" {
		t.Fatalf("theme preview = %q, want herald-light", updated.theme.Name)
	}

	updatedModel, _ = updated.Update(SettingsCancelledMsg{})
	updated = updatedModel.(*Model)
	if updated.theme.Name != "inherited" {
		t.Fatalf("cancel should restore saved config theme, got %q", updated.theme.Name)
	}
}

func TestSettingsThemeEditorPreviewDoesNotMutateSavedConfigBeforeSave(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	cfg := &config.Config{}
	cfg.Theme.Name = "inherited"
	m.SetConfig(cfg)

	m.showSettings = true
	m.settingsPanel = NewSettings(SettingsModePanel, m.cfg)
	m.settingsPanel.panelSection = settingsPanelSection("theme-editor")
	m.settingsPanel.themeRole = "chrome.tab_active"
	m.settingsPanel.themeFG = "xterm:26"
	m.settingsPanel.storeThemeFieldsForRole(m.settingsPanel.themeRole, m.settingsPanel.themeFG, m.settingsPanel.themeBG)
	m.settingsPanel.buildForm()
	m.settingsPanel.setSize(80, 24)

	updatedModel, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	updated := updatedModel.(*Model)
	if got := updated.cfg.Theme.Overrides["chrome.tab_active"].Foreground; got != "" {
		t.Fatalf("saved config mutated before save, foreground = %q", got)
	}
	if updated.theme.Name != "inherited" {
		t.Fatalf("theme name = %q, want inherited preview with override", updated.theme.Name)
	}
	if got := fmt.Sprint(updated.theme.Chrome.TabActive.ForegroundColor()); got != "26" {
		t.Fatalf("preview foreground = %q, want xterm color 26", got)
	}
}

func TestThemeReplacementIsPrivateAndLeavesOtherFilesAlone(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "source.yaml")
	content := []byte("version: 1\nname: quiet-slate\n# keep my comment\n")
	if err := os.WriteFile(source, content, 0600); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(dir, "quiet-slate.yaml")
	prior := filepath.Join(dir, "previous.yaml")
	if err := os.WriteFile(prior, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(prior, dest); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "source-link.yaml")
	if err := os.Symlink(source, link); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallThemeFile(link, dir); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(prior); err != nil || string(data) != "original" {
		t.Fatal("installation modified the symlink target")
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != string(content) {
		t.Fatal("installation changed source bytes")
	}
	if err := os.Chmod(dest, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveThemeDocument(ThemeDocument{Name: "quiet-slate"}, dir); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(dest); err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatal("replacement lost file privacy")
	}
}
