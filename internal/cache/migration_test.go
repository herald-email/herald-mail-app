package cache

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Opening an otherwise unchanged cache must not look like a user edit
// when the migration coordinator checks whether rollback is still safe.
func TestMigrationUnchangedReopenPreservesCache(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.db")
	openClose := func() []byte {
		t.Helper()
		c, err := New(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	before := openClose()
	if !bytes.Equal(before, openClose()) {
		t.Fatal("reopen rewrote cache without data changes")
	}
}

func legacyMigrationCache(t *testing.T, withWAL bool) (string, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "mail.db")
	db, err := sql.Open(privateSQLiteDriver, dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if withWAL {
		if _, err := db.Exec("PRAGMA journal_mode=WAL; PRAGMA wal_autocheckpoint=0"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`
        CREATE TABLE emails (
          message_id TEXT PRIMARY KEY, uid INTEGER, sender TEXT, subject TEXT, date DATETIME,
          size INTEGER, has_attachments INTEGER, folder TEXT, last_updated DATETIME
        );
        INSERT INTO emails VALUES (
          'fixture@example.test', 7, 'alias@example.test', 'Before upgrade', CURRENT_TIMESTAMP,
          18, 0, 'Drafts', CURRENT_TIMESTAMP
        )`); err != nil {
		t.Fatal(err)
	}
	if withWAL {
		// Capture on-disk state before SQLite checkpoints on a normal close.
		// A stale shared memory index is deliberately omitted.
		for _, suffix := range []string{"", "-wal"} {
			data, err := os.ReadFile(dbPath + suffix)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(dbPath+".crashed"+suffix, data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		dbPath += ".crashed"
	}
	return dbPath, filepath.Join(dir, "backup.db")
}

func TestMigrationSnapshotUpgradeAndRollback(t *testing.T) {
	for _, wal := range []bool{false, true} {
		t.Run(fmt.Sprintf("wal_%t", wal), func(t *testing.T) {
			path, backup := legacyMigrationCache(t, wal)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			digest, err := MigrationSnapshot(path, backup)
			if err != nil {
				t.Fatal(err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, before) {
				t.Fatal("snapshot modified original")
			}
			if wal {
				if _, err := MigrationDigest(path); err == nil {
					t.Fatal("ignored outstanding WAL")
				}
			} else if got, err := MigrationDigest(path); err != nil || digest != got {
				t.Fatal("snapshot changed original database bytes")
			}
			if _, err := MigrationSnapshot(path, backup); err == nil {
				t.Fatal("overwrote backup")
			}
			if st, err := os.Stat(backup); err != nil || st.Mode().Perm() != 0600 {
				t.Fatal("backup not private")
			}
			upgraded, err := MigrationUpgrade(path)
			if err != nil || upgraded == digest {
				t.Fatalf("upgrade failed: %v", err)
			}
			if repeated, err := MigrationUpgrade(path); err != nil || upgraded != repeated {
				t.Fatalf("upgrade changed after restart: %v", err)
			}
			db, err := sql.Open(privateSQLiteDriver, path)
			if err != nil {
				t.Fatal(err)
			}
			var draft int
			err = db.QueryRow("SELECT is_draft FROM emails WHERE message_id='fixture@example.test' AND subject='Before upgrade'").Scan(&draft)
			if err != nil || draft != 1 {
				t.Fatalf("mail not migrated: %v", err)
			}
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			for range 2 {
				if err := MigrationRestore(path, backup, digest); err != nil {
					t.Fatal(err)
				}
				if got, err := MigrationDigest(path); err != nil || got != digest {
					t.Fatal("rollback failed")
				}
				if got, err := MigrationDigest(backup); err != nil || got != digest {
					t.Fatal("rollback consumed backup")
				}
			}
			db, err = sql.Open(privateSQLiteDriver, path)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			var subject string
			if err := db.QueryRow("SELECT subject FROM emails").Scan(&subject); err != nil || subject != "Before upgrade" {
				t.Fatalf("rollback lost mail: %v", err)
			}
			if tableColumns(t, db, "emails")["is_draft"] {
				t.Fatal("rollback retained upgraded schema")
			}
		})
	}
}

func TestMigrationRestoreVerifiesBeforeReplacing(t *testing.T) {
	path, backup := legacyMigrationCache(t, false)
	digest, err := MigrationSnapshot(path, backup)
	if err != nil {
		t.Fatal(err)
	}
	upgraded, err := MigrationUpgrade(path)
	if err != nil {
		t.Fatal(err)
	}
	// A structurally valid database is insufficient if it is not the snapshot
	// associated with the pre-upgrade profile.
	if err := MigrationRestore(path, backup, upgraded); err == nil {
		t.Fatal("accepted the wrong snapshot digest")
	}
	if err := os.WriteFile(backup, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MigrationRestore(path, backup, digest); err == nil {
		t.Fatal("restored damaged backup")
	}
	if after, err := MigrationDigest(path); err != nil || after != upgraded {
		t.Fatal("damaged backup changed valid upgraded cache")
	}
	if _, err := MigrationSnapshot(backup, backup+".other"); err == nil {
		t.Fatal("accepted invalid SQLite data")
	}
	if _, err := os.Stat(backup + ".other"); !os.IsNotExist(err) {
		t.Fatal("published a partial snapshot")
	}
}

func TestMigrationRejectsUnsafeCachePaths(t *testing.T) {
	path, backup := legacyMigrationCache(t, false)
	if _, err := MigrationUpgrade(path + ".missing"); err == nil {
		t.Fatal("missing legacy file was created")
	}
	for _, src := range []string{":memory:", "file:" + path, path + "?mode=memory"} {
		if _, err := MigrationSnapshot(src, backup); err == nil {
			t.Fatal("accepted non-file path")
		}
	}
	digest, err := MigrationSnapshot(path, backup)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{"-wal", "-journal", "-shm"} {
		if err := os.Symlink(backup, path+suffix); err != nil {
			t.Fatal(err)
		}
		if _, err := MigrationSnapshot(path, backup+".other"); err == nil {
			t.Error("followed redirected sidecar")
		}
		if _, err := MigrationUpgrade(path); err == nil {
			t.Error("upgraded with redirected sidecar")
		}
		if err := MigrationRestore(path, backup, digest); err == nil {
			t.Error("restored over redirected sidecar")
		}
		if err := os.Remove(path + suffix); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(path, path+".link"); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrationDigest(path + ".link"); err == nil {
		t.Fatal("read redirected database")
	}
	if err := os.WriteFile(path+"-wal", []byte("later write"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := MigrationRestore(path, backup, digest); err == nil {
		t.Fatal("ignored outstanding later write")
	}
}

func TestMigrationRejectsUnrecognizedDatabase(t *testing.T) {
	for _, schema := range []string{"CREATE TABLE unrelated(name TEXT)", "CREATE TABLE emails(message_id TEXT PRIMARY KEY)"} {
		path := filepath.Join(t.TempDir(), "other.db")
		db, err := sql.Open(privateSQLiteDriver, path)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(schema); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := MigrationSnapshot(path, path+".backup"); err == nil {
			t.Fatal("accepted an unrelated SQLite file as an upgradeable mail cache")
		}
	}
}

func TestMigrationInspectIsReadOnly(t *testing.T) {
	path, backup := legacyMigrationCache(t, true)
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	originalWAL, err := os.ReadFile(path + "-wal")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := MigrationInspect(path); !ok || err != nil {
		t.Fatalf("inspect cache: %v", err)
	}
	after, err := os.Stat(path)
	if err != nil || after.Mode() != before.Mode() || !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("inspection changed original cache")
	}
	if _, err := os.Lstat(path + "-shm"); !os.IsNotExist(err) {
		t.Fatal("inspection opened SQLite")
	}
	if got, err := os.ReadFile(path + "-wal"); err != nil || !bytes.Equal(got, originalWAL) {
		t.Fatal("inspection changed WAL")
	}
	if ok, err := MigrationInspect(backup); err != nil || ok {
		t.Fatal("missing file should be absent")
	}
	if err := os.WriteFile(backup+"-wal", originalWAL, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrationInspect(backup); err == nil {
		t.Fatal("ignored orphan WAL")
	}
	if err := os.WriteFile(backup, []byte("not a cache"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrationInspect(backup); err == nil {
		t.Fatal("accepted invalid SQLite header")
	}
	if err := os.Symlink(backup, path+"-shm"); err != nil {
		t.Fatal(err)
	}
	if _, err := MigrationInspect(path); err == nil {
		t.Fatal("accepted linked sidecar")
	}
}

func TestMigrationInstallAfterInterruptedWAL(t *testing.T) {
	path, backup := legacyMigrationCache(t, true)
	old, err := MigrationSnapshot(path, backup)
	if err != nil {
		t.Fatal(err)
	}
	var approved string
	if err := MigrationInstall(path, backup, old, func(next string) error { approved = next; return nil }); err != nil {
		t.Fatal(err)
	}
	if got, err := MigrationDigest(path); err != nil || got != approved {
		t.Fatal("wrong installed digest")
	}
	if err := MigrationRestore(path, backup, old); err != nil {
		t.Fatal(err)
	}
}

func TestMigrationInstallAbortedBeforePublish(t *testing.T) {
	path, backup := legacyMigrationCache(t, false)
	old, err := MigrationSnapshot(path, backup)
	if err != nil {
		t.Fatal(err)
	}
	if err := MigrationInstall(path, backup, old, func(string) error { return os.ErrPermission }); err == nil {
		t.Fatal("missing journal failure")
	}
	if got, err := MigrationDigest(path); err != nil || got != old {
		t.Fatal("cache replaced after journal failure")
	}
}
