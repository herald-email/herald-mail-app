package memory

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

// Only the configured vault or memory directory is trusted. Use the same
// root for creating parents and opening the file, including after preview.
// The volume check remains necessary because a root can span mounts.
func openRootedFile(dir, name string, flags int) (*os.File, error) {
	if !filepath.IsLocal(name) {
		return nil, os.ErrInvalid
	}
	if err := storageguard.Check(filepath.Join(dir, name)); err != nil {
		return nil, err
	}
	create := flags&os.O_CREATE != 0
	if create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	if create {
		if err := root.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			return nil, err
		}
	}
	// Do not follow a linked note or state file, even to another record
	// within the same root. Exclusive creates already reject existing files.
	if flags&os.O_EXCL == 0 {
		info, err := root.Lstat(name)
		if err != nil && !(create && errors.Is(err, os.ErrNotExist)) {
			return nil, err
		}
		if info != nil && !info.Mode().IsRegular() {
			return nil, errors.New("expected a regular note or memory file")
		}
	}
	// A link or file swap can occur after Lstat. Opening with O_TRUNC
	// would damage the other file before we could validate the handle.
	file, err := root.OpenFile(name, flags&^os.O_TRUNC|rootedNonblock, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err == nil {
		var entry os.FileInfo
		entry, err = root.Lstat(name)
		if err == nil && (!info.Mode().IsRegular() || !os.SameFile(info, entry) || !singleFileLink(file, info)) {
			err = errors.New("note or memory file is linked, changed or not regular")
		}
	}
	if err == nil && flags&os.O_TRUNC != 0 {
		err = file.Truncate(0)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func readRootedFile(dir, name string) ([]byte, time.Time, error) {
	file, err := openRootedFile(dir, name, os.O_RDONLY)
	if err != nil {
		return nil, time.Time{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	data, err := io.ReadAll(file)
	return data, info.ModTime(), err
}

func writeRootedFile(dir, name string, data []byte) error {
	file, err := openRootedFile(dir, name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC)
	if err != nil {
		return err
	}
	_, err = file.Write(data)
	return errors.Join(err, file.Close())
}
