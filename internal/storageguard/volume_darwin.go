package storageguard

import (
	"context"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
)

// FileVault status describes the startup volume, not external disks. Require
// the destination to belong to the startup Data volume as well.
func protectedVolume(info os.FileInfo) bool {
	data, err := os.Stat("/System/Volumes/Data")
	if err != nil {
		return false
	}
	return info.Sys().(*syscall.Stat_t).Dev == data.Sys().(*syscall.Stat_t).Dev && fileVaultOn()
}

// Query once per process. Only accept a completed, enabled state. Transitional
// states include additional lines and do not qualify.
var fileVaultOn = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/fdesetup", "status")
	cmd.Env = []string{"LC_ALL=C", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	return fileVaultEnabled(out, err)
})
