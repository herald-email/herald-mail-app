package migration_test

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/migration"
	_ "github.com/herald-email/herald-mail-app/internal/testenv"
	_ "github.com/mattn/go-sqlite3"
)

// Keep these profiles in the YAML shapes used by the tagged releases. Building
// them with today's Config.Save would migrate them before the test begins.
func releaseProfile(t *testing.T, yaml string) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	path := filepath.Join(dir, "profile.yaml")
	if err := os.WriteFile(path, []byte(yaml), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openRelease(t *testing.T, path string) *config.Config {
	t.Helper()
	cfg, release, err := migration.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	for _, kind := range []string{"ai", "background", "mcp", "mcp_write"} {
		if cfg.CheckSharing(kind) == nil {
			t.Errorf("upgrade granted %s", kind)
		}
	}
	return cfg
}

// v0.5.0-beta.1 used a scalar password and a source-scoped emails table
// predating thread metadata. Include a cached body and read/star flags.
func TestUpgradeV05Mailbox(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "archive.db")
	if err := os.WriteFile(dbPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`CREATE TABLE emails (
		message_id TEXT PRIMARY KEY, uid INTEGER, sender TEXT, subject TEXT, date DATETIME,
		size INTEGER, has_attachments INTEGER, folder TEXT, last_updated DATETIME,
		source_id TEXT NOT NULL DEFAULT 'default-mail', account_id TEXT NOT NULL DEFAULT 'default',
		local_id TEXT, uid_validity INTEGER NOT NULL DEFAULT 0, body_text TEXT,
		is_read INTEGER NOT NULL DEFAULT 0, is_starred INTEGER NOT NULL DEFAULT 0,
		is_draft INTEGER NOT NULL DEFAULT 0, list_unsubscribe TEXT, list_unsubscribe_post TEXT
	);
	INSERT INTO emails (message_id, uid, subject, folder, local_id, body_text, is_read, is_starred)
	VALUES ('mail-1', 19, 'Archived', 'INBOX', 'legacy-id', 'Synthetic mail body', 1, 1)`)
	closeErr := db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("create old cache: %v, close: %v", err, closeErr)
	}

	original := fmt.Sprintf(`vendor: protonmail
credentials: {username: upgrade@example.test, password: synthetic-bridge}
cache: {database_path: %q, storage_policy: preserve_all}
theme: {name: herald-light}
compose: {signature: {text: 'Team signature'}}
daemon: {bind: "0.0.0.0", port: 7272}
`, dbPath)
	path := releaseProfile(t, original)
	for range 2 {
		cfg := openRelease(t, path)
		if cfg.Credentials.Password != "synthetic-bridge" || cfg.Server.Port != 1143 || cfg.SMTP.Port != 1025 {
			t.Fatal("lost Bridge credentials or ports")
		}
		if cfg.Cache.DatabasePath != dbPath || cfg.Cache.StoragePolicy != "preserve_all" ||
			cfg.Theme.Name != "herald-light" || cfg.Compose.Signature.Text != "Team signature" {
			t.Fatal("lost cache path or preferences across startup")
		}
		endpoint, err := daemonapi.Resolve(cfg, path)
		if err != nil || cfg.Daemon.TCP || !strings.HasSuffix(endpoint.Address(), ".sock") {
			t.Fatal("legacy bind should resolve to a private socket")
		}
	}

	// Read without running cache.New, which would upgrade the schema itself.
	checkMail := func(upgraded bool, subject string) {
		t.Helper()
		db, err := cache.OpenQuery(dbPath)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var threadColumn, retained bool
		err = db.QueryRow(`SELECT
			EXISTS(SELECT 1 FROM pragma_table_info('emails') WHERE name='provider_thread_id'),
			EXISTS(SELECT 1 FROM emails WHERE local_id='legacy-id' AND message_id='mail-1'
				AND source_id='default-mail' AND account_id='default' AND uid=19
				AND body_text='Synthetic mail body' AND is_read=1 AND is_starred=1 AND subject=?)`, subject).Scan(&threadColumn, &retained)
		if err != nil || threadColumn != upgraded || !retained {
			t.Fatalf("expected upgraded=%t, got thread column=%t mail retained=%t, err=%v", upgraded, threadColumn, retained, err)
		}
	}
	checkMail(true, "Archived")
	data, err := os.ReadFile(path)
	if err != nil || bytes.Contains(data, []byte("synthetic-bridge")) {
		t.Fatal("expected a protected profile")
	}
	if _, err := migration.Run(path, migration.Rollback); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != original {
		t.Fatal("rollback did not restore the v0.5 profile")
	}
	checkMail(false, "Archived")
	if _, release, err := migration.Open(path); err == nil {
		release()
		t.Fatal("ordinary startup silently undid rollback")
	}
	if _, err := migration.Run(path, migration.Apply); err != nil {
		t.Fatal(err)
	}
	checkMail(true, "Archived")

	// A later sync can change only the database. The unchanged profile
	// must not be taken as permission to discard newer mail.
	db, err = cache.OpenQuery(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec("UPDATE emails SET subject='Resynced' WHERE message_id='mail-1'")
	closeErr = db.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("modify upgraded cache: %v, close: %v", err, closeErr)
	}
	if _, err := migration.Run(path, migration.Rollback); err == nil {
		t.Fatal("rollback discarded newer cache changes")
	}
	checkMail(true, "Resynced")
}

// v0.8.0-beta.1 paired Google services by account_id but stored their
// credentials separately and inline, alongside independent calendar sources.
func TestUpgradeV08PairedGoogleAndCalDAV(t *testing.T) {
	path := releaseProfile(t, `sources:
  - id: work-mail
    account_id: work
    kind: mail
    provider: gmail
    google: {email: work@example.test, access_token: synthetic-mail-access, refresh_token: synthetic-mail-refresh}
  - id: work-calendar
    account_id: work
    kind: calendar
    provider: google_calendar
    google: {email: work@example.test, access_token: synthetic-cal-access, refresh_token: synthetic-cal-refresh}
  - id: home-calendar
    account_id: home
    kind: calendar
    provider: caldav
    caldav: {url: "https://calendar.example.test/dav", username: tester, password: synthetic-dav}
calendar: {week_start: sunday, selected_calendars: [events]}
notifications: {enabled: false}
`)
	for range 2 {
		cfg := openRelease(t, path)
		if len(cfg.Sources) != 3 || cfg.Calendar.WeekStart != "sunday" ||
			len(cfg.Calendar.SelectedCalendars) != 1 || cfg.Calendar.SelectedCalendars[0] != "events" || cfg.Notifications.Enabled {
			t.Fatal("source selection or preferences changed")
		}
		mail, calendar, dav := cfg.Sources[0], cfg.Sources[1], cfg.Sources[2]
		if mail.AccountID != "work" || calendar.AccountID != "work" || dav.AccountID != "home" ||
			mail.Google.AccessToken != "synthetic-mail-access" || mail.Google.RefreshToken != "synthetic-mail-refresh" ||
			calendar.Google.AccessToken != "synthetic-cal-access" || calendar.Google.RefreshToken != "synthetic-cal-refresh" ||
			dav.CalDAV.Password != "synthetic-dav" {
			t.Fatal("account boundaries or provider credentials changed across upgrade")
		}
	}
	if raw, err := os.ReadFile(path); err != nil || bytes.Contains(raw, []byte("synthetic-")) {
		t.Fatal("expected a readable profile with no inline Google or CalDAV secrets")
	}
}

// v0.12.0-beta.1 encrypted headless tokens using a slot derived from the
// profile path, source ID and source position. Reproduce that on-disk format
// independently of the current credential writer, including v1 sharing grants.
func TestUpgradeV012EncryptedGoogleSlot(t *testing.T) {
	grant := func(kind string) string {
		recipients := "Chat (openai): https://models.example.test/v1\nEmbeddings (openai): https://models.example.test/v1\nAgent (openai): https://models.example.test/v1"
		if kind == "mcp" {
			recipients = "attached MCP clients (all enabled tools)"
		}
		raw, err := json.Marshal([]any{"herald-sharing-v1", kind, []string{"mail|mail|gmail|work|work@example.test||||"}, recipients})
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprintf("%x", sha256.Sum256(raw))
	}
	path := releaseProfile(t, "")
	slot := fmt.Sprintf("%x", sha256.Sum256([]byte(path+"\x00source:mail:0")))
	key := bytes.Repeat([]byte{13}, 32)
	t.Setenv(config.TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(key))
	block, err := aes.NewCipher(key)
	if err != nil {
		t.Fatal(err)
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		t.Fatal(err)
	}
	payload := []byte(`{"Access":"synthetic-access","Refresh":"synthetic-refresh"}`)
	if err := os.Mkdir(path+".tokens", 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path+".tokens", slot), aead.Seal(nil, nil, payload, []byte(slot)), 0600); err != nil {
		t.Fatal(err)
	}
	original := fmt.Sprintf(`sources:
  - id: mail
    account_id: work
    kind: mail
    provider: gmail
    google:
      email: work@example.test
      token_ref: encrypted:%s
ai: {provider: openai}
openai: {base_url: "https://models.example.test/v1", api_key: synthetic-provider}
semantic: {provider: openai}
sharing: {ai: "%s", background: "%s", mcp: "%s"}
`, slot, grant("ai"), grant("background"), grant("mcp"))
	if err := os.WriteFile(path, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	t.Run("missing original key", func(t *testing.T) {
		t.Setenv(config.TokenStoreKeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{14}, 32)))
		if _, release, err := migration.Open(path); err == nil {
			release()
			t.Fatal("upgraded without unlocking the existing OAuth reference")
		}
		if raw, err := os.ReadFile(path); err != nil || string(raw) != original {
			t.Fatal("failed upgrade replaced the locked configuration")
		}
	})
	for range 2 {
		cfg := openRelease(t, path)
		if len(cfg.Sources) != 1 || cfg.Sources[0].Google.AccessToken != "synthetic-access" ||
			cfg.Sources[0].Google.RefreshToken != "synthetic-refresh" || cfg.OpenAI.APIKey != "synthetic-provider" {
			t.Fatal("upgrade lost the referenced Google slot or existing provider key")
		}
	}
	if raw, err := os.ReadFile(path); err != nil || bytes.Contains(raw, []byte("synthetic-")) {
		t.Fatal("expected a readable profile without raw tokens or provider key")
	}
	if _, err := migration.Run(path, migration.Rollback); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Inspect(path)
	if err != nil || len(cfg.Sources) != 1 || cfg.Sources[0].Google.RefreshToken != "synthetic-refresh" {
		t.Fatal("rollback left an unusable pre-upgrade OAuth reference")
	}
}
