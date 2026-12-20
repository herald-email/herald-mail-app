package cli

import (
	"bytes"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

func TestStorageCheckRoutingAndHelp(t *testing.T) {
	args := []string{"herald", "storage-check", "-config", "profile.yaml"}
	cmd, rest := rootCommandFromArgs(args)
	if cmd != rootCommandStorageCheck || !slices.Equal(rest, args[2:]) {
		t.Fatal("storage-check must run before ordinary startup")
	}
	var buf bytes.Buffer
	printRootHelp(&buf, "herald", flag.NewFlagSet("herald", flag.ContinueOnError))
	if !strings.Contains(buf.String(), "herald storage-check") {
		t.Fatal("storage-check missing from help")
	}
}

func TestStorageCheckNamedVolumesAreReadOnly(t *testing.T) {
	file := legacyCLIProfile(t)
	home := filepath.Dir(file)
	t.Setenv(storageguard.AcceptRiskEnv, "1")
	t.Setenv("HERALD_LOG_DIR", filepath.Join(home, "audit"))
	t.Setenv("TMPDIR", home)
	profile := `credentials:
  username: example@example.test
  password:
    command: touch "` + filepath.Join(home, "executed") + `"
service_ref: keyring:fake-secret
daemon:
  tcp: true
  token_file: ~/private/bearer
  tls_key: ~/private/key
  tls_cert: ~/private/cert
cache:
  database_path: ~/mail/cache.db
memories:
  enabled: true
  directory: ~/notes
  obsidian:
    enabled: true
    vault_path: ~/vault
`
	if err := os.WriteFile(file, []byte(profile), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, blocked := range []string{"", "mail/cache.db-wal", "vault", "*"} {
		var out bytes.Buffer
		var seen []string
		code := runStorageCheck([]string{"-config", file}, &out, &out, func(p string) error {
			seen = append(seen, p)
			if blocked == "*" || blocked != "" && p == filepath.Join(home, blocked) {
				return errors.New("fake-secret")
			}
			return nil
		})
		if blocked == "" {
			if code != 0 || strings.Contains(out.String(), "UNVERIFIED") {
				t.Fatalf("all protected, got %d, %s", code, out.String())
			}
			for _, required := range []string{"conf.yaml", "conf.yaml.tokens", "conf.yaml.migration", "mail", "mail/cache.db", "mail/cache.db-wal", "mail/cache.db-shm", "mail/cache.db-journal", "notes", "vault", "audit", "private/bearer", "private/key", "Downloads"} {
				if !slices.Contains(seen, filepath.Join(home, required)) {
					t.Errorf("missing %s", required)
				}
			}
		} else if code != 1 || !strings.Contains(out.String(), "UNVERIFIED") || !strings.Contains(out.String(), "temporary directory") {
			t.Errorf("missing partial or failed result for %s, got %d, %s", blocked, code, out.String())
		}
		for _, private := range []string{home, "example.test", "fake-secret", "cache.db", "touch"} {
			if strings.Contains(out.String(), private) {
				t.Fatal("private value in report")
			}
		}
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 {
		t.Fatal("storage check created files")
	}
	raw, err := os.ReadFile(file)
	if err != nil || string(raw) != profile {
		t.Fatal("storage check changed profile")
	}
}

func TestStorageCheckExplainsObsidianFailureWithoutPaths(t *testing.T) {
	file := legacyCLIProfile(t)
	dir := filepath.Dir(file)
	for _, tc := range []struct {
		name, vault, want string
	}{
		{"unset", "  ", "no vault path is configured"},
		{"unverified volume", "~/private-notes", "could not verify the vault volume"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := []byte("memories:\n  enabled: true\n  obsidian:\n    enabled: true\n    vault_path: '" + tc.vault + "'\n")
			if err := os.WriteFile(file, data, 0600); err != nil {
				t.Fatal(err)
			}
			var out, diag bytes.Buffer
			code := runStorageCheck([]string{"-config", file}, &out, &diag, func(p string) error {
				if p == filepath.Join(dir, "private-notes") {
					return errors.New("private volume details")
				}
				return nil
			})
			if code != 1 || !strings.Contains(out.String(), "UNVERIFIED Obsidian vault\n") ||
				!strings.Contains(diag.String(), tc.want) || !strings.Contains(out.String(), "VERIFIED default downloads") {
				t.Fatalf("expected category, actionable reason and continued checks, got %d %q %q", code, out.String(), diag.String())
			}
			for _, sensitive := range []string{dir, "private-notes", "private volume details"} {
				if strings.Contains(diag.String()+out.String(), sensitive) {
					t.Fatal("diagnostic included private details")
				}
			}
		})
	}
}

func TestStorageCheckDefaultsAndInvalidProfile(t *testing.T) {
	file := legacyCLIProfile(t)
	var buf bytes.Buffer
	var seen []string
	probe := func(path string) error {
		seen = append(seen, path)
		return nil
	}
	if code := runStorageCheck([]string{"-config", file}, &buf, &buf, probe); code != 0 || !strings.Contains(buf.String(), "IN MEMORY SQLite") {
		t.Fatalf("in memory result %d, %s", code, buf.String())
	}
	requireUnchangedLegacyProfile(t, file)
	if err := os.WriteFile(file, []byte("vendor: protonmail\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code := runStorageCheck([]string{"-config", file}, &buf, &buf, probe); code != 0 || !slices.Contains(seen, filepath.Join(filepath.Dir(file), ".herald", "cached", "conf.db")) {
		t.Fatalf("missing default cache, code %d", code)
	}
	for _, bad := range []string{"", "credentials: [private-value", "cache: {database_path: 'file:private-value?mode=ro'}"} {
		if err := os.WriteFile(file, []byte(bad), 0o600); err != nil {
			t.Fatal(err)
		}
		if code := runStorageCheck([]string{"-config", file}, &buf, &buf, probe); code != 1 {
			t.Fatalf("unreadable profile or cache returned %d", code)
		}
	}
	if code := runStorageCheck([]string{"--private-value"}, &buf, &buf, probe); code != 2 || strings.Contains(buf.String(), "private-value") {
		t.Fatalf("invalid input or diagnostic error, code %d", code)
	}
}

func TestStorageCheckRejectsLinkedRecoveryFile(t *testing.T) {
	file := legacyCLIProfile(t)
	home := filepath.Dir(file)
	if err := os.WriteFile(file, []byte("cache:\n  database_path: ~/mail.db\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(home, "mail.db-shm")); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	code := runStorageCheck([]string{"-config", file}, &out, &out, func(string) error { return nil })
	if code != 1 || !strings.Contains(out.String(), "UNVERIFIED SQLite") || !strings.Contains(out.String(), "VERIFIED logs") {
		t.Fatalf("linked sidecar should fail independently, got %d, %s", code, out.String())
	}
}
