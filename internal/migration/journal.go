package migration

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

const version = 1

type phase string

const (
	backedUp   phase = "backed_up"
	staged     phase = "staged"
	ready      phase = "ready"
	complete   phase = "complete"
	restoring  phase = "restoring"
	rolledBack phase = "rolled_back"
)

// The journal also holds the immutable original. It never stores plaintext
// profiles or raw credential hashes outside the authenticated envelope.
type journal struct {
	Phase                  phase
	Before, After          []byte
	BeforeID, AfterID      [32]byte
	Database, Backup       string
	Generated              string
	OriginalDB, UpgradedDB string
}
type envelope struct {
	Version int    `json:"version"`
	Data    []byte `json:"data"`
}
type profile struct {
	path, dir string
	key       cipher.AEAD
}

var (
	errStorage = errors.New("verify the private profile, cache and recovery paths on protected storage")
	errJournal = errors.New("cannot verify migration backup or version; restore the original recovery directory and credential key")
	errKey     = errors.New("unlock the OS credential store or supply the original HERALD_TOKEN_STORE_KEY")
	errChanged = errors.New("profile or cache changed since migration; refusing to overwrite newer data")
	errPersist = errors.New("cannot save private migration files; check permissions and available space, then retry")
)

func privatePath(path string, directory bool) error {
	if err := storageguard.Check(path); err != nil {
		return errStorage
	}
	info, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil || info.Mode().Perm()&0077 != 0 || info.IsDir() != directory || (!directory && !info.Mode().IsRegular()) {
		return errStorage
	}
	if st, ok := info.Sys().(*syscall.Stat_t); !ok || int(st.Uid) != os.Geteuid() {
		return errStorage
	}
	return nil
}

func (p *profile) statePath() string { return filepath.Join(p.dir, "state.json") }

func (p *profile) read() (*journal, error) {
	if err := privatePath(p.statePath(), false); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p.statePath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	var wrapper envelope
	if err != nil || json.Unmarshal(data, &wrapper) != nil || wrapper.Version != version {
		return nil, errJournal
	}
	if p.key == nil {
		p.key, err = config.MigrationCipher(p.path, false)
		if err != nil {
			return nil, errKey
		}
	}
	n := p.key.NonceSize()
	if len(wrapper.Data) < n+p.key.Overhead() {
		return nil, errJournal
	}
	raw, err := p.key.Open(nil, wrapper.Data[:n], wrapper.Data[n:], []byte(p.path))
	var j journal
	if err != nil || json.Unmarshal(raw, &j) != nil || len(j.Before) == 0 {
		return nil, errJournal
	}
	switch j.Phase {
	case backedUp, staged, ready, complete, restoring, rolledBack:
	default:
		return nil, errJournal
	}
	return &j, nil
}

func (p *profile) save(j *journal, next phase) error {
	j.Phase = next
	raw, err := json.Marshal(j)
	if err != nil {
		return errPersist
	}
	nonce := make([]byte, p.key.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return errPersist
	}
	sealed := p.key.Seal(nonce, nonce, raw, []byte(p.path))
	blob, err := json.Marshal(envelope{version, sealed})
	if err != nil {
		return errPersist
	}
	return publish(p.statePath(), blob)
}

// Publish only complete, synced files. A crash on either side of the rename
// leaves an old or a new version the coordinator can identify unambiguously.
func publish(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, ".herald-migration-*")
	if err != nil {
		return errPersist
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if errors.Join(err, f.Sync(), f.Close()) != nil {
		return errPersist
	}
	if os.Rename(f.Name(), path) != nil {
		return errPersist
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.OpenInRoot(dir, ".")
	if err != nil {
		return errPersist
	}
	if errors.Join(d.Sync(), d.Close()) != nil {
		return errPersist
	}
	return nil
}
