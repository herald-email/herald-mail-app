package cache

import (
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCachePrivateFilesAndTemporaryStorage(t *testing.T) {
	t.Setenv("HERALD_ALLOW_UNVERIFIED_STORAGE", "1")
	path := filepath.Join(t.TempDir(), "synthetic.db")
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, suffix := range []string{"", "-wal", "-shm"} {
		info, err := os.Stat(path + suffix)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o077 != 0 {
			t.Errorf("database%s: permissions %o", suffix, info.Mode().Perm())
		}
	}
	// Two simultaneous pooled connections must both use in-memory temp tables.
	for range 2 {
		conn, err := c.db.Conn(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		var mode int
		if err := conn.QueryRowContext(t.Context(), "PRAGMA temp_store").Scan(&mode); err != nil || mode != 2 {
			t.Errorf("temp_store=%d, err=%v", mode, err)
		}
	}
}

func TestCacheRejectsRedirectedSidecar(t *testing.T) {
	t.Setenv("HERALD_ALLOW_UNVERIFIED_STORAGE", "1")
	path := filepath.Join(t.TempDir(), "synthetic.db")
	if err := os.Symlink(path+".unrelated", path+"-wal"); err != nil {
		t.Fatal(err)
	}
	if c, err := New(path); err == nil {
		c.Close()
		t.Error("accepted a symlinked WAL")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("database created before sidecar checks")
	}
}

// Simulate upgrading an existing cache on an already approved volume. No
// production data, OS credentials, or live account service are involved.
func TestSyntheticStorageMigrationRestart(t *testing.T) {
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
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	email := scopedEmbeddingEmail("synthetic@example.test")
	if err := c.CacheEmail(email); err != nil {
		t.Fatal(err)
	}
	if err := c.CacheBodyTextByRef(email.MessageRef(), "syntheticmigration"); err != nil {
		t.Fatal(err)
	}
	if err := c.StoreEmbeddingChunksByRef(email.MessageRef(), []models.EmbeddingChunk{{
		MessageID: email.MessageID, ChunkIndex: 0, Embedding: []float32{1, 0}, ContentHash: "sample",
	}}); err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}

	for range 2 {
		reopened, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != 0o600 {
			t.Fatalf("migration did not secure DB: %v %v", info, err)
		}
		if old, err := reopened.GetEmailByID("legacy@example.test"); err != nil || old == nil || old.Subject != "Legacy fixture" {
			t.Fatalf("legacy message lost on restart: %v", err)
		}
		if body, err := reopened.GetBodyTextByRef(email.MessageRef()); err != nil || body != "syntheticmigration" {
			t.Fatalf("body after restart %q %v", body, err)
		}
		done, total, err := reopened.GetEmbeddingProgress("INBOX")
		if err != nil || done != 1 || total != 1 {
			t.Fatalf("embeddings after restart %d/%d %v", done, total, err)
		}
		var hasIndex bool
		if err := reopened.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE name='emails_fts')`).Scan(&hasIndex); err != nil {
			t.Fatal(err)
		}
		if hasIndex {
			rows, err := reopened.SearchEmailsFTS("INBOX", "syntheticmigration")
			if err != nil || len(rows) != 1 || rows[0].MessageID != email.MessageID {
				t.Fatalf("FTS after restart %d matches, %v", len(rows), err)
			}
		}
		if err := reopened.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCacheRejectsURIRedirection(t *testing.T) {
	for _, path := range []string{"", "file:cache.db?mode=rwc", "cache.db?option=test", "test\x00.db"} {
		if c, err := New(path); err == nil {
			c.Close()
			t.Errorf("unsafe cache destination %q accepted", path)
		}
	}
}

func TestReadOnlyCacheEnforcesPrivateStorage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "source.db")
	if _, err := OpenReadOnly(path); err == nil {
		t.Fatal("read-only open created missing database")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing database changed: %v", err)
	}
	c, err := New(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	ro, err := OpenReadOnly(path)
	if err != nil {
		t.Fatal(err)
	}
	var mode int
	if err := ro.db.QueryRow("PRAGMA temp_store").Scan(&mode); err != nil || mode != 2 {
		t.Fatalf("read-only temporary storage=%d, %v", mode, err)
	}
	if err := ro.SetMetadata("test", "value"); err == nil {
		t.Fatal("read-only cache accepted a write")
	}
	ro.Close()
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if ro, err := OpenReadOnly(path); err == nil {
		ro.Close()
		t.Fatal("read-only cache accepted unprotected file permissions")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	redirected := filepath.Join(t.TempDir(), "redirected.db")
	if err := os.Symlink(redirected+".other", redirected+"-wal"); err != nil {
		t.Fatal(err)
	}
	if ro, err := OpenReadOnly(redirected); err == nil {
		ro.Close()
		t.Fatal("read-only cache accepted redirected WAL")
	}
}
