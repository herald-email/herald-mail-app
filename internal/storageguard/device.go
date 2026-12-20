package storageguard

import (
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
)

func fileVaultEnabled(output []byte, err error) bool {
	return err == nil && strings.TrimSpace(string(output)) == "FileVault is On."
}

// Linux device-mapper publishes a CRYPT-LUKS UUID for an unlocked LUKS
// mapping. A composite device above LUKS is protected only if every backing
// device is protected. Unknown, cyclic and partial topologies fail closed.
func protectedDevice(node string, depth int) bool {
	if depth > 16 {
		return false
	}
	data, err := os.ReadFile(filepath.Join(node, "dm", "uuid"))
	if err == nil {
		uuid := strings.TrimSpace(string(data))
		if strings.HasPrefix(uuid, "CRYPT-LUKS1-") || strings.HasPrefix(uuid, "CRYPT-LUKS2-") {
			id, _, ok := strings.Cut(uuid[len("CRYPT-LUKS2-"):], "-")
			_, err := hex.DecodeString(id)
			return ok && len(id) == 32 && err == nil
		}
	}
	dir := filepath.Join(node, "slaves")
	children, err := os.ReadDir(dir)
	if err != nil || len(children) == 0 {
		return false
	}
	for _, child := range children {
		if !protectedDevice(filepath.Join(dir, child.Name()), depth+1) {
			return false
		}
	}
	return true
}
