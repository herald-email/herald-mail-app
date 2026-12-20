package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func serviceProfile(t *testing.T) string {
	t.Helper()
	t.Setenv(TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32)))
	path := filepath.Join(t.TempDir(), "synthetic.yaml")
	data := "vendor: fastmail\ncredentials: {username: synthetic@example.test, password: fake-mail-value}\nopenai: {api_key: fake-compatible-value}\nclaude: {api_key: fake-anthropic-value}\nai: {agent: {api_key: fake-agent-value}}\n"
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestServiceSecretsMigrationRestartAndRotation(t *testing.T) {
	path := serviceProfile(t)
	read := func() *Config {
		t.Helper()
		c, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first := read()
	b, _ := os.ReadFile(path)
	if bytes.Contains(b, []byte("fake-")) {
		t.Fatal("plaintext remains after migration")
	}
	old := read()
	if old.Credentials.Password != "fake-mail-value" || old.Claude.APIKey != "fake-anthropic-value" || old.OpenAI.APIKey != "fake-compatible-value" || old.AI.Agent.APIKey != "fake-agent-value" {
		t.Fatal("restart lost credentials")
	}
	first.Claude.APIKey = ""
	first.Credentials.Password = "fake-rotated-value"
	if err := first.Save(path); err != nil {
		t.Fatal(err)
	}
	if old.Save(path) == nil {
		t.Fatal("stale save restored old credentials")
	}
	after := read()
	if after.Claude.APIKey != "" || after.Credentials.Password != "fake-rotated-value" {
		t.Fatal("rotation lost")
	}
	files, _ := os.ReadDir(path + ".tokens")
	if len(files) != 1 {
		t.Fatalf("found %d protected bundles after rotation", len(files))
	}
	for _, f := range files {
		b, _ := os.ReadFile(filepath.Join(path+".tokens", f.Name()))
		if bytes.Contains(b, []byte("fake-")) {
			t.Fatal("unprotected store")
		}
	}
	t.Setenv(TokenStoreKeyEnv, "incorrect")
	if _, err := Load(path); err == nil || strings.Contains(err.Error(), "fake-") {
		t.Fatal("expected redacted unlock failure")
	}
}

func TestServiceSecretsFailureKeepsOriginal(t *testing.T) {
	path := serviceProfile(t)
	before, _ := os.ReadFile(path)
	t.Setenv(TokenStoreKeyEnv, "incorrect")
	if _, err := Load(path); err == nil {
		t.Fatal("unavailable store silently accepted")
	}
	if b, _ := os.ReadFile(path); !bytes.Equal(before, b) {
		t.Fatal("original not preserved")
	}
}

func TestServiceSecretsSources(t *testing.T) {
	path := serviceProfile(t)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Sources = []SourceConfig{{ID: "one", Kind: "mail", Provider: "imap", Credentials: CredentialsConfig{Username: "a@example.test", Password: "fake-first-value"}, IMAP: ServerConfig{"imap.example.test", 993}, SMTP: ServerConfig{"smtp.example.test", 465}}, {ID: "two", Kind: "calendar", Provider: "caldav", CalDAV: CalDAVConfig{"https://dav.example.test/", "user", "fake-second-value"}}}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if bytes.Contains(b, []byte("fake-")) {
		t.Fatal("plaintext source credentials")
	}
	restored, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if restored.Sources[0].Credentials.Password != "fake-first-value" || restored.Sources[1].CalDAV.Password != "fake-second-value" {
		t.Fatal("source credentials lost")
	}
	if err := os.WriteFile(path, bytes.ReplaceAll(b, []byte("dav.example.test"), []byte("different.example.test")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("stored credentials moved to different destination")
	}
}

func TestServiceRotationRetriesLockedStoreAfterRestart(t *testing.T) {
	path := serviceProfile(t)
	t.Setenv(TokenStoreKeyEnv, "")
	entries := make(map[string]string)
	save, get, remove := keyringSet, keyringGet, keyringDelete
	t.Cleanup(func() { keyringSet, keyringGet, keyringDelete = save, get, remove })
	keyringSet = func(_, id, v string) error { entries[id] = v; return nil }
	keyringGet = func(_, id string) (string, error) {
		if v, ok := entries[id]; ok {
			return v, nil
		}
		return "", os.ErrNotExist
	}
	locked := true
	keyringDelete = func(_, id string) error {
		if locked {
			return os.ErrPermission
		}
		delete(entries, id)
		return nil
	}
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	old := cfg.ServiceRef
	cfg.Credentials.Password = "replacement-value"
	if err = cfg.Save(path); err != nil {
		t.Fatalf("reported rollback after profile was already published: %v", err)
	}
	if cfg.ServiceRef == old || len(entries) != 2 {
		t.Fatal("failed to retain both slots until store unlocked")
	}
	// A stale in-memory queue must survive an unrelated save while locked.
	if err = cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(b, []byte("pending_service_cleanup:")) || !bytes.Contains(b, []byte(old)) || bytes.Contains(b, []byte("replacement-value")) {
		t.Fatal("expected a protected pending reference")
	}
	locked = false
	fresh, err := Load(path)
	if err != nil || fresh.Credentials.Password != "replacement-value" || len(entries) != 1 {
		t.Fatal("restart failed to retire only the old bundle", err)
	}
	if b, err = os.ReadFile(path); err != nil || bytes.Contains(b, []byte("pending_service_cleanup:")) {
		t.Fatal("retained completed work")
	}
}

func TestServiceCleanupRejectsUntrustedSlot(t *testing.T) {
	for _, ref := range []string{"keyring:arbitrary-source-id", "encrypted:../../../../untrusted", "keyring:google:AAAAAAAAAAAAAAAAAAAAAAAAAA"} {
		if _, err := resolveServiceRef("profile", ref); err == nil {
			t.Error("accepted malformed service reference")
		}
	}
}

func TestServiceSecretsAgentBindsInheritedEndpoint(t *testing.T) {
	path := serviceProfile(t)
	cfg, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = ""
	cfg.OpenAI.BaseURL = "https://one.example.test/v1"
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(path)
	if err := os.WriteFile(path, bytes.ReplaceAll(b, []byte("one.example.test"), []byte("two.example.test")), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Fatal("agent key followed inherited endpoint change")
	}
}
