package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"

	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"
)

// MigrationCipher protects recovery records with a separate, profile-bound
// key. A lookup must never replace a missing or locked recovery key.
func MigrationCipher(path string, create bool) (cipher.AEAD, error) {
	id, err := tokenStoreID(path, "profile recovery v1")
	if err != nil {
		return nil, err
	}
	var key []byte
	if v := os.Getenv(TokenStoreKeyEnv); v != "" {
		master, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(master) != 32 {
			return nil, errors.New("invalid headless credential key")
		}
		key, err = hkdf.Key(sha256.New, master, nil, "Herald recovery "+id, 32)
		if err != nil {
			return nil, err
		}
	} else {
		const service = "Herald Profile Recovery"
		text, err := keyringGet(service, id)
		if create && errors.Is(err, keyring.ErrNotFound) {
			fresh := make([]byte, 32)
			if _, err := rand.Read(fresh); err != nil {
				return nil, err
			}
			if err := keyringSet(service, id, base64.StdEncoding.EncodeToString(fresh)); err != nil {
				return nil, err
			}
			text, err = keyringGet(service, id)
		}
		if err != nil {
			return nil, err
		}
		key, err = base64.StdEncoding.DecodeString(text)
		if err != nil || len(key) != 32 {
			return nil, errors.New("invalid recovery key")
		}
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// MigrationIdentity covers resolved credentials as well as settings, so a
// token rotated in the store without a YAML edit also invalidates rollback.
// References themselves change during migration and are checked separately
// by comparing the exact on-disk YAML with the saved version.
func MigrationIdentity(path string, data []byte) ([32]byte, error) {
	cfg, _, err := decodeProfile(path, data)
	if err != nil {
		return [32]byte{}, err
	}
	return cfg.migrationIdentity()
}

func (c Config) migrationIdentity() ([32]byte, error) {
	c.ServiceRef = ""
	c.Gmail.TokenRef = ""
	c.Sources = append([]SourceConfig(nil), c.Sources...)
	for i := range c.Sources {
		c.Sources[i].Google.TokenRef = ""
	}
	data, err := yaml.Marshal(c)
	if err != nil {
		return [32]byte{}, err
	}
	return sha256.Sum256(data), nil
}

// StageMigration writes new credential slots only after the recoverable
// original has been saved. Never retire references needed by the old client.
// The caller holds the config lock and publishes these bytes atomically.
func (c *Config) StageMigration(path string) ([]byte, error) {
	if c.Cache.DatabasePath == "" {
		db, err := DefaultCacheCandidate(path)
		if err != nil {
			return nil, err
		}
		if err := os.MkdirAll(filepath.Dir(db), 0700); err != nil {
			return nil, err
		}
		c.Cache.DatabasePath = db
	}
	expected, err := c.migrationIdentity()
	if err != nil {
		return nil, err
	}
	protected, err := c.protectOAuthCopy(path, true)
	if err != nil {
		return nil, err
	}
	if err := protected.protectServices(path); err != nil {
		return nil, err
	}
	data, err := yaml.Marshal(protected)
	if err != nil {
		return nil, err
	}
	check, legacy, err := decodeProfile(path, data)
	if err != nil || legacy {
		return nil, errors.New("cannot verify protected profile")
	}
	actual, err := check.migrationIdentity()
	if err != nil || expected != actual {
		return nil, errors.New("profile changed while protecting credentials")
	}
	return data, nil
}
