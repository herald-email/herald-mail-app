//go:build unix

package memory

import (
	"os"
	"syscall"
)

// Avoid waiting on a FIFO substituted just before open.
const rootedNonblock = syscall.O_NONBLOCK

func singleFileLink(_ *os.File, info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Nlink == 1
}
