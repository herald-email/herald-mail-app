package cache

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestEncryptedCacheHidesSyntheticMailAndRejectsWrongKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	email := scopedEmbeddingEmail("secret@example.test")
	email.Subject = "Synthetic confidential subject"
	email.Sender = "sender@example.test"
	if err := c.CacheEmail(email); err != nil {
		t.Fatal(err)
	}
	if err := c.CacheBodyTextByRef(email.MessageRef(), "synthetic confidential body"); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("Synthetic confidential subject")) || bytes.Contains(raw, []byte("synthetic confidential body")) || bytes.HasPrefix(raw, []byte("SQLite format 3")) {
		t.Fatal("cache file still contains plaintext mailbox data")
	}
	for _, suffix := range []string{"-wal", "-shm"} {
		sidecar, err := os.ReadFile(path + suffix)
		if err != nil {
			continue
		}
		if bytes.Contains(sidecar, []byte("Synthetic confidential subject")) || bytes.Contains(sidecar, []byte("synthetic confidential body")) {
			t.Fatalf("sidecar %s contains plaintext mailbox data", suffix)
		}
	}

	reopened, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.GetEmailByID(email.MessageID)
	if err != nil || got == nil || got.Subject != "Synthetic confidential subject" {
		t.Fatalf("restart lost encrypted mail: %#v %v", got, err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}

	wrong, err := sql.Open(privateSQLiteDriver, path+"?_pragma_key=x'ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff'")
	if err != nil {
		t.Fatal(err)
	}
	defer wrong.Close()
	if _, err := wrong.Query("SELECT subject FROM emails"); err == nil {
		t.Fatal("wrong key opened the encrypted cache")
	}
}

func TestPlaintextCacheMigratesOnOpen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite3", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`CREATE TABLE emails (
		message_id TEXT PRIMARY KEY, uid INTEGER, sender TEXT, subject TEXT, date DATETIME,
		size INTEGER, has_attachments INTEGER, folder TEXT, last_updated DATETIME
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := legacy.Exec(`INSERT INTO emails VALUES ('legacy@example.test',1,'sender@example.test','Legacy fixture',CURRENT_TIMESTAMP,123,0,'Archive',CURRENT_TIMESTAMP)`); err != nil {
		t.Fatal(err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatal(err)
	}

	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.GetEmailByID("legacy@example.test")
	if err != nil || got == nil || got.Subject != "Legacy fixture" {
		t.Fatalf("migration lost legacy mail: %#v %v", got, err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(raw, []byte("SQLite format 3")) || bytes.Contains(raw, []byte("Legacy fixture")) {
		t.Fatal("migrated cache is still plaintext")
	}
}

func TestEncryptedCacheFailsClosedWithoutKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mail.db")
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CacheEmail(&models.EmailData{MessageID: "keep@example.test", Subject: "Keep", Sender: "a@example.test", Folder: "INBOX"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HERALD_TOKEN_STORE_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	if opened, err := New(path); err == nil {
		opened.Close()
		t.Fatal("opened encrypted cache with a different headless key")
	}
}
