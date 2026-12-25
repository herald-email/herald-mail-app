// Package storageguard checks OS-managed encryption at each private storage
// destination. Herald does not handle volume keys or re-encrypt files itself.
package storageguard

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const AcceptRiskEnv = "HERALD_ALLOW_UNVERIFIED_STORAGE"

var ErrUnverified = errors.New("cannot verify storage encryption")

// Check verifies the volume backing a path, including a destination that
// does not exist yet. The explicit risk acceptance never changes OS settings.
func Check(path string) error {
	return check(path, protectedVolume)
}

func check(path string, probe func(os.FileInfo) bool) error {
	if path != "" && os.Getenv(AcceptRiskEnv) == "1" {
		return nil
	}
	return verify(path, probe)
}

// Verify requires OS evidence even when normal startup has an explicit
// exception. A diagnostic must never mistake risk acceptance for encryption.
func Verify(path string) error {
	return verify(path, protectedVolume)
}

func verify(path string, probe func(os.FileInfo) bool) error {
	if path == "" {
		return errors.New("missing storage destination")
	}
	// Cleaning "link/../target" can change its meaning when link is a
	// symlink. Require unambiguous paths for the filesystem operations too.
	for _, part := range strings.Split(filepath.ToSlash(path), "/") {
		if part == ".." {
			return fmt.Errorf("%w: use a storage path without parent traversal", ErrUnverified)
		}
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return err
	}
	// Stat follows existing links, so a mount or symlink into another
	// volume is checked at its destination. Do not trust a dangling link.
	for {
		info, err := os.Stat(abs)
		if err == nil {
			if probe(info) {
				return nil
			}
			return fmt.Errorf("%w for %s. Use a FileVault or LUKS volume, or explicitly accept the risk with %s=1", ErrUnverified, abs, AcceptRiskEnv)
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if _, err := os.Lstat(abs); !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("%w for unavailable link %s", ErrUnverified, abs)
		}
		parent := filepath.Dir(abs)
		if parent == abs {
			return ErrUnverified
		}
		abs = parent
	}
}

// CreateTemp verifies the temp volume before allocating any private data.
func CreateTemp(pattern string) (*os.File, error) {
	dir := os.TempDir()
	if err := Check(dir); err != nil {
		return nil, err
	}
	return os.CreateTemp(dir, pattern)
}

// OpenRegular opens an operator-selected existing file inside its resolved
// parent directory. Check both the selected path and its target before reading.
func OpenRegular(path string) (*os.File, error) {
	if err := Check(path); err != nil {
		return nil, err
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if err := Check(resolved); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(filepath.Dir(resolved))
	if err != nil {
		return nil, err
	}
	defer root.Close()
	name := filepath.Base(resolved)
	entry, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !entry.Mode().IsRegular() {
		return nil, os.ErrInvalid
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(entry, info) {
		_ = file.Close()
		return nil, os.ErrInvalid
	}
	return file, nil
}
