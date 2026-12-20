package config

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func disconnectFixture(t *testing.T) (*Config, string) {
	t.Helper()
	t.Setenv(TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	path := filepath.Join(t.TempDir(), "config.yaml")
	a := GoogleConfig{Email: "a@example.test", AccessToken: "access-removed", RefreshToken: "refresh-removed"}
	cfg := &Config{Sources: []SourceConfig{
		{ID: "a-mail", AccountID: "a", Kind: "mail", Provider: "gmail", Google: a},
		{ID: "a-calendar", AccountID: "a", Kind: "calendar", Provider: "google_calendar", Google: a},
		{ID: "b-mail", AccountID: "b", Kind: "mail", Provider: "gmail", Google: GoogleConfig{Email: "b@example.test", RefreshToken: "refresh-kept"}},
	}}
	cfg.syncLegacyFieldsFromFirstMailSource()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	return loaded, path
}

func TestDisconnectRecordsUnusedCredentials(t *testing.T) {
	cfg, path := disconnectFixture(t)
	next, err := cfg.RemoveAccountSources("a")
	if err != nil {
		t.Fatal(err)
	}
	if err := next.Save(path); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte("pending_google_cleanup:")) {
		t.Error("missing durable cleanup plan for disconnected account")
	}
	if bytes.Contains(data, []byte("refresh-removed")) || bytes.Contains(data, []byte("access-removed")) {
		t.Error("secret written to config")
	}
}

func TestGoogleDisconnectSharedPartialAndRestart(t *testing.T) {
	cfg, path := disconnectFixture(t)
	calendar := cfg.Sources[1]
	cfg.Sources = []SourceConfig{cfg.Sources[0], cfg.Sources[2]}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	noRevoke := func(context.Context, string) error { t.Error("revoked an active grant"); return nil }
	if err := RetryGoogleDisconnect(t.Context(), path, noRevoke); err != nil {
		t.Fatal(err)
	}
	if _, err := readTokens(path, calendar.Google.TokenRef); !errors.Is(err, os.ErrNotExist) {
		t.Error("unused Calendar credential remains")
	}
	reloaded, err := Load(path)
	if err != nil || reloaded.Sources[0].Google.RefreshToken != "refresh-removed" {
		t.Fatal("linked Gmail credential lost", err)
	}
	next, err := reloaded.RemoveAccountSources("a")
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Save(path); err != nil {
		t.Fatal(err)
	}
	attempts := 0
	revoke := func(_ context.Context, token string) error {
		if token != "refresh-removed" {
			t.Error("unexpected revocation token")
		}
		attempts++
		if attempts == 1 {
			return errors.New("offline")
		}
		return nil
	}
	if err = RetryGoogleDisconnect(t.Context(), path, revoke); err == nil {
		t.Error("offline failure not reported")
	}
	reloaded, err = Load(path)
	if err != nil || len(reloaded.PendingGoogleCleanup) != 1 || len(reloaded.Sources) != 1 || reloaded.Sources[0].Google.RefreshToken != "refresh-kept" {
		t.Fatal("unexpected restart state", err)
	}
	if err = reloaded.Save(path); err != nil {
		t.Fatal(err)
	}
	if err = RetryGoogleDisconnect(t.Context(), path, revoke); err != nil {
		t.Fatal(err)
	}
	if err = RetryGoogleDisconnect(t.Context(), path, noRevoke); err != nil {
		t.Fatal(err)
	}
	if attempts != 2 {
		t.Fatalf("attempts=%d", attempts)
	}
	if names, err := os.ReadDir(path + ".tokens"); err != nil || len(names) != 2 {
		t.Fatalf("expected only remaining source and legacy alias, count=%d err=%v", len(names), err)
	}
}

func TestGoogleDisconnectReauthorizationPreservesNewGrant(t *testing.T) {
	cfg, path := disconnectFixture(t)
	next, err := cfg.RemoveAccountSources("a")
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Save(path); err != nil {
		t.Fatal(err)
	}
	next.Sources = append(next.Sources, SourceConfig{ID: "new-mail", AccountID: "new", Kind: "mail", Provider: "gmail", Google: GoogleConfig{Email: strings.ToUpper(cfg.Sources[0].Google.Email), RefreshToken: "fresh"}})
	if err = next.Save(path); err != nil {
		t.Fatal(err)
	}
	if err = RetryGoogleDisconnect(t.Context(), path, func(context.Context, string) error { t.Error("reauthorized grant revoked"); return nil }); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || len(got.PendingGoogleCleanup) > 0 || got.Sources[1].Google.RefreshToken != "fresh" {
		t.Fatal("reconnected grant was lost", err)
	}
}

func TestGoogleDisconnectRetriesLockedKeyringWithoutRevokingAgain(t *testing.T) {
	t.Setenv(TokenStoreKeyEnv, "")
	entries := make(map[string]string)
	save, get, remove := keyringSet, keyringGet, keyringDelete
	t.Cleanup(func() { keyringSet, keyringGet, keyringDelete = save, get, remove })
	keyringSet = func(_, id, value string) error { entries[id] = value; return nil }
	keyringGet = func(_, id string) (string, error) {
		if v, ok := entries[id]; ok {
			return v, nil
		}
		return "", errors.New("missing mock entry")
	}
	locked := true
	keyringDelete = func(_, id string) error {
		if locked {
			return errors.New("mock store locked")
		}
		delete(entries, id)
		return nil
	}
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := &Config{Sources: []SourceConfig{
		{ID: "kept", AccountID: "kept", Kind: "mail", Provider: "gmail", Google: GoogleConfig{Email: "kept@example.test", RefreshToken: "keep"}},
		{ID: "removed", AccountID: "removed", Kind: "calendar", Provider: "google_calendar", Google: GoogleConfig{Email: "removed@example.test", RefreshToken: "remove"}},
	}}
	cfg.syncLegacyFieldsFromFirstMailSource()
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	next, err := cfg.RemoveAccountSources("removed")
	if err != nil {
		t.Fatal(err)
	}
	if err = next.Save(path); err != nil {
		t.Fatal(err)
	}
	calls := 0
	revoke := func(_ context.Context, token string) error {
		calls++
		if token != "remove" {
			t.Error("attempted to revoke the wrong credential")
		}
		return nil
	}
	if err = RetryGoogleDisconnect(t.Context(), path, revoke); err == nil {
		t.Fatal("lost pending local deletion")
	}
	disk, err := Load(path)
	if err != nil || len(disk.PendingGoogleCleanup) != 1 || !disk.PendingGoogleCleanup[0].LocalOnly {
		t.Fatal("did not retain local-only cleanup", err)
	}
	locked = false
	if err = RetryGoogleDisconnect(t.Context(), path, revoke); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("revocation count = %d", calls)
	}
	for _, value := range entries {
		if strings.Contains(value, "remove") {
			t.Fatal("removed credential still present")
		}
	}
	if disk, err = Load(path); err != nil || len(disk.PendingGoogleCleanup) != 0 || disk.Sources[0].Google.RefreshToken != "keep" {
		t.Fatal("retry damaged active profile", err)
	}
}
