// Package testenv is imported exclusively by *_test.go files. Synthetic test
// databases need no encrypted host volume and must never use a real keychain.
package testenv

import (
	"crypto/rand"
	"encoding/base64"
	"os"
	"testing"
)

func init() {
	if !testing.Testing() {
		panic("testenv must only be imported by test binaries")
	}
	// Also covers external Herald binaries launched from synthetic mail tests.
	if err := os.Setenv("HERALD_DISABLE_APPLE_CONTACTS", "1"); err != nil {
		panic(err)
	}
	if err := os.Setenv("HERALD_ALLOW_UNVERIFIED_STORAGE", "1"); err != nil {
		panic(err)
	}
	if os.Getenv("HERALD_TOKEN_STORE_KEY") == "" && os.Getenv("HERALD_LIVE_KEYCHAIN_TEST") != "1" {
		var key [32]byte
		rand.Read(key[:])
		if err := os.Setenv("HERALD_TOKEN_STORE_KEY", base64.StdEncoding.EncodeToString(key[:])); err != nil {
			panic(err)
		}
	}
}
