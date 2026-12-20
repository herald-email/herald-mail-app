//go:build !unix && !windows

package memory

import "os"

const rootedNonblock = 0

// Other platforms have no portable descriptor link count.
func singleFileLink(*os.File, os.FileInfo) bool { return true }
