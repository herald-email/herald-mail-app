//go:build unix

package daemonapi

import (
	"fmt"
	"os"
	"syscall"
)

const privateReadFlags = os.O_RDONLY | syscall.O_NONBLOCK

func checkPrivate(path string, kind os.FileMode) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !privateInfo(info, kind) {
		return fmt.Errorf("daemon requires an owner-only path of the expected type: %s", path)
	}
	return nil
}

func privateInfo(info os.FileInfo, kind os.FileMode) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Type() == kind && info.Mode().Perm()&0o077 == 0
}

func privateRecord(info os.FileInfo) bool {
	return privateInfo(info, 0) && info.Sys().(*syscall.Stat_t).Nlink == 1
}
