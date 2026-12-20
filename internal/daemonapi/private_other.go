//go:build !unix

package daemonapi

import (
	"errors"
	"os"
)

func checkPrivate(path string, kind os.FileMode) error {
	return errors.New("daemon requires support for private Unix file permissions")
}

const privateReadFlags = os.O_RDONLY

func privateRecord(os.FileInfo) bool { return false }
