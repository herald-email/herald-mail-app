package cli

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/app"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/mcpserver"
	"github.com/herald-email/herald-mail-app/internal/sshserver"
)

const legacyProfile = `credentials:
  username: upgrade@example.test
  password: fixture-only-credential
server:
  host: 127.0.0.1
  port: 1143
smtp:
  host: 127.0.0.1
  port: 1025
cache:
  database_path: ":memory:"
keyboard:
  profile: vim
`

func legacyCLIProfile(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	file := filepath.Join(dir, "conf.yaml")
	if err := os.WriteFile(file, []byte(legacyProfile), 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func requireUnchangedLegacyProfile(t *testing.T, file string) {
	t.Helper()
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != legacyProfile {
		t.Error("legacy profile changed before explicit migration or real launch")
	}
	entries, err := os.ReadDir(filepath.Dir(file))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("read-only action created %d extra entries", len(entries)-1)
	}
}

func TestMigrationCommandRoutingAndHelp(t *testing.T) {
	args := []string{"herald", "migrate", "--dry-run", "-config", "old.yaml"}
	cmd, rest := rootCommandFromArgs(args)
	if cmd != rootCommandMigrate || !slices.Equal(rest, args[2:]) {
		t.Error("migration arguments fell through to TUI")
	}
	var buf bytes.Buffer
	printRootHelp(&buf, "herald", flag.NewFlagSet("herald", flag.ContinueOnError))
	if !strings.Contains(buf.String(), "herald migrate") {
		t.Error("migration missing from root help")
	}
}

func TestDemoPreferencesLeaveLegacyProfileUntouched(t *testing.T) {
	file := legacyCLIProfile(t)
	var cfg config.Config
	if applyDemoConfigOverrides(&cfg, file) != file || cfg.Keyboard.Profile != "vim" || cfg.Credentials.Password != "" {
		t.Fatal("demo should load preferences only")
	}
	requireUnchangedLegacyProfile(t, file)
}

func TestDaemonClientLeavesLegacyProfileUntouched(t *testing.T) {
	file := legacyCLIProfile(t)
	for _, command := range []string{"status", "stop", "sync"} {
		_, client, _, _ := daemonClient(command, []string{"-config", file})
		client.CloseIdleConnections()
		requireUnchangedLegacyProfile(t, file)
	}
}

// Refuse MCP consent and deliberately provide a regular file as the SSH key
// directory. Both launches must migrate before returning these local errors,
// without opening a network service or touching a live mailbox.
func TestServerLaunchMigratesBeforeStartup(t *testing.T) {
	for _, service := range []string{"mcp", "ssh"} {
		t.Run(service, func(t *testing.T) {
			file := legacyCLIProfile(t)
			t.Setenv("HERALD_LOG_DIR", t.TempDir())
			args := []string{"-config", file}
			if service == "mcp" {
				err := mcpserver.Run("herald mcp", args)
				if err == nil || !strings.Contains(err.Error(), "consent") {
					t.Fatalf("expected MCP consent refusal, got %v", err)
				}
			} else {
				args = append(args, "-host-key", filepath.Join(file, "host_ed25519"))
				err := sshserver.Run("herald ssh", args)
				if err == nil || !strings.Contains(err.Error(), "host key directory") {
					t.Fatalf("expected SSH key directory error, got %v", err)
				}
			}
			if _, err := os.Stat(filepath.Join(file+".migration", "state.json")); err != nil {
				t.Error("server startup skipped protected migration")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte("fixture-only-credential")) {
				t.Error("left credentials inline")
			}
			// An early return must release the profile lease.
			invokeMigrationCLI(t, 0, "--rollback", "-config", file)
		})
	}
}

func invokeMigrationCLI(t *testing.T, code int, args ...string) string {
	t.Helper()
	var out, errs bytes.Buffer
	got := runMigrate(args, &out, &errs)
	if strings.Contains(out.String()+errs.String(), "fixture-only-credential") {
		t.Fatal("CLI exposed credential material")
	}
	if got != code {
		t.Fatalf("exit code = %d, want %d (stdout %q stderr %q)", got, code, out.String(), errs.String())
	}
	if code != 0 {
		if errs.Len() == 0 || out.Len() != 0 {
			t.Error("failure must only print to stderr")
		}
	} else if out.Len() == 0 || errs.Len() != 0 {
		t.Error("successful operation must only print to stdout")
	}
	return out.String()
}

func TestMigrationCLIFlags(t *testing.T) {
	file := legacyCLIProfile(t)
	args := []string{"-config", file}
	help := invokeMigrationCLI(t, 0, "--help")
	for _, mode := range []string{"--check", "--dry-run", "--rollback"} {
		if !strings.Contains(help, mode) {
			t.Errorf("missing %s in help", mode)
		}
	}
	for _, flags := range [][]string{
		{"--check", "--rollback"}, {"--dry-run", "--rollback"}, {"--check", "--dry-run"},
		{"--rollback=false"}, {"--check=false"}, {"--dry-run=false"}, {"--unknown=fixture-only-credential"},
		{"--config", ""}, {"--config", "--dry-run"}, {"unexpected"},
	} {
		invokeMigrationCLI(t, 2, append(args, flags...)...)
	}
	for _, mode := range []string{"--check", "--dry-run"} {
		text := invokeMigrationCLI(t, 0, mode, "--config", "~/conf.yaml")
		if !strings.Contains(strings.ToLower(text), "migrat") {
			t.Error("missing migration summary")
		}
	}
	requireUnchangedLegacyProfile(t, file)
}

func TestMigrationCLIInvalidProfileDoesNotExposeFields(t *testing.T) {
	file := legacyCLIProfile(t)
	if err := os.WriteFile(file, []byte("server:\n  port: fixture-only-credential\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"--check", "--dry-run"} {
		invokeMigrationCLI(t, 1, mode, "-config", file)
	}
}

func TestMigrationCLIApplyAndRollback(t *testing.T) {
	file := legacyCLIProfile(t)
	invokeMigrationCLI(t, 0, "-config", file)
	data, err := os.ReadFile(file)
	if err != nil || bytes.Contains(data, []byte("fixture-only-credential")) {
		t.Fatal("failed to protect credential")
	}
	invokeMigrationCLI(t, 0, "-config", file)
	invokeMigrationCLI(t, 0, "--rollback", "-config", file)
	before, err := os.ReadFile(file)
	if err != nil || string(before) != legacyProfile {
		t.Fatal("rollback did not restore original profile")
	}
	invokeMigrationCLI(t, 0, "-config", file)
}

func TestDemoSettingsSaveDoesNotOverwriteProfile(t *testing.T) {
	for _, mode := range []string{"demo", "multi", "default"} {
		t.Run(mode, func(t *testing.T) {
			file := legacyCLIProfile(t)
			t.Chdir(filepath.Dir(file))
			source := file
			if mode == "default" {
				source = "~/.herald/conf.yaml"
			}
			model := newDemoModel(source, mode == "multi", false)
			next := &config.Config{}
			next.AI.Provider = "disabled"
			next.Theme.Name = "herald-light"
			model.Update(app.SettingsSavedMsg{Config: next})
			requireUnchangedLegacyProfile(t, file)
		})
	}
}
