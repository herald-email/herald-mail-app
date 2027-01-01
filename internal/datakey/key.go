// Package datakey loads the per-path keys that protect Herald mailbox data.
package datakey

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
)

const (
	tokenStoreKeyEnv  = "HERALD_TOKEN_STORE_KEY"
	mailboxKeyService = "Herald Mailbox Data" // #nosec G101 -- Public keyring service name.
)

var keyringSet = keyring.Set
var keyringGet = keyring.Get

// Key returns the 32-byte key for a persisted data file or directory.
// Interactive hosts store a random key in the OS credential store. Headless
// hosts derive a distinct key from HERALD_TOKEN_STORE_KEY. A lookup never
// replaces a missing key when create is false.
func Key(scope, path string, create bool) ([]byte, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	sum := sha256.Sum256([]byte(absolute + "\x00herald-data-v1:" + scope))
	id := hex.EncodeToString(sum[:])
	if v := os.Getenv(tokenStoreKeyEnv); v != "" {
		master, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(master) != 32 {
			return nil, errors.New("HERALD_TOKEN_STORE_KEY must be a base64 encoded 32-byte key supplied by your secret manager")
		}
		return hkdf.Key(sha256.New, master, nil, "Herald data "+scope+" "+id, 32)
	}
	text, err := keyringGet(mailboxKeyService, id)
	if create && errors.Is(err, keyring.ErrNotFound) {
		fresh := make([]byte, 32)
		if _, err := rand.Read(fresh); err != nil {
			return nil, err
		}
		if err := keyringSet(mailboxKeyService, id, base64.StdEncoding.EncodeToString(fresh)); err != nil {
			return nil, fmt.Errorf("cannot store mailbox data key in OS credential store: %w; unlock your keychain or configure %s for headless use", err, tokenStoreKeyEnv)
		}
		text, err = keyringGet(mailboxKeyService, id)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot unlock mailbox data key: %w; unlock your OS credential store or supply the original %s", err, tokenStoreKeyEnv)
	}
	key, err := base64.StdEncoding.DecodeString(text)
	if err != nil || len(key) != 32 {
		return nil, errors.New("invalid mailbox data key")
	}
	return key, nil
}

// SQLCipherKey formats a raw key for the SQLite driver.
func SQLCipherKey(key []byte) (string, error) {
	if len(key) != 32 {
		return "", errors.New("mailbox data key must be 32 bytes")
	}
	return "x'" + hex.EncodeToString(key) + "'", nil
}
