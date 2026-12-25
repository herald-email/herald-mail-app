package config

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func savedSharingConfig(t *testing.T) (string, func() *Config) {
	t.Helper()
	t.Setenv(TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)))
	path := filepath.Join(t.TempDir(), "config.yaml")
	cfg := minimalOAuthConfig()
	cfg.GrantSharing(true, true, true)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	writeSyntheticReview(t, cfg, path)
	return path, func() *Config {
		t.Helper()
		c, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
}

func requireSharing(t *testing.T, c *Config, ai, background, mcp bool) {
	t.Helper()
	for kind, want := range map[string]bool{"ai": ai, "background": background, "mcp": mcp} {
		if got := c.CheckSharing(kind) == nil; got != want {
			t.Errorf("%s permission = %t, want %t", kind, got, want)
		}
	}
}

func TestSharingPersistsRevocationAcrossSettingsAndRefresh(t *testing.T) {
	path, read := savedSharingConfig(t)
	older, refresh, current := read(), read(), read()
	requireSharing(t, older, true, true, true)
	current.GrantSharing(false, false, false)
	if err := current.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, older, false, false, false)
	older.Calendar.SelectedCalendars = []string{"synthetic"}
	if err := older.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, read(), false, false, false)
	refresh.Gmail.AccessToken = "synthetic-refresh"
	if err := refresh.Save(path); err != nil {
		t.Fatal(err)
	}
	reopened := read()
	if reopened.Gmail.AccessToken != "synthetic-refresh" {
		t.Fatal("refresh lost")
	}
	requireSharing(t, reopened, false, false, false)
	reopened.GrantSharing(true, false, true)
	if err := reopened.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, read(), true, false, true)
	// A stale save must also preserve the newer, narrower grant.
	if err := older.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, read(), true, false, true)
}

func TestSharingRejectsStaleConsentForm(t *testing.T) {
	path, read := savedSharingConfig(t)
	old, now := read(), read()
	old.GrantSharing(true, true, false)
	now.GrantSharing(false, false, false)
	if err := now.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := old.Save(path); err == nil {
		t.Error("stale consent form accepted")
	}
	requireSharing(t, read(), false, false, false)
}

func TestSharingConcurrentRefreshAndRevocation(t *testing.T) {
	path, read := savedSharingConfig(t)
	revoke := read()
	revoke.GrantSharing(false, false, false)
	start := make(chan struct{})
	writers := []*Config{read(), read(), revoke, read(), read()}
	done := make(chan error, len(writers))
	for _, w := range writers {
		go func() { <-start; done <- w.Save(path) }()
	}
	close(start)
	for range writers {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	requireSharing(t, read(), false, false, false)
}

func TestSharingSaveDoesNotResurrectDeletedOrInvalidPolicy(t *testing.T) {
	for _, invalid := range []bool{false, true} {
		path, read := savedSharingConfig(t)
		older := read()
		if invalid {
			if err := os.WriteFile(path, []byte("sharing: ["), 0600); err != nil {
				t.Fatal(err)
			}
		} else if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		if err := older.Save(path); err == nil {
			t.Error("overwrote missing or malformed policy")
		}
		requireSharing(t, older, false, false, false)
	}
}

func TestSharingRegrantAfterAccountChange(t *testing.T) {
	path, read := savedSharingConfig(t)
	session := read()
	session.Gmail.Email = "replacement@example.test"
	if err := session.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, read(), false, false, false)
	session.GrantSharing(true, false, false)
	if err := session.Save(path); err != nil {
		t.Fatalf("fresh consent rejected: %v", err)
	}
	writeSyntheticReview(t, read(), path)
	requireSharing(t, read(), true, false, false)
}

func TestSharingChecksDuringUnrelatedUpdates(t *testing.T) {
	path, read := savedSharingConfig(t)
	active, other := read(), read()
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		for i := 0; i < 100; i++ {
			active.Calendar.SelectedCalendars = []string{"updated"}
			active.Gmail.AccessToken = "refresh"
		}
	}()
	close(start)
	for range 5 {
		requireSharing(t, active, true, true, true)
	}
	<-done
	other.GrantSharing(false, false, false)
	if err := other.Save(path); err != nil {
		t.Fatal(err)
	}
	requireSharing(t, active, false, false, false)
}

func TestSharingStaleRefreshPreservesNewRecipient(t *testing.T) {
	path, read := savedSharingConfig(t)
	old, current := read(), read()
	current.Ollama.Host = "http://127.0.0.1:9998"
	current.GrantSharing(true, false, true)
	if err := current.Save(path); err != nil {
		t.Fatal(err)
	}
	old.Gmail.AccessToken = "synthetic-refresh"
	if err := old.Save(path); err == nil {
		t.Error("accepted stale destination settings")
	}
	actual := read()
	if actual.Ollama.Host != current.Ollama.Host {
		t.Fatal("restored former recipient")
	}
	writeSyntheticReview(t, actual, path)
	requireSharing(t, actual, true, false, true)
}

func TestSharingMCPActionsRequireCurrentReadAndWriteGrant(t *testing.T) {
	path, read := savedSharingConfig(t)
	cfg := read()
	if cfg.CheckSharing("mcp_write") == nil {
		t.Fatal("legacy grant silently enabled actions")
	}
	cfg.GrantSharingPermissions(false, false, true, true)
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckSharing("mcp_write"); err != nil {
		t.Fatal(err)
	}
	latest := read()
	latest.GrantSharing(false, false, true)
	if err := latest.Save(path); err != nil {
		t.Fatal(err)
	}
	if err := cfg.Save(path); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckSharing("mcp_write") == nil || read().CheckSharing("mcp_write") == nil {
		t.Fatal("stale save enabled writes")
	}
	if err := cfg.CheckSharing("mcp"); err != nil {
		t.Fatal(err)
	}
	latest.GrantSharingPermissions(false, false, false, true)
	if latest.CheckSharing("mcp_write") == nil {
		t.Fatal("independent write grant accepted")
	}
}

func TestSharingIdentityCannotMoveBoundaries(t *testing.T) {
	cfg := minimalOAuthConfig()
	cfg.Sources = []SourceConfig{{ID: "work", Kind: "mail", Provider: "imap", AccountID: "a|b", Google: GoogleConfig{Email: "c"}}}
	cfg.GrantSharingPermissions(true, true, true, true)
	cfg.Sources[0].AccountID = "a"
	cfg.Sources[0].Google.Email = "b|c"
	if cfg.CheckSharing("mcp_write") == nil {
		t.Fatal("unrelated account inherited action access")
	}
}

func TestSharingPartialAccountNotAuthorized(t *testing.T) {
	cfg := minimalOAuthConfig()
	cfg.Sources = []SourceConfig{{ID: "one", Kind: "mail", Provider: "imap", AccountID: "1"}}
	cfg.GrantSharingPermissions(true, true, true, true)
	cfg.Sources = append(cfg.Sources, SourceConfig{ID: "two", Kind: "mail", Provider: "imap", AccountID: "2"})
	for _, k := range []string{"ai", "background", "mcp", "mcp_write"} {
		if cfg.CheckSharing(k) == nil {
			t.Fatal("expanded account scope accepted", k)
		}
	}
}

func TestSharingUnrelatedSavePreservesNewerToken(t *testing.T) {
	path, read := savedSharingConfig(t)
	stale, refresh, conflict := read(), read(), read()
	refresh.Gmail.AccessToken = "new-synthetic"
	refresh.Gmail.TokenExpiry = "2027-01-01T00:00:00Z"
	if err := refresh.Save(path); err != nil {
		t.Fatal(err)
	}
	stale.GrantSharing(false, false, false)
	if err := stale.Save(path); err != nil {
		t.Fatal(err)
	}
	current := read()
	requireSharing(t, current, false, false, false)
	if current.Gmail.AccessToken != refresh.Gmail.AccessToken || current.Gmail.TokenExpiry != refresh.Gmail.TokenExpiry {
		t.Error("stale policy update overwrote refreshed credential")
	}
	conflict.Gmail.AccessToken = "different-synthetic"
	if conflict.Save(path) == nil {
		t.Error("overlapping token update did not conflict")
	}
}

func TestSharingFirstSaveDuringTokenRotation(t *testing.T) {
	path, _ := savedSharingConfig(t)
	path = filepath.Join(filepath.Dir(path), "another.yaml")
	active := minimalOAuthConfig()
	active.GrantSharing(true, true, true)
	if err := active.Save(path); err != nil {
		t.Fatal(err)
	}
	writeSyntheticReview(t, active, path)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 100 {
			active.Gmail.RefreshToken = "replacement"
		}
	}()
	for range 5 {
		requireSharing(t, active, true, true, true)
	}
	<-done
}

func writeSyntheticReview(t *testing.T, cfg *Config, path string) {
	t.Helper()
	decisions := map[string]GoogleReviewDecision{}
	for _, kind := range []string{"ai", "background", "mcp", "mcp_write"} {
		decisions[kind] = GoogleReviewDecision{Fingerprint: cfg.GoogleReviewFingerprint(kind), Evidence: "synthetic fixture only", Expires: time.Now().Add(time.Hour)}
	}
	raw, err := json.Marshal(decisions)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path+GoogleReviewFileSuffix, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMCPReadGrantPreservesIndependentActionGrant(t *testing.T) {
	cfg := &Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	cfg.SetMCPSharing(true)
	if !cfg.sharingAllowed("mcp_write") {
		t.Fatal("reviewing read access discarded the existing independent action grant")
	}
	cfg.SetMCPSharing(false)
	if cfg.Sharing.MCP != "" || cfg.Sharing.MCPWrite != "" {
		t.Fatal("revoking reads did not revoke both grants")
	}
	cfg.SetMCPSharing(true)
	if cfg.Sharing.MCPWrite != "" {
		t.Fatal("granting reads restored a revoked action grant")
	}
}
