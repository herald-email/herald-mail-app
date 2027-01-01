package cache

import (
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/datakey"
)

const sqliteMagic = "SQLite format 3\x00"

func cacheKey(path string, create bool) ([]byte, error) {
	filePath, _, err := filesystemPath(path)
	if err != nil {
		return nil, err
	}
	return datakey.Key("sqlite-cache", filePath, create)
}

func filesystemPath(path string) (string, string, error) {
	if strings.HasPrefix(path, "file:") {
		parsed, err := url.Parse(path)
		if err != nil {
			return "", "", err
		}
		return parsed.Path, parsed.RawQuery, nil
	}
	return path, "", nil
}

func looksLikePlainSQLite(path string) (plain bool, exists bool, err error) {
	if _, err := StoragePaths(path); err != nil {
		return false, false, err
	}
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if errors.Is(err, os.ErrNotExist) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return false, false, err
	}
	if info.Size() == 0 {
		return false, true, nil
	}
	var hdr [16]byte
	n, err := io.ReadFull(f, hdr[:])
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return false, false, err
	}
	return n >= len(sqliteMagic) && string(hdr[:len(sqliteMagic)]) == sqliteMagic, true, nil
}

func keyedDSN(path, rawQuery string) (string, error) {
	return keyedDSNFor(path, path, rawQuery)
}

func keyedDSNFor(path, keyPath, rawQuery string) (string, error) {
	filePath, uriQuery, err := filesystemPath(path)
	if err != nil {
		return "", err
	}
	if rawQuery == "" {
		rawQuery = uriQuery
	}
	path = filePath
	plain, exists, err := looksLikePlainSQLite(path)
	if err != nil {
		return "", err
	}
	create := !exists || plain
	if exists && !plain {
		info, statErr := os.Stat(path)
		if statErr != nil {
			return "", statErr
		}
		create = info.Size() == 0
	}
	key, err := cacheKey(keyPath, create)
	if err != nil {
		return "", err
	}
	formatted, err := datakey.SQLCipherKey(key)
	if err != nil {
		return "", err
	}
	query := url.Values{}
	if rawQuery != "" {
		query, err = url.ParseQuery(rawQuery)
		if err != nil {
			return "", err
		}
	}
	query.Set("_pragma_key", formatted)
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	return (&url.URL{Scheme: "file", Path: absolute, RawQuery: query.Encode()}).String(), nil
}

func openCacheDB(path, rawQuery string) (*sql.DB, error) {
	return openCacheDBKeyed(path, path, rawQuery)
}

func openCacheDBKeyed(path, keyPath, rawQuery string) (*sql.DB, error) {
	if path == ":memory:" {
		return sql.Open(privateSQLiteDriver, path)
	}
	filePath, uriQuery, err := filesystemPath(path)
	if err != nil {
		return nil, err
	}
	if rawQuery == "" {
		rawQuery = uriQuery
	}
	if keyPath == "" || keyPath == path {
		keyPath = filePath
	}
	if err := encryptPlainCacheKeyed(filePath, keyPath); err != nil {
		return nil, err
	}
	dsn, err := keyedDSNFor(filePath, keyPath, rawQuery)
	if err != nil {
		return nil, err
	}
	return sql.Open(privateSQLiteDriver, dsn)
}

// OpenSQL opens a cache database with the mailbox key, migrating a legacy
// plaintext file first. Tests that inspect rows after Herald has opened the
// cache should use this helper.
func OpenSQL(path string) (*sql.DB, error) {
	return openCacheDB(path, "")
}

func openMaintenance(path, keyPath string) (*sql.DB, error) {
	filePath, rawQuery, err := filesystemPath(path)
	if err != nil {
		return nil, err
	}
	plain, exists, err := looksLikePlainSQLite(filePath)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, os.ErrNotExist
	}
	if plain {
		if rawQuery != "" {
			return sql.Open(privateSQLiteDriver, path)
		}
		return sql.Open(privateSQLiteDriver, filePath)
	}
	dsn, err := keyedDSNFor(filePath, keyPath, rawQuery)
	if err != nil {
		return nil, err
	}
	return sql.Open(privateSQLiteDriver, dsn)
}

// OpenQuery opens an existing cache for inspection without rewriting a
// plaintext rollback snapshot. Encrypted files still require the mailbox key.
func OpenQuery(path string) (*sql.DB, error) {
	filePath, rawQuery, err := filesystemPath(path)
	if err != nil {
		return nil, err
	}
	plain, exists, err := looksLikePlainSQLite(filePath)
	if err != nil {
		return nil, err
	}
	if !exists {
		return nil, os.ErrNotExist
	}
	if plain {
		if rawQuery != "" {
			return sql.Open(privateSQLiteDriver, path)
		}
		return sql.Open(privateSQLiteDriver, filePath)
	}
	dsn, err := keyedDSN(filePath, rawQuery)
	if err != nil {
		return nil, err
	}
	return sql.Open(privateSQLiteDriver, dsn)
}

func encryptPlainCache(path string) error {
	return encryptPlainCacheKeyed(path, path)
}

func encryptPlainCacheKeyed(path, keyPath string) error {
	filePath, _, err := filesystemPath(path)
	if err != nil {
		return err
	}
	path = filePath
	plain, exists, err := looksLikePlainSQLite(path)
	if err != nil || !exists || !plain {
		return err
	}
	key, err := cacheKey(keyPath, true)
	if err != nil {
		return err
	}
	formatted, err := datakey.SQLCipherKey(key)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	stage, err := os.MkdirTemp(dir, ".herald-encrypt-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	encrypted := filepath.Join(stage, "cache.db")

	plainDB, err := sql.Open(privateSQLiteDriver, path)
	if err != nil {
		return err
	}
	if _, err := plainDB.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		_ = plainDB.Close()
		return fmt.Errorf("checkpoint plaintext cache: %w", err)
	}
	attach := fmt.Sprintf(`ATTACH DATABASE %q AS encrypted KEY "%s"`, encrypted, formatted)
	if _, err := plainDB.Exec(attach); err != nil {
		_ = plainDB.Close()
		return fmt.Errorf("attach encrypted cache: %w", err)
	}
	if _, err := plainDB.Exec(`SELECT sqlcipher_export('encrypted')`); err != nil {
		_, _ = plainDB.Exec(`DETACH DATABASE encrypted`)
		_ = plainDB.Close()
		return fmt.Errorf("export encrypted cache: %w", err)
	}
	if _, err := plainDB.Exec(`DETACH DATABASE encrypted`); err != nil {
		_ = plainDB.Close()
		return err
	}
	if err := plainDB.Close(); err != nil {
		return err
	}

	verifyDSN, err := keyedDSNFor(encrypted, keyPath, "")
	if err != nil {
		return err
	}
	verify, err := sql.Open(privateSQLiteDriver, verifyDSN)
	if err != nil {
		return err
	}
	var status string
	if err := verify.QueryRow("PRAGMA quick_check(1)").Scan(&status); err != nil || status != "ok" {
		_ = verify.Close()
		return fmt.Errorf("verify encrypted cache: %v %s", err, status)
	}
	if err := verify.Close(); err != nil {
		return err
	}
	if err := os.Chmod(encrypted, 0o600); err != nil {
		return err
	}
	if err := os.Rename(encrypted, path); err != nil {
		return err
	}
	for _, suffix := range []string{"-wal", "-shm", "-journal"} {
		_ = os.Remove(path + suffix)
	}
	return nil
}
