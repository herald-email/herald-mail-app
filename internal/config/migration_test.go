package config

import (
	"bytes"
	"crypto/rand"
	"github.com/zalando/go-keyring"
	"os"
	"path/filepath"
	"testing"
)

func TestProfileInspectionDoesNotMigrateOrResolveCommands(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "account.yaml")
	original := []byte("vendor: protonmail\ncredentials: {username: synthetic, password: synthetic-pass}\n")
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	c, err := Inspect(path)
	if err != nil || c.Credentials.Password != "synthetic-pass" {
		t.Fatalf("read profile: %v", err)
	}
	files, _ := os.ReadDir(dir)
	if data, _ := os.ReadFile(path); !bytes.Equal(data, original) || len(files) != 1 {
		t.Fatal("reading profile wrote credentials or changed original before backup")
	}
}

func TestMigrationKeyIsProfileBoundAndReadOnlyLookupDoesNotCreate(t *testing.T) {
	t.Setenv(TokenStoreKeyEnv, "")
	prevSet, prevGet := keyringSet, keyringGet
	t.Cleanup(func() { keyringSet, keyringGet = prevSet, prevGet })
	slots := map[string]string{}
	keyringSet = func(s, k, v string) error { slots[s+k] = v; return nil }
	keyringGet = func(s, k string) (string, error) {
		if v, ok := slots[s+k]; ok {
			return v, nil
		}
		return "", keyring.ErrNotFound
	}
	path := filepath.Join(t.TempDir(), "profile")
	if _, err := MigrationCipher(path, false); err == nil || len(slots) != 0 {
		t.Fatal("missing key was created")
	}
	first, err := MigrationCipher(path, true)
	if err != nil {
		t.Fatal(err)
	}
	nonce := make([]byte, first.NonceSize())
	rand.Read(nonce)
	sealed := first.Seal(nil, nonce, []byte("synthetic"), nil)
	again, err := MigrationCipher(path, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = again.Open(nil, nonce, sealed, nil); err != nil {
		t.Fatal("cannot read own backup")
	}
	if _, err = MigrationCipher(path+".other", false); err == nil {
		t.Fatal("used another profile's key")
	}
}
