package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func settingsFixture(t *testing.T, provider string) string {
	t.Helper()
	cfg := &config.Config{}
	cfg.Credentials.Username, cfg.Credentials.Password = "test@example.test", "secret-password"
	cfg.Server.Host, cfg.Server.Port = "imap.example.test", 993
	cfg.AI.Provider = provider
	cfg.OpenAI.APIKey = "secret-key"
	cfg.OpenAI.BaseURL = "https://api.example.test/secret-path"
	cfg.Sync.PollIntervalMinutes = 5
	path := filepath.Join(t.TempDir(), "test.yaml")
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	return path
}

func answerSettings(t *testing.T, answers string, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := runSettings(args, strings.NewReader(answers), &out); err != nil {
		t.Fatalf("settings: %v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "secret-") {
		t.Fatal("CLI revealed a credential or private URL component")
	}
	return out.String()
}

func TestSettingsMCPOnly(t *testing.T) {
	path := settingsFixture(t, "disabled")
	out := answerSettings(t, "bad\nyes\nyes\n", "mcp", "-config", path)
	for _, want := range []string{"test@example.test", "MCP", "clients", "Review", "Save", "Saved"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.CheckSharing("mcp") != nil || cfg.CheckSharing("ai") == nil || cfg.AI.Provider != "disabled" {
		t.Fatalf("expected MCP alone enabled: %v", err)
	}
	answerSettings(t, "n\ny\n", "-config", path, "mcp")
	if cfg.CheckSharing("mcp") == nil {
		t.Fatal("running client missed revocation")
	}
}

func TestSettingsPreferencesAndGrants(t *testing.T) {
	path := settingsFixture(t, "openai")
	out := answerSettings(t, "yes\nyes\nno\n-1\n10\ny\nbogus\npreserve_all\nvim\nyes\n", "-config", path)
	for _, want := range []string{"api.example.test", "Review", "10", "preserve_all", "vim"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q in %s", want, out)
		}
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.CheckSharing("ai") != nil || cfg.CheckSharing("background") != nil || cfg.CheckSharing("mcp") == nil {
		t.Fatalf("wrong permissions: %v", err)
	}
	if cfg.Sync.PollIntervalMinutes != 10 || cfg.Sync.Interval != 600 || !cfg.Sync.IDLEEnabled || !cfg.Sync.Idle || cfg.Cache.StoragePolicy != "preserve_all" || cfg.Keyboard.Profile != "vim" {
		t.Fatal("wrong preferences")
	}
	answerSettings(t, "yes\nyes\n", "mcp", "-config", path)
	if cfg.CheckSharing("ai") != nil || cfg.CheckSharing("background") != nil {
		t.Fatal("MCP grant overwrote unrelated grants")
	}
	answerSettings(t, "no\nkeep\nkeep\n\n\n\n\ny\n", "-config", path)
	if cfg.CheckSharing("ai") == nil || cfg.CheckSharing("background") == nil {
		t.Fatal("revoking AI must also revoke background sharing")
	}
}

func TestSettingsKeepDoesNotRenewStaleConsent(t *testing.T) {
	path := settingsFixture(t, "openai")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.GrantSharing(true, true, true)
	cfg.Credentials.Username = "changed@example.test"
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	answerSettings(t, "keep\nkeep\nkeep\n0\nyes\n\n\nyes\n", "-config", path)
	after, err := config.Load(path)
	if err != nil || after.CheckSharing("ai") == nil || after.CheckSharing("background") == nil || after.CheckSharing("mcp") == nil || !after.Sync.IDLEEnabled {
		t.Fatalf("expected only sync changes: %v", err)
	}
}

func TestSettingsKeepPreservesEffectiveSyncValues(t *testing.T) {
	path := settingsFixture(t, "disabled")
	cfg, err := config.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sync.Interval, cfg.Sync.Idle = 90, true
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	out := answerSettings(t, "\n\n\n\n\n\nvim\nyes\n", "-config", path)
	if !strings.Contains(out, "90s") || !strings.Contains(out, "IMAP IDLE (currently yes") {
		t.Fatalf("missing actual sync settings: %s", out)
	}
	after, err := config.Load(path)
	if err != nil || after.Sync != cfg.Sync || after.Keyboard.Profile != "vim" {
		t.Fatalf("expected only keyboard change: %v", err)
	}
	answerSettings(t, "\n\n\n0\nn\n\n\nyes\n", "-config", path)
	after, err = config.Load(path)
	if err != nil || after.Sync.Interval != 60 || after.Sync.PollIntervalMinutes != 0 || after.Sync.Idle || after.Sync.IDLEEnabled {
		t.Fatalf("expected default fallback polling and no IDLE: %v", err)
	}
}

func TestSettingsNoWriteWithoutConfirmation(t *testing.T) {
	path := settingsFixture(t, "disabled")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, input := range []string{"\n", "cancel\n", "yes\n", "yes\nno\n", "yes\n\n", "yes\ncancel\n"} {
		answerSettings(t, input, "mcp", "-config", path)
		if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
			t.Fatalf("wrote settings for input %q: %v", input, err)
		}
	}
}

func TestSettingsHelpAndInvalidArgs(t *testing.T) {
	out := answerSettings(t, "", "mcp", "--help")
	if !strings.Contains(out, "herald settings") || !strings.Contains(out, "-config") {
		t.Fatal(out)
	}
	if err := runSettings([]string{"unknown"}, strings.NewReader(""), &bytes.Buffer{}); err == nil {
		t.Fatal("accepted unknown section")
	}
}

func TestSettingsDisabledAIRequiresSetup(t *testing.T) {
	path := settingsFixture(t, "disabled")
	out := answerSettings(t, "yes\nkeep\nyes\nkeep\nyes\n\n\n\n\nyes\n", "-config", path)
	if strings.Count(out, "Invalid choice") != 2 {
		t.Fatalf("AI sharing must be unavailable while AI is disabled: %s", out)
	}
	cfg, err := config.Load(path)
	if err != nil || cfg.AI.Provider != "disabled" || cfg.Sharing.AI != "" || cfg.Sharing.Background != "" || cfg.CheckSharing("mcp") != nil {
		t.Fatalf("unexpected permissions: %v", err)
	}
}

type settingsInput func([]byte) (int, error)

func (f settingsInput) Read(b []byte) (int, error) { return f(b) }

func TestSettingsRejectsConcurrentEdit(t *testing.T) {
	path := settingsFixture(t, "disabled")
	replacement := []byte("# externally updated\n")
	in := settingsInput(func(b []byte) (int, error) {
		if err := os.WriteFile(path, replacement, 0600); err != nil {
			t.Fatal(err)
		}
		return copy(b, "yes\nyes\n"), nil
	})
	err := runSettings([]string{"mcp", "-config", path}, in, &bytes.Buffer{})
	if err == nil || !strings.Contains(err.Error(), "changed during review") {
		t.Fatalf("expected concurrent edit error, got %v", err)
	}
	if after, err := os.ReadFile(path); err != nil || !bytes.Equal(after, replacement) {
		t.Fatalf("overwrote another edit: %v", err)
	}
}
