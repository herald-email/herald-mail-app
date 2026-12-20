package daemon

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"

	"github.com/gofrs/flock"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
)

// WritePID writes the current process PID to the given file, creating parent
// directories as needed.
func WritePID(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("pidfile: create dir: %w", err)
	}
	lock := flock.New(path+".lock", flock.SetPermissions(0o600))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Close()
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	name := filepath.Base(path)
	if pid, err := readPID(root, name); err == nil {
		if processRunning(pid) {
			return errors.New("a daemon already owns this PID file")
		}
		if err := root.Remove(name); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintln(f, os.Getpid()); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// ReadPID reads and returns the PID stored in path.
func ReadPID(path string) (int, error) {
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return 0, err
	}
	defer root.Close()
	return readPID(root, filepath.Base(path))
}

func readPID(root *os.Root, name string) (int, error) {
	f, err := daemonapi.OpenPrivateRecord(root, name)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	const maxPIDBytes = 64
	data, err := io.ReadAll(io.LimitReader(f, maxPIDBytes+1))
	if err != nil {
		return 0, err
	}
	// PIDs are passed to the OS as signed 32-bit values. Never truncate
	// a larger integer or accept a valid prefix of an oversized record.
	pid, err := strconv.ParseInt(strings.TrimSpace(string(data)), 10, 32)
	if err != nil || pid <= 1 || len(data) > maxPIDBytes {
		return 0, errors.New("pidfile: invalid pid")
	}
	return int(pid), nil
}

// RemovePID deletes the pid file, ignoring "not found" errors.
func RemovePID(path string) error {
	err := os.Remove(path)
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// IsRunning is the migration interlock. Only a missing file or a verified
// stale PID is evidence that the old daemon is stopped. An unsafe or unreadable
// record must block migration without using its contents to signal a process.
func IsRunning(path string) bool {
	pid, err := ReadPID(path)
	if err != nil {
		return !os.IsNotExist(err)
	}
	return processRunning(pid)
}

func processRunning(pid int) bool {
	proc, err := os.FindProcess(pid)
	if err != nil {
		return false
	}
	// On Unix, FindProcess always succeeds; send signal 0 to check liveness.
	return proc.Signal(syscall.Signal(0)) == nil
}
