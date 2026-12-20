package storageguard

import (
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func protectedVolume(info os.FileInfo) bool {
	dev := uint64(info.Sys().(*syscall.Stat_t).Dev)
	node := fmt.Sprintf("/sys/dev/block/%d:%d", unix.Major(dev), unix.Minor(dev))
	return protectedDevice(node, 0)
}
