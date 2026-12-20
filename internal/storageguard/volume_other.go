//go:build !darwin && !linux

package storageguard

import "os"

func protectedVolume(os.FileInfo) bool { return false }
