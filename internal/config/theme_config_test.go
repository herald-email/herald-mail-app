package config

import (
	"path/filepath"
	"testing"
)

func TestThemeConfigDefaultsAndRoundTrip(t *testing.T) {
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")

	original := minimalOAuthConfig()
	original.Theme.Name = "herald-light"
	original.Theme.WideEmoji = true
	original.Theme.Overrides = map[string]ThemeOverride{
		"chrome.tab_active": {
			Foreground: "#ffffff",
			Background: "#1a73e8",
			Bold:       true,
		},
		"focus.selection_active": {
			Foreground: "inherit",
			Background: "xterm:25",
		},
	}

	if err := original.Save(path); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if got := loaded.Theme.Name; got != "herald-light" {
		t.Fatalf("Theme.Name = %q, want herald-light", got)
	}
	if !loaded.Theme.WideEmoji {
		t.Fatal("wide emoji preference lost on reload")
	}
	tab := loaded.Theme.Overrides["chrome.tab_active"]
	if tab.Foreground != "#ffffff" || tab.Background != "#1a73e8" || !tab.Bold {
		t.Fatalf("chrome.tab_active override = %#v, want configured colors and bold", tab)
	}
	selection := loaded.Theme.Overrides["focus.selection_active"]
	if selection.Foreground != "inherit" || selection.Background != "xterm:25" {
		t.Fatalf("focus.selection_active override = %#v, want inherited fg and xterm bg", selection)
	}
}

func TestThemeConfigDefaultsToInherited(t *testing.T) {
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	original := minimalOAuthConfig()
	if err := original.Save(path); err != nil {
		t.Fatalf("Save() failed: %v", err)
	}

	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() failed: %v", err)
	}

	if got := loaded.Theme.Name; got != "inherited" {
		t.Fatalf("default Theme.Name = %q, want inherited", got)
	}
	if loaded.Theme.Overrides == nil {
		t.Fatalf("default Theme.Overrides should be an empty map for settings edits")
	}
}

func TestImageStyleRoundTripAndValidation(t *testing.T) {
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	cfg := minimalOAuthConfig()
	cfg.Theme.Name = "amber-crt"
	cfg.Theme.ImageStyle = "original"
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got.Theme.ImageStyle != "original" {
		t.Fatal("lost image style")
	}
	cfg.Theme.ImageStyle = "bad"
	if err := cfg.validate(); err == nil {
		t.Fatal("accepted invalid image style")
	}
}

func TestGloomImageStyleConfigRoundTrip(t *testing.T) {
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	cfg := minimalOAuthConfig()
	cfg.Theme.ImageStyle = "gloom-crt"
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Theme.ImageStyle != "gloom-crt" {
		t.Fatal("lost gloom preference", err)
	}
}

func TestAnalogStyleConfigRoundTrip(t *testing.T) {
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for _, name := range []string{"old-color-tv", "worn-vhs", "haunted-broadcast"} {
		cfg := minimalOAuthConfig()
		cfg.Theme.ImageStyle = name
		path := filepath.Join(t.TempDir(), "config.yaml")
		if err := cfg.Save(path); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.Theme.ImageStyle != name {
			t.Fatal("lost style", name, err)
		}
	}
}

func TestMailSymbolsDefaultAndFalseRoundTrip(t *testing.T) {
	if !(ThemeConfig{}).SymbolsEnabled() {
		t.Fatal("symbols should default on")
	}
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	cfg := minimalOAuthConfig()
	disabled := false
	cfg.Theme.Symbols = &disabled
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if loaded.Theme.SymbolsEnabled() {
		t.Fatal("explicit false lost on YAML round trip")
	}
}
