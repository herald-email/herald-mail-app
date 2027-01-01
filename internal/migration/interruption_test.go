package migration

import (
	"bytes"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	_ "github.com/mattn/go-sqlite3"
)

func editDB(t *testing.T, dbPath, statement string) {
	t.Helper()
	db, err := cache.OpenQuery(dbPath)
	if err != nil {
		db, err = sql.Open("sqlite3", dbPath)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

// Materialize exactly the durable state visible after a process exits.
// Every restart below goes through the public API, with fresh locks and keys.
func interrupted(t *testing.T, at phase) (*profile, *journal) {
	t.Helper()
	path := fixture(t)
	db := filepath.Join(filepath.Dir(path), "mail.db")
	editDB(t, db, `CREATE TABLE emails(message_id TEXT PRIMARY KEY, uid INTEGER, sender TEXT, subject TEXT, date DATETIME, size INTEGER, has_attachments INTEGER, folder TEXT, last_updated DATETIME);INSERT INTO emails(message_id) VALUES ('before')`)
	raw := append(read(t, path), []byte(fmt.Sprintf("cache: {database_path: %q}\n", db))...)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	p, err := locate(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p.dir, 0700); err != nil {
		t.Fatal(err)
	}
	j, err := p.begin(db)
	if err != nil {
		t.Fatal(err)
	}
	if at == backedUp {
		return p, j
	}
	c, err := config.Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	j.After, err = c.StageMigration(path)
	if err != nil {
		t.Fatal(err)
	}
	j.AfterID, err = config.MigrationIdentity(path, j.After)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.save(j, staged); err != nil {
		t.Fatal(err)
	}
	if at == staged {
		return p, j
	}
	j.UpgradedDB, err = cache.MigrationUpgrade(db)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.save(j, ready); err != nil {
		t.Fatal(err)
	}
	return p, j
}

func TestInterruptedUpgradePreservesLaterMail(t *testing.T) {
	for _, at := range []phase{backedUp, staged, ready} {
		for _, mode := range []Mode{Apply, Rollback} {
			t.Run(fmt.Sprintf("%s-%d", at, mode), func(t *testing.T) {
				p, j := interrupted(t, at)
				editDB(t, j.Database, "INSERT INTO emails(message_id) VALUES ('after')")
				before := read(t, j.Database)
				_, err := Run(p.path, mode)
				if err == nil && (mode == Apply || at == ready) {
					t.Error("accepted newer cache as migration data")
				}
				if !bytes.Equal(before, read(t, j.Database)) || !bytes.Equal(j.Before, read(t, p.path)) {
					t.Fatal("interrupted recovery replaced later edits")
				}
			})
		}
	}
}
func TestInterruptedUpgradeLostStagedCredentials(t *testing.T) {
	p, j := interrupted(t, ready)
	entries, err := os.ReadDir(p.path + ".tokens")
	if err != nil || len(entries) != 1 {
		t.Fatal("missing staged credentials")
	}
	if err := os.Rename(filepath.Join(p.path+".tokens", entries[0].Name()), p.path+".unavailable"); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(p.path, Apply); err == nil {
		t.Fatal("published broken references")
	}
	if !bytes.Equal(read(t, p.path), j.Before) {
		t.Fatal("overwrote original with unreadable credentials")
	}
	run(t, p.path, Rollback)
}

func TestResumeUpgradeAndInterruptedRollback(t *testing.T) {
	for _, at := range []phase{backedUp, staged, ready, "published"} {
		t.Run(string(at), func(t *testing.T) {
			p, j := interrupted(t, at)
			if at == "published" {
				if err := publish(p.path, j.After); err != nil {
					t.Fatal(err)
				}
			}
			cfg, close, err := Open(p.path)
			if err != nil {
				t.Fatal(err)
			}
			close()
			if cfg.Credentials.Password != "synthetic-only-password" {
				t.Fatal("lost service secret")
			}
			saved, err := p.read()
			if err != nil || saved.Phase != complete || saved.Backup != j.Backup {
				t.Fatal("restart lost original")
			}
			if err := p.save(saved, restoring); err != nil {
				t.Fatal(err)
			}
			if err := cache.MigrationRestore(j.Database, j.Backup, j.OriginalDB); err != nil {
				t.Fatal(err)
			}
			if _, close, err := Open(p.path); err == nil {
				close()
				t.Fatal("startup undid interrupted rollback")
			}
			if !bytes.Equal(read(t, p.path), j.Before) {
				t.Fatal("rollback did not complete original restore")
			}
			run(t, p.path, Rollback)
			run(t, p.path, Apply)
		})
	}
}

func TestRollbackAfterGeneratedCacheAcquiresMail(t *testing.T) {
	path := fixture(t)
	run(t, path, Apply)
	cfg, err := config.Inspect(path)
	if err != nil {
		t.Fatal(err)
	}
	editDB(t, cfg.Cache.DatabasePath, "CREATE TABLE emails(message_id TEXT); INSERT INTO emails VALUES('new')")
	before := read(t, path)
	if _, err := Run(path, Rollback); err == nil || !bytes.Equal(before, read(t, path)) {
		t.Fatal("detached new mail from its generated config path")
	}
}

func TestOldDaemonMustStopBeforeMigration(t *testing.T) {
	path := fixture(t)
	pid := filepath.Join(filepath.Dir(path), "old.pid")
	if err := os.WriteFile(pid, []byte(fmt.Sprint(os.Getpid())), 0600); err != nil {
		t.Fatal(err)
	}
	original := append(read(t, path), []byte(fmt.Sprintf("daemon: {pid_file: %q}\n", pid))...)
	if err := os.WriteFile(path, original, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Run(path, Apply); err == nil || !bytes.Equal(original, read(t, path)) {
		t.Fatal("updated in-use legacy profile")
	}
}

func TestReimportedLegacyNeedsFreshBackup(t *testing.T) {
	path := fixture(t)
	original := read(t, path)
	run(t, path, Apply)
	update := bytes.ReplaceAll(original, []byte("synthetic-only-password"), []byte("another-synthetic-password"))
	if err := os.WriteFile(path, update, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, release, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	release()
	if cfg.Credentials.Password != "another-synthetic-password" {
		t.Fatal("old credentials displaced new ones")
	}
	run(t, path, Rollback)
	if !bytes.Equal(read(t, path), update) {
		t.Fatal("lost new import")
	}
}

func TestMigrationReadOnlyDetectsDamagedCacheBackup(t *testing.T) {
	p, j := interrupted(t, backedUp)
	if err := os.WriteFile(j.Backup, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []Mode{Check, DryRun, Apply, Rollback} {
		if _, err := Run(p.path, mode); err == nil {
			t.Errorf("accepted damaged snapshot for mode %d", mode)
		}
	}
}
