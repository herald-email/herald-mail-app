package cli

import (
	"bytes"
	"context"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/accountcheck"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
	"github.com/herald-email/herald-mail-app/internal/app"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestConfigNeedsOnboarding_MissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")

	needs, err := configNeedsOnboarding(path)
	if err != nil {
		t.Fatalf("configNeedsOnboarding returned error: %v", err)
	}
	if !needs {
		t.Fatalf("expected missing config to require onboarding")
	}
}

func TestConfigNeedsOnboarding_EmptyOrWhitespaceFile(t *testing.T) {
	cases := map[string]string{
		"empty":      "",
		"whitespace": "   \n\t",
	}
	for name, contents := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "empty.yaml")
			if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
				t.Fatalf("write temp config: %v", err)
			}

			needs, err := configNeedsOnboarding(path)
			if err != nil {
				t.Fatalf("configNeedsOnboarding returned error: %v", err)
			}
			if !needs {
				t.Fatalf("expected empty or whitespace-only config to require onboarding")
			}
		})
	}
}

func TestConfigNeedsOnboarding_NonEmptyFileDoesNotTriggerOnboarding(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("credentials:\n"), 0o600); err != nil {
		t.Fatalf("write temp config: %v", err)
	}

	needs, err := configNeedsOnboarding(path)
	if err != nil {
		t.Fatalf("configNeedsOnboarding returned error: %v", err)
	}
	if needs {
		t.Fatalf("expected non-empty config file to skip onboarding and fail later via normal validation")
	}
}

func TestWizardValidationFailureDoesNotSaveConfig(t *testing.T) {
	oldValidate := validateWizardAccountConfig
	validateWizardAccountConfig = func(context.Context, *config.Config, string) accountcheck.Result {
		return accountcheck.Result{
			IMAP: accountcheck.Check{Surface: "IMAP", Err: errors.New("imap refused")},
			SMTP: accountcheck.Check{Surface: "SMTP"},
		}
	}
	defer func() { validateWizardAccountConfig = oldValidate }()

	configPath := filepath.Join(t.TempDir(), "conf.yaml")
	cfg := &config.Config{}
	cfg.Credentials.Username = "new@example.test"
	model := wizardModel{settings: newWizardAccountSettings(nil, configPath, false), configPath: configPath}

	updatedModel, cmd := model.Update(app.SettingsSavedMsg{Config: cfg, ValidateAccount: true})
	updated := updatedModel.(wizardModel)
	if cmd == nil {
		t.Fatal("expected validation command")
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("config should not be written before validation, stat err=%v", err)
	}

	msg := cmd().(wizardAccountValidationMsg)
	updatedModel, _ = updated.Update(msg)
	updated = updatedModel.(wizardModel)
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("failed validation saved config, stat err=%v", err)
	}
	if !strings.Contains(updated.validationMessage, "Settings were not saved") {
		t.Fatalf("expected not-saved message, got %q", updated.validationMessage)
	}
}

func TestWizardAccountValidationSuccessContinuesToPreferencesWithoutSaving(t *testing.T) {
	oldValidate := validateWizardAccountConfig
	validateWizardAccountConfig = func(context.Context, *config.Config, string) accountcheck.Result {
		return accountcheck.Result{
			IMAP: accountcheck.Check{Surface: "IMAP"},
			SMTP: accountcheck.Check{Surface: "SMTP"},
		}
	}
	defer func() { validateWizardAccountConfig = oldValidate }()

	configPath := filepath.Join(t.TempDir(), "conf.yaml")
	cfg := &config.Config{}
	cfg.Credentials.Username = "new@example.test"
	cfg.Credentials.Password = "secret"
	cfg.Server.Host = "imap.example.test"
	cfg.Server.Port = 993
	model := wizardModel{settings: newWizardAccountSettings(nil, configPath, false), configPath: configPath}

	updatedModel, cmd := model.Update(app.SettingsSavedMsg{Config: cfg, ValidateAccount: true})
	updated := updatedModel.(wizardModel)
	msg := cmd().(wizardAccountValidationMsg)
	updatedModel, nextCmd := updated.Update(msg)
	updated = updatedModel.(wizardModel)
	if nextCmd == nil {
		t.Fatal("expected preferences form init command")
	}
	if updated.step != wizardStepPreferences {
		t.Fatalf("step = %v, want preferences", updated.step)
	}
	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("account validation should not save before preferences, stat err=%v", err)
	}
}

func TestWizardPreferencesSavePersistsValidatedConfig(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "conf.yaml")
	cfg := &config.Config{}
	cfg.Credentials.Username = "new@example.test"
	cfg.Credentials.Password = "secret"
	cfg.Server.Host = "imap.example.test"
	cfg.Server.Port = 993
	cfg.SMTP.Host = "smtp.example.test"
	cfg.SMTP.Port = 587
	model := wizardModel{
		settings:   newWizardPreferencesSettings(cfg, configPath, false),
		configPath: configPath,
		step:       wizardStepPreferences,
	}

	_, quitCmd := model.Update(app.SettingsSavedMsg{Config: cfg, ValidateAccount: false})
	if quitCmd == nil {
		t.Fatal("expected wizard to quit after saving preferences")
	}
	if _, err := config.Load(configPath); err != nil {
		t.Fatalf("validated config was not saved: %v", err)
	}
}

func TestWizardPreferencesOllamaValidationFailureDoesNotSaveConfig(t *testing.T) {
	oldValidate := validateWizardOllamaModels
	validateWizardOllamaModels = func(context.Context, *config.Config) aicheck.Result {
		return aicheck.Result{
			Host: "http://ollama.test",
			Missing: []aicheck.MissingModel{
				{Role: "chat/classification", Name: "missing-chat"},
			},
		}
	}
	defer func() { validateWizardOllamaModels = oldValidate }()

	configPath := filepath.Join(t.TempDir(), "conf.yaml")
	cfg := &config.Config{}
	cfg.AI.Provider = "ollama"
	cfg.Ollama.Host = "http://ollama.test"
	cfg.Ollama.Model = "missing-chat"
	cfg.Ollama.EmbeddingModel = "nomic-embed-text"
	model := wizardModel{
		settings:   newWizardPreferencesSettings(cfg, configPath, false),
		configPath: configPath,
		step:       wizardStepPreferences,
	}

	updatedModel, cmd := model.Update(app.SettingsSavedMsg{Config: cfg, ValidateOllamaModels: true})
	updated := updatedModel.(wizardModel)
	if cmd == nil {
		t.Fatal("expected Ollama validation command")
	}
	msg := cmd().(wizardOllamaValidationMsg)
	updatedModel, _ = updated.Update(msg)
	updated = updatedModel.(wizardModel)

	if _, err := os.Stat(configPath); !os.IsNotExist(err) {
		t.Fatalf("failed Ollama validation saved config, stat err=%v", err)
	}
	if updated.step != wizardStepPreferences {
		t.Fatalf("step = %v, want preferences", updated.step)
	}
	for _, want := range []string{"AI setup failed", "ollama pull missing-chat", "Settings were not saved"} {
		if !strings.Contains(updated.validationMessage, want) {
			t.Fatalf("expected validation message to include %q, got %q", want, updated.validationMessage)
		}
	}
	rendered := ansi.Strip(updated.View().Content)
	if !strings.Contains(rendered, "AI setup failed") {
		t.Fatalf("expected AI failure view title, got:\n%s", rendered)
	}
}

func TestWizardOAuthFailureReturnsToPopulatedSetup(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "conf.yaml")
	cfg := &config.Config{}
	cfg.Vendor = "gmail"
	cfg.Gmail.Email = "typo@gmial.com"
	cfg.Gmail.RefreshToken = "pending-refresh"
	settings := newWizardAccountSettings(cfg, configPath, false)
	model := wizardModel{
		settings:      settings,
		configPath:    configPath,
		pendingConfig: cfg,
	}

	updatedModel, _ := model.Update(app.OAuthErrorMsg{
		Err:         errors.New("authorization denied"),
		UserMessage: "Google authorization failed. Check the email address and try again.",
	})
	updated := updatedModel.(wizardModel)
	if updated.state != wizardStateSettings {
		t.Fatalf("state = %v, want settings", updated.state)
	}
	if !strings.Contains(updated.validationMessage, "Check the email address") {
		t.Fatalf("validationMessage = %q, want recovery hint", updated.validationMessage)
	}

	updatedModel, cmd := updated.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	updated = updatedModel.(wizardModel)
	if cmd == nil {
		t.Fatal("expected setup form init command")
	}
	rendered := ansi.Strip(updated.View().Content)
	for _, want := range []string{"Google account", "typo@gmial.com", "Include Google Calendar"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected recovered setup to include %q, got:\n%s", want, rendered)
		}
	}
}

func TestRenderWizardStatusUsesSetupChrome(t *testing.T) {
	rendered := ansi.Strip(renderWizardStatus(100, 32,
		"Account setup failed",
		"SMTP: connection timed out Settings were not saved to /tmp/herald-first-run-test.yaml.",
		"Enter: return to setup  Esc/q: quit without saving",
	))
	for _, want := range []string{
		"Herald Setup",
		"Account setup failed",
		"SMTP: connection timed out",
		"Enter: return to setup",
		"╭",
		"╰",
	} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected wizard status to include %q, got:\n%s", want, rendered)
		}
	}
	if strings.HasPrefix(rendered, "\n\nAccount setup failed") {
		t.Fatalf("wizard status rendered as unboxed terminal text:\n%s", rendered)
	}
}

func TestRenderWizardStatusUsesMinimumSizeGuard(t *testing.T) {
	rendered := ansi.Strip(renderWizardStatus(50, 15,
		"Account setup failed",
		"SMTP: connection timed out.",
		"Enter: return to setup",
	))
	if !strings.Contains(rendered, "Terminal too narrow") {
		t.Fatalf("expected wizard status minimum-size guard, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "Account setup failed") {
		t.Fatalf("minimum-size guard should replace clipped status content, got:\n%s", rendered)
	}
}

func TestEnsurePrivateConfigDir_TightensExistingDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix-style permission bits are not reliable on Windows")
	}

	dir := filepath.Join(t.TempDir(), ".herald")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatalf("mkdir loose config dir: %v", err)
	}

	if err := ensurePrivateConfigDir(dir); err != nil {
		t.Fatalf("ensurePrivateConfigDir() returned error: %v", err)
	}

	info, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat config dir: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o700 {
		t.Fatalf("expected config dir permissions 0700, got %04o", perm)
	}
}

func TestParseImageProtocolFlagAcceptsSupportedModes(t *testing.T) {
	for _, value := range []string{"auto", "iterm2", "kitty", "links", "placeholder", "off"} {
		mode, err := parseImageProtocolFlag(value)
		if err != nil {
			t.Fatalf("parseImageProtocolFlag(%q) unexpected error: %v", value, err)
		}
		if string(mode) != value {
			t.Fatalf("parseImageProtocolFlag(%q) = %q", value, mode)
		}
	}
}

func TestParseImageProtocolFlagRejectsInvalidMode(t *testing.T) {
	if _, err := parseImageProtocolFlag("sixel"); err == nil {
		t.Fatal("parseImageProtocolFlag(\"sixel\") returned nil error, want invalid mode error")
	}
}

func TestParseImageProtocolFlagReturnsAppMode(t *testing.T) {
	mode, err := parseImageProtocolFlag("kitty")
	if err != nil {
		t.Fatalf("parseImageProtocolFlag(\"kitty\"): %v", err)
	}
	if mode != app.PreviewImageModeKitty {
		t.Fatalf("mode = %q, want %q", mode, app.PreviewImageModeKitty)
	}
}

func TestRootCommandFromArgsRoutesSubcommands(t *testing.T) {
	tests := []struct {
		name     string
		args     []string
		want     rootCommand
		wantArgs []string
	}{
		{
			name:     "default tui",
			args:     []string{"herald"},
			want:     rootCommandTUI,
			wantArgs: nil,
		},
		{
			name:     "settings",
			args:     []string{"herald", "settings", "mcp", "-config", "test.yaml"},
			want:     rootCommandSettings,
			wantArgs: []string{"mcp", "-config", "test.yaml"},
		},
		{
			name:     "mcp",
			args:     []string{"herald", "mcp", "--demo"},
			want:     rootCommandMCP,
			wantArgs: []string{"--demo"},
		},
		{
			name:     "ssh",
			args:     []string{"herald", "ssh", "-addr", ":2223"},
			want:     rootCommandSSH,
			wantArgs: []string{"-addr", ":2223"},
		},
		{
			name:     "serve unchanged",
			args:     []string{"herald", "serve", "-config", "test.yaml"},
			want:     rootCommandServe,
			wantArgs: []string{"-config", "test.yaml"},
		},
		{
			name:     "unknown remains tui argument",
			args:     []string{"herald", "mailbox"},
			want:     rootCommandTUI,
			wantArgs: []string{"mailbox"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, gotArgs := rootCommandFromArgs(tt.args)
			if got != tt.want {
				t.Fatalf("rootCommandFromArgs(%v) command = %v, want %v", tt.args, got, tt.want)
			}
			if !slices.Equal(gotArgs, tt.wantArgs) {
				t.Fatalf("rootCommandFromArgs(%v) args = %v, want %v", tt.args, gotArgs, tt.wantArgs)
			}
		})
	}
}

func TestRootHelpTextAdvertisesMCPAndSSHSubcommands(t *testing.T) {
	fs := flag.NewFlagSet("herald", flag.ContinueOnError)
	fs.Bool("debug", false, "Enable debug logging")
	fs.Bool("version", false, "Show version information")

	var buf bytes.Buffer
	printRootHelp(&buf, "herald", fs)
	help := buf.String()

	for _, want := range []string{
		"herald settings",
		"herald settings mcp",
		"herald mcp",
		"herald ssh",
		"herald-mcp-server",
		"herald-ssh-server",
	} {
		if !strings.Contains(help, want) {
			t.Fatalf("root help missing %q:\n%s", want, help)
		}
	}
}

func TestEnsurePrivateConfigDirNeverChangesLinkTarget(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "other")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(target, 0755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(parent, ".herald")
	if err := os.Symlink("other", path); err != nil {
		t.Fatal(err)
	}
	if err := ensurePrivateConfigDir(path); err == nil {
		t.Error("accepted symlinked private directory")
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0755 {
		t.Fatal("changed permissions on link target")
	}
}

func TestConfigNeedsOnboardingRejectsProfileLinks(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "profile.yaml")
	if err := os.Symlink("other.yaml", link); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"dangling", "empty", "nonempty"} {
		if state != "dangling" {
			var data []byte
			if state == "nonempty" {
				data = []byte("vendor: imap")
			}
			if err := os.WriteFile(filepath.Join(dir, "other.yaml"), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		if needs, err := configNeedsOnboarding(link); err == nil || needs {
			t.Errorf("accepted %s profile link", state)
		}
	}
}
