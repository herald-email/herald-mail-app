package config

import (
	"bytes"
	"encoding/base64"
	"os"
	"path/filepath"
	"testing"

	"gopkg.in/yaml.v3"
)

func TestLoadForSettingsDefersTokenMigrationUntilSave(t *testing.T) {
	t.Setenv(TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)))
	path := filepath.Join(t.TempDir(), "conf.yaml")
	original, err := yaml.Marshal(minimalOAuthConfig())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || !bytes.Equal(data, original) {
		t.Fatalf("review rewrote the config: %v", err)
	}
	if _, err := os.Stat(path + ".tokens"); !os.IsNotExist(err) {
		t.Fatal("review must not create token storage")
	}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || bytes.Contains(data, []byte("rt-token")) {
		t.Fatalf("save did not migrate legacy tokens: %v", err)
	}
	again, err := Inspect(path)
	if err != nil || again.Gmail.RefreshToken != "rt-token" {
		t.Fatalf("failed to reload migrated tokens: %v", err)
	}
}
