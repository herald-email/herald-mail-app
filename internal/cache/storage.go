package cache

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
	"github.com/mattn/go-sqlite3"
)

const privateSQLiteDriver = "herald-sqlite3"

func init() {
	// PRAGMA temp_store is connection-local. Apply it to every connection
	// database/sql opens, including pooled replacements and migrations.
	sql.Register(privateSQLiteDriver, &sqlite3.SQLiteDriver{
		ConnectHook: func(conn *sqlite3.SQLiteConn) error {
			db, ok := any(conn).(driver.Execer)
			if !ok {
				return errors.New("SQLite driver cannot enforce temporary storage policy")
			}
			_, err := db.Exec("PRAGMA temp_store=MEMORY", nil)
			return err
		},
	})
}

func prepareCache(path string) error {
	if path == ":memory:" {
		return nil
	}
	files, err := inspectCacheFiles(path)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.info.Mode().Perm()&0o077 == 0 {
			continue
		}
		if err := os.Chmod(file.path, 0o600); err != nil {
			return fmt.Errorf("secure cache file: %w", err)
		}
	}
	// SQLite derives sidecar permissions from the database. Create the DB
	// privately before the first schema write, regardless of process umask.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

type cacheFile struct {
	path string
	info os.FileInfo
}

// StoragePaths identifies the database and potential SQLite recovery files
// without touching the filesystem. The parent volume also needs verification.
func StoragePaths(path string) ([]string, error) {
	// The configured cache is a filesystem path. A URI or DSN can cause
	// SQLite to open a different path from the one verified below.
	if path == "" || path == ":memory:" || strings.HasPrefix(path, "file:") || strings.ContainsAny(path, "?\x00") {
		return nil, errors.New("cache requires a file path without SQLite URI options")
	}
	return []string{path, path + "-wal", path + "-shm", path + "-journal"}, nil
}

// Inspect the full file set before opening SQLite or changing permissions.
func inspectCacheFiles(path string) ([]cacheFile, error) {
	paths, err := StoragePaths(path)
	if err != nil {
		return nil, err
	}
	if err := storageguard.Check(path); err != nil {
		return nil, err
	}
	if err := storageguard.Check(filepath.Dir(path)); err != nil {
		return nil, err
	}
	var existing []cacheFile
	for _, file := range paths {
		info, err := os.Lstat(file)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular cache file: %s", file)
		}
		if err := storageguard.Check(file); err != nil {
			return nil, err
		}
		existing = append(existing, cacheFile{file, info})
	}

	return existing, nil
}
