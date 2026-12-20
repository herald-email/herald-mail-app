//go:build unix

package daemonapi

import (
	"fmt"
	"os"
	"syscall"
)

func checkPrivate(path string, kind os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || int(stat.Uid) != os.Geteuid() || info.Mode().Type() != kind || info.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("daemon requires an owner-only path of the expected type: %s", path)
	}
	return nil
}
