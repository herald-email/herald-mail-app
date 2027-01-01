package cache

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// MigrationInspect checks the path, sidecars and SQLite header without
// opening SQLite, changing permissions, creating a file or replaying a WAL.
func MigrationInspect(database string) (bool, error) {
	files, err := inspectMigrationCache(database)
	return len(files) > 0, err
}

func inspectMigrationCache(path string) ([]cacheFile, error) {
	files, err := inspectCacheFiles(path)
	if err != nil || len(files) == 0 {
		return nil, err
	}
	if files[0].path != path {
		return nil, errors.New("found SQLite sidecars but no cache file")
	}
	// A newly allocated, empty file is a valid initial SQLite database.
	if len(files) == 1 && files[0].info.Size() == 0 {
		return files, nil
	}
	f, err := files[0].open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var hdr [100]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return nil, errors.New("invalid SQLite cache header")
	}
	if n >= len(sqliteMagic) && string(hdr[:len(sqliteMagic)]) == sqliteMagic {
		return files, nil
	}
	// Encrypted caches do not carry the plaintext SQLite magic. Accept a
	// full SQLCipher page and verify it later when the mailbox key is available.
	if n < 16 || files[0].info.Size()%4096 != 0 {
		return nil, errors.New("invalid SQLite cache header")
	}
	return files, nil
}

func (file cacheFile) open() (*os.File, error) {
	f, err := os.OpenInRoot(filepath.Dir(file.path), filepath.Base(file.path))
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(info, file.info) {
		_ = f.Close()
		return nil, errors.New("cache file changed during migration")
	}
	return f, nil
}

// MigrationSnapshot saves a closed cache without opening or changing the
// original. The caller holds the profile's exclusive upgrade lease. SQLite
// replays any committed WAL frames or hot journal in a private staging copy,
// so a crash before publication leaves the original recoverable.
func MigrationSnapshot(database, backup string) (string, error) {
	return copyMigrationCache(database, backup, "")
}

// MigrationRestore restores only a verified, standalone snapshot and does
// not consume it. Repeating the operation after an interruption is safe.
func MigrationRestore(database, backup, digest string) error {
	if digest == "" {
		return errors.New("missing cache backup digest")
	}
	_, err := copyMigrationCache(backup, database, digest)
	return err
}

func copyMigrationCache(src, dst, expected string) (string, error) {
	files, err := inspectMigrationCache(src)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", os.ErrNotExist
	}
	target, err := inspectCacheFiles(dst)
	if err != nil {
		return "", err
	}
	restore := expected != ""
	if restore {
		if len(files) != 1 || len(target) > 1 || len(target) == 1 && target[0].path != dst {
			return "", errors.New("close the cache and complete SQLite recovery before rollback")
		}
		if files[0].info.Mode().Perm()&0o077 != 0 {
			return "", errors.New("cache backup is not private")
		}
	} else if len(target) != 0 {
		return "", os.ErrExist
	}

	dir := filepath.Dir(dst)
	stage, err := os.MkdirTemp(dir, ".herald-cache-*")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	dbPath := filepath.Join(stage, "cache.db")
	for _, file := range files {
		suffix := file.path[len(src):]
		// SQLite reconstructs the shared-memory index from committed WAL frames.
		if suffix == "-shm" {
			continue
		}
		if err := copyCacheFile(file, dbPath+suffix); err != nil {
			return "", err
		}
	}
	if !restore {
		db, err := openMaintenance(dbPath, src)
		if err != nil {
			return "", err
		}
		if err := errors.Join(checkCacheIntegrity(db), db.Close()); err != nil {
			return "", err
		}
	}
	digest, err := MigrationDigest(dbPath)
	if err != nil {
		return "", err
	}
	if restore && digest != expected {
		return "", errors.New("cache backup failed verification")
	}
	if err := syncMigrationPath(dbPath); err != nil {
		return "", err
	}
	if restore {
		err = os.Rename(dbPath, dst)
	} else {
		// Never replace a previously published snapshot.
		err = os.Link(dbPath, dst)
	}
	if err != nil {
		return "", err
	}
	if err := syncMigrationPath(dir); err != nil {
		return "", err
	}
	return digest, nil
}

func copyCacheFile(file cacheFile, path string) error {
	src, err := file.open()
	if err != nil {
		return err
	}
	defer src.Close()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	dst, err := root.OpenFile(filepath.Base(path), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(dst, src)
	return errors.Join(err, dst.Close())
}

func syncMigrationPath(path string) error {
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func checkCacheIntegrity(db *sql.DB) error {
	var status string
	if err := db.QueryRow("PRAGMA quick_check(1)").Scan(&status); err != nil {
		return fmt.Errorf("check SQLite cache: %w", err)
	}
	if status != "ok" {
		return errors.New("SQLite cache failed integrity check")
	}
	// Do not apply Herald migrations to an unrelated SQLite file. Check
	// the common columns from every supported legacy emails table.
	var populated bool
	if err := db.QueryRow("SELECT EXISTS(SELECT 1 FROM sqlite_master WHERE type='table')").Scan(&populated); err != nil || !populated {
		return err
	}
	stmt, err := db.Prepare("SELECT message_id, sender, subject, date, size, has_attachments, folder, last_updated FROM emails")
	if err != nil {
		return errors.New("unrecognized mail cache schema")
	}
	return stmt.Close()
}

// MigrationUpgrade runs Herald's existing schema transitions, verifies the
// result and closes all connections before recording the rollback guard.
func MigrationUpgrade(database string) (string, error) {
	files, err := inspectMigrationCache(database)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", os.ErrNotExist
	}
	return migrationUpgrade(database, database)
}

func migrationUpgrade(database, keyPath string) (string, error) {
	files, err := inspectMigrationCache(database)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", os.ErrNotExist
	}
	c, err := newWithKeyPath(database, keyPath)
	if err != nil {
		return "", err
	}
	if err := errors.Join(checkCacheIntegrity(c.db), c.Close()); err != nil {
		return "", err
	}
	return MigrationDigest(database)
}

// MigrationDigest hashes a closed cache without opening it in SQLite.
// Refuse to compare only the main file when there may be newer sidecar data.
func MigrationDigest(database string) (string, error) {
	files, err := inspectMigrationCache(database)
	if err != nil {
		return "", err
	}
	if len(files) == 0 {
		return "", os.ErrNotExist
	}
	if len(files) != 1 {
		return "", errors.New("SQLite cache has pending sidecars")
	}
	f, err := files[0].open()
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// MigrationInstall upgrades a private copy, never an unverified live cache.
// Before the atomic rename the coordinator durably records the exact bytes
// we are about to install. After interruption either digest is recognizable.
func MigrationInstall(database, backup, original string, ready func(string) error) error {
	files, err := inspectMigrationCache(database)
	if err != nil || len(files) == 0 {
		return errors.New("missing migration source")
	}
	// SQLite recovers committed WAL frames just as it did on the snapshot.
	// A live connection or additional writes leave sidecars or a different
	// digest. Never discard those files to force a match.
	if len(files) > 1 {
		db, err := openMaintenance(database, database)
		if err != nil {
			return err
		}
		if err := errors.Join(checkCacheIntegrity(db), db.Close()); err != nil {
			return err
		}
	}
	if got, err := MigrationDigest(database); err != nil || got != original {
		return errors.New("mail cache changed after backup")
	}
	dir := filepath.Dir(database)
	work, err := os.MkdirTemp(dir, ".herald-upgrade-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	target := filepath.Join(work, "cache.db")
	if err := MigrationRestore(target, backup, original); err != nil {
		return err
	}
	next, err := migrationUpgrade(target, database)
	if err != nil {
		return err
	}
	if err := syncMigrationPath(target); err != nil {
		return err
	}
	if err := ready(next); err != nil {
		return err
	}
	if got, err := MigrationDigest(database); err != nil || got != original {
		return errors.New("mail cache changed before installation")
	}
	if err := os.Rename(target, database); err != nil {
		return err
	}
	return syncMigrationPath(dir)
}
