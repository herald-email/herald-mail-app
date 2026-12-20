// Package migration coordinates the first writable open of a Herald profile.
package migration

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemon"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

type Mode int

const (
	Apply Mode = iota
	Check
	DryRun
	Rollback
)

var (
	errClients = errors.New("close all Herald clients using this profile before migrating or rolling back")
	errConfig  = errors.New("cannot validate the profile or resolve its credentials; check configuration, storage and credential access")
	errCache   = errors.New("cannot verify or upgrade the mail cache; close all clients, check storage, then retry migration")
	errPaused  = errors.New("this profile was rolled back; run herald migrate explicitly before starting this version")
)

// Open returns a shared lease for the lifetime of the client. Call release
// after closing the backend, including on failures during startup.
func Open(path string) (*config.Config, func(), error) {
	p, err := locate(path)
	if err != nil {
		return nil, nil, err
	}
	_, release, err := p.execute(Apply, true)
	if err != nil {
		return nil, nil, err
	}
	cfg, err := config.LoadCurrent(p.path)
	if err != nil {
		release()
		return nil, nil, errConfig
	}
	return cfg, release, nil
}

// Run performs an explicit CLI action without starting a mail provider.
func Run(path string, mode Mode) (string, error) {
	p, err := locate(path)
	if err != nil {
		return "", err
	}
	switch mode {
	case Check, DryRun:
		return p.preview(mode)
	case Apply, Rollback:
		message, _, err := p.execute(mode, false)
		return message, err
	default:
		return "", errors.New("unknown migration operation")
	}
}

func locate(path string) (*profile, error) {
	path, err := config.ExpandPath(path)
	if err != nil || storageguard.Check(path) != nil {
		return nil, errStorage
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, errStorage
	}
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || storageguard.Check(filepath.Dir(path)) != nil {
		return nil, errStorage
	}
	p := &profile{path: path, dir: path + ".migration"}
	for _, dir := range []string{p.dir, path + ".tokens"} {
		if err := privatePath(dir, true); err != nil {
			return nil, err
		}
	}
	if err := privatePath(path+".lock", false); err != nil {
		return nil, err
	}
	return p, nil
}

// Preflight never opens SQLite or calls config.Load. Even the lock files
// must be absent after a dry run if they were absent before it.
func (p *profile) inspect() (*config.Config, string, error) {
	c, err := config.Inspect(p.path)
	if err != nil {
		return nil, "", errConfig
	}
	if _, err := daemonapi.Resolve(c, p.path); err != nil {
		return nil, "", errors.New("check the daemon socket or explicit HTTPS configuration")
	}
	locations := []string{os.TempDir(), os.Getenv("HERALD_LOG_DIR"), c.Daemon.TokenFile, c.Daemon.TLSKey}
	if c.Memories.Enabled && c.Memories.Obsidian.Enabled {
		locations = append(locations, c.Memories.Obsidian.VaultPath)
	}
	for _, name := range locations {
		if name == "" {
			continue
		}
		dest, err := config.ExpandPath(name)
		if err != nil || storageguard.Check(dest) != nil {
			return nil, "", errStorage
		}
	}
	db := strings.TrimSpace(c.Cache.DatabasePath)
	if db == ":memory:" {
		return c, "", nil
	}
	if db == "" {
		db, err = config.DefaultCacheCandidate(p.path)
	} else {
		db, err = config.ExpandPath(db)
	}
	if err != nil {
		return nil, "", errCache
	}
	exists, err := cache.MigrationInspect(db)
	if err != nil {
		return nil, "", errCache
	}
	if !exists {
		return c, "", nil
	}
	db, err = filepath.Abs(db)
	if err != nil {
		return nil, "", errCache
	}
	return c, db, nil
}

// A new export can replace the YAML at the same path. Its credentials
// require their own protected backup, even with an existing journal.
func (p *profile) activeJournal(mode Mode) (*journal, error) {
	j, err := p.read()
	if err != nil || j == nil || j.Phase != complete || mode == Rollback {
		return j, err
	}
	raw, err := os.ReadFile(p.path)
	if err != nil {
		return nil, errConfig
	}
	if !bytes.Equal(raw, j.After) {
		legacy, err := config.NeedsMigration(p.path)
		if err != nil {
			return nil, errConfig
		}
		if legacy {
			return nil, nil
		}
	}
	return j, nil
}

func (p *profile) preview(mode Mode) (string, error) {
	j, err := p.activeJournal(mode)
	if err != nil {
		return "", err
	}
	c, db, err := p.inspect()
	if err != nil {
		return "", err
	}
	if os.Getenv(config.TokenStoreKeyEnv) != "" {
		if _, err := config.MigrationCipher(p.path, false); err != nil {
			return "", errKey
		}
	}
	if j != nil {
		if err := j.verifyBackup(); err != nil {
			return "", err
		}
	}
	if (j == nil || j.Phase != complete) && daemon.IsRunning(c.Daemon.PidFile) {
		return "", errClients
	}
	status := "migration required"
	if j != nil {
		switch j.Phase {
		case complete:
			status = "migration complete"
		case rolledBack:
			status = "rolled back; explicit migration required"
		case restoring:
			status = "interrupted rollback"
		default:
			status = "interrupted migration"
		}
	}
	summary := fmt.Sprintf("Profile migration v%d — %s. Read-only checks passed. No changes made.", version, status)
	if mode == Check || j != nil && j.Phase == complete {
		return summary, nil
	}
	if j != nil && j.Phase == restoring {
		return summary + "\nFinish restoring the previous profile before starting a new migration.", nil
	}
	next := "Create an encrypted profile backup and verify credential storage."
	if j != nil && j.Phase != rolledBack {
		next = "Resume from the existing protected backup."
	}
	if db != "" {
		next += " Snapshot and upgrade the SQLite cache."
	}
	if c.Daemon.TCP {
		next += " Preserve explicit daemon HTTPS."
	} else {
		next += " Use the authenticated local daemon socket."
	}
	return summary + "\n" + next + " Preserve current valid permissions only. Verify the result before opening mail.", nil
}

// The same config lock used for saves serializes admission and migration.
// Only transitions require an exclusive client lease. While the config lock
// is held the upgrade can safely hand off to a shared lifetime lease.
func (p *profile) execute(mode Mode, automatic bool) (string, func(), error) {
	lock := flock.New(p.path+".lock", flock.SetPermissions(0600))
	if err := lock.Lock(); err != nil {
		return "", nil, errClients
	}
	defer lock.Close()
	j, err := p.activeJournal(mode)
	if err != nil {
		return "", nil, err
	}
	if j == nil && mode == Rollback {
		return "", nil, errors.New("no protected migration backup for this profile")
	}
	if j != nil && j.Phase == rolledBack && automatic {
		return "", nil, errPaused
	}
	if j == nil || j.Phase != complete || mode == Rollback {
		cfg, err := config.Inspect(p.path)
		if err != nil {
			return "", nil, errConfig
		}
		if daemon.IsRunning(cfg.Daemon.PidFile) {
			return "", nil, errClients
		}
	}
	if err := os.Mkdir(p.dir, 0700); err != nil && !os.IsExist(err) {
		return "", nil, errPersist
	}
	if privatePath(p.dir, true) != nil || syncDir(filepath.Dir(p.dir)) != nil {
		return "", nil, errStorage
	}
	leasePath := filepath.Join(p.dir, "clients.lock")
	if err := privatePath(leasePath, false); err != nil {
		return "", nil, err
	}
	clients := flock.New(leasePath, flock.SetPermissions(0600))
	message := "Profile migration is up to date."
	if mode == Rollback || j == nil || j.Phase != complete {
		if ok, err := clients.TryLock(); err != nil || !ok {
			return "", nil, errClients
		}
		message, err = p.transition(j, mode)
		_ = clients.Close()
		if err != nil {
			return "", nil, err
		}
	} else if !automatic {
		if _, _, err := p.inspect(); err != nil {
			return "", nil, err
		}
	}
	if !automatic {
		return message, nil, nil
	}
	if err := clients.RLock(); err != nil {
		return "", nil, errClients
	}
	return message, func() { _ = clients.Close() }, nil
}

func (p *profile) transition(j *journal, mode Mode) (string, error) {
	if mode == Rollback || j != nil && j.Phase == restoring {
		if err := p.rollback(j); err != nil {
			return "", err
		}
		if mode != Rollback {
			return "", errPaused
		}
		return "Rolled back the profile. Earlier inline credentials may be present again. Run herald migrate to upgrade again.", nil
	}
	cfg, db, err := p.inspect()
	if err != nil {
		return "", err
	}
	if j == nil || j.Phase == rolledBack {
		j, err = p.begin(db)
		if err != nil {
			return "", err
		}
	}
	if err := p.upgrade(j, cfg, db); err != nil {
		return "", err
	}
	return "Profile migrated and verified. Review sharing permissions in Settings before enabling optional services.", nil
}

func (p *profile) begin(db string) (*journal, error) {
	raw, err := os.ReadFile(p.path)
	if err != nil {
		return nil, errConfig
	}
	id, err := config.MigrationIdentity(p.path, raw)
	if err != nil {
		return nil, errConfig
	}
	p.key, err = config.MigrationCipher(p.path, true)
	if err != nil {
		return nil, errKey
	}
	j := &journal{Before: raw, BeforeID: id, Database: db}
	if db != "" {
		j.Backup = filepath.Join(p.dir, "cache-"+rand.Text()+".db")
		j.OriginalDB, err = cache.MigrationSnapshot(db, j.Backup)
		if err != nil {
			return nil, errCache
		}
	}
	if err := p.save(j, backedUp); err != nil {
		return nil, err
	}
	// Confirm that recovery works through the same key lookup as a restart.
	p.key = nil
	return p.read()
}

func (p *profile) matches(data []byte, identity [32]byte) bool {
	disk, err := os.ReadFile(p.path)
	if err != nil || !bytes.Equal(disk, data) {
		return false
	}
	id, err := config.MigrationIdentity(p.path, disk)
	return err == nil && id == identity
}

func (j *journal) verifyBackup() error {
	if j.Database != "" {
		digest, err := cache.MigrationDigest(j.Backup)
		if err != nil || digest != j.OriginalDB {
			return errJournal
		}
	}
	return nil
}

func (p *profile) upgrade(j *journal, cfg *config.Config, db string) error {
	if db != j.Database {
		return errChanged
	}
	if err := j.verifyBackup(); err != nil {
		return err
	}
	original := p.matches(j.Before, j.BeforeID)
	if !original && (j.Phase != ready || !p.matches(j.After, j.AfterID)) {
		return errChanged
	}
	if j.Phase == backedUp {
		missing := cfg.Cache.DatabasePath == ""
		var err error
		j.After, err = cfg.StageMigration(p.path)
		if err != nil {
			return errConfig
		}
		if missing {
			j.Generated = cfg.Cache.DatabasePath
		}
		j.AfterID, err = config.MigrationIdentity(p.path, j.After)
		if err != nil {
			return errConfig
		}
		if err := p.save(j, staged); err != nil {
			return err
		}
	}
	if j.Phase != staged && j.Phase != ready {
		return errJournal
	}
	// A crash or a locked credential store may invalidate a staged reference.
	// Validate it before publishing either the schema or the new profile.
	if id, err := config.MigrationIdentity(p.path, j.After); err != nil || id != j.AfterID {
		return errConfig
	}
	if db != "" {
		installed, err := cache.MigrationDigest(db)
		if j.Phase != ready || err != nil || installed != j.UpgradedDB {
			if !original {
				return errChanged
			}
			// Only a verified original may be staged. A failed or interrupted
			// install can never turn an unrelated live DB into a rollback baseline.
			err = cache.MigrationInstall(db, j.Backup, j.OriginalDB, func(next string) error {
				j.UpgradedDB = next
				return p.save(j, ready)
			})
			if err != nil {
				return errCache
			}
		}
	} else if j.Phase != ready {
		if err := p.save(j, ready); err != nil {
			return err
		}
	}
	if original {
		if !p.matches(j.Before, j.BeforeID) {
			return errChanged
		}
		if err := publish(p.path, j.After); err != nil {
			return err
		}
	}
	if !p.matches(j.After, j.AfterID) {
		return errChanged
	}
	return p.save(j, complete)
}

func (p *profile) rollback(j *journal) error {
	if j.Phase == rolledBack {
		return nil
	}
	if err := j.verifyBackup(); err != nil {
		return err
	}
	old := p.matches(j.Before, j.BeforeID)
	if !old || j.Phase == complete {
		if !p.matches(j.After, j.AfterID) {
			return errChanged
		}
	}
	if id, err := config.MigrationIdentity(p.path, j.Before); err != nil || id != j.BeforeID {
		return errChanged
	}
	if j.Generated != "" {
		if exists, err := cache.MigrationInspect(j.Generated); err != nil || exists {
			return errors.New("rollback would detach a newly created cache; preserve its data and configured path before recovery")
		}
	}
	restoreCache := false
	if j.UpgradedDB != "" {
		digest, err := cache.MigrationDigest(j.Database)
		if err != nil {
			return errChanged
		}
		switch {
		case digest == j.UpgradedDB:
			restoreCache = digest != j.OriginalDB
		case digest == j.OriginalDB && (j.Phase == restoring || j.Phase == ready):
			// Already restored, or the prepared cache rename never happened.
		default:
			return errChanged
		}
	}
	if err := p.save(j, restoring); err != nil {
		return err
	}
	if restoreCache {
		if cache.MigrationRestore(j.Database, j.Backup, j.OriginalDB) != nil {
			return errCache
		}
	}
	if !old {
		if err := publish(p.path, j.Before); err != nil {
			return err
		}
	}
	if !p.matches(j.Before, j.BeforeID) {
		return errChanged
	}
	return p.save(j, rolledBack)
}
