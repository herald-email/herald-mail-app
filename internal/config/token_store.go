package config

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
	"github.com/zalando/go-keyring"
)

// Headless deployments may inject a 32-byte base64 key from their secret manager.
// The key is never written beside the encrypted tokens or into the configuration.
const TokenStoreKeyEnv = "HERALD_TOKEN_STORE_KEY"

var keyringSet = keyring.Set
var keyringGet = keyring.Get
var keyringDelete = keyring.Delete

const tokenService = "Herald OAuth" // #nosec G101 -- Public service name used to look up credentials in the OS keyring.

type tokenPair struct {
	Access  string
	Refresh string
}

func tokenCipher() (cipher.AEAD, error) {
	key, err := base64.StdEncoding.DecodeString(os.Getenv(TokenStoreKeyEnv))
	if err != nil || len(key) != 32 {
		return nil, errors.New("HERALD_TOKEN_STORE_KEY must be a base64 encoded 32-byte key supplied by your secret manager")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

func tokenStoreID(path, identity string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(absolute + "\x00" + identity))
	return hex.EncodeToString(sum[:]), nil
}

func storeTokens(path, identity, access, refresh string) (string, error) {
	id, err := tokenStoreID(path, identity)
	if err != nil {
		return "", err
	}
	data, err := json.Marshal(tokenPair{access, refresh})
	if err != nil {
		return "", err
	}
	if os.Getenv(TokenStoreKeyEnv) == "" {
		if err := keyringSet(tokenService, id, string(data)); err != nil {
			return "", fmt.Errorf("cannot store OAuth tokens in OS credential store: %w; unlock your keychain or configure %s for headless use", err, TokenStoreKeyEnv)
		}
		return "keyring:" + id, nil
	}
	aead, err := tokenCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	ciphertext := aead.Seal(nonce, nonce, data, []byte(id))
	dir := path + ".tokens"
	if err := storageguard.Check(dir); err != nil {
		return "", err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	f, err := os.CreateTemp(dir, ".token-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(ciphertext); err != nil {
		f.Close()
		return "", err
	}
	if err = f.Close(); err != nil {
		return "", err
	}
	if err = os.Rename(f.Name(), filepath.Join(dir, id)); err != nil {
		return "", err
	}
	return "encrypted:" + id, nil
}

func readTokens(path, ref string) (tokenPair, error) {
	pair, err := readStoredPair(path, ref)
	if pair.Refresh == serviceMarker {
		return tokenPair{}, errors.New("invalid OAuth credential type")
	}
	return pair, err
}

func readStoredPair(path, ref string) (tokenPair, error) {
	var pair tokenPair
	kind, id, ok := strings.Cut(ref, ":")
	raw, err := hex.DecodeString(id)
	if !ok || err != nil || len(raw) != 32 {
		return pair, errors.New("invalid OAuth token reference")
	}
	var data []byte
	switch kind {
	case "keyring":
		value, e := keyringGet(tokenService, id)
		err = e
		data = []byte(value)
	case "encrypted":
		var aead cipher.AEAD
		aead, err = tokenCipher()
		if err != nil {
			break
		}
		data, err = os.ReadFile(filepath.Join(path+".tokens", id))
		if err != nil {
			break
		}
		if len(data) < aead.NonceSize() {
			err = errors.New("truncated encrypted token store")
			break
		}
		data, err = aead.Open(nil, data[:aead.NonceSize()], data[aead.NonceSize():], []byte(id))
	default:
		err = errors.New("unsupported OAuth token store")
	}
	if err != nil {
		return pair, fmt.Errorf("cannot unlock OAuth tokens: %w", err)
	}
	if err = json.Unmarshal(data, &pair); err != nil {
		return pair, errors.New("invalid OAuth token data")
	}
	return pair, nil
}

func (c *Config) protectedCopy(path string) (*Config, error) {
	return c.protectOAuthCopy(path, false)
}

func (c *Config) protectOAuthCopy(path string, preserveExisting bool) (*Config, error) {
	copy := *c
	copy.Sources = append([]SourceConfig(nil), c.Sources...)
	protect := func(identity string, access, refresh, ref *string) error {
		if preserveExisting && *ref != "" {
			*access, *refresh = "", ""
			return nil
		}
		if *access == "" && *refresh == "" {
			*ref = ""
			return nil
		}
		stored, err := storeTokens(path, identity, *access, *refresh)
		if err != nil {
			return err
		}
		*ref = stored
		*access = ""
		*refresh = ""
		return nil
	}
	if err := protect(googleSlot("legacy-gmail", copy.Gmail.Email), &copy.Gmail.AccessToken, &copy.Gmail.RefreshToken, &copy.Gmail.TokenRef); err != nil {
		return nil, err
	}
	for i := range copy.Sources {
		s := &copy.Sources[i]
		if err := protect(googleSlot(fmt.Sprintf("source:%s:%d", s.ID, i), s.Google.Email), &s.Google.AccessToken, &s.Google.RefreshToken, &s.Google.TokenRef); err != nil {
			return nil, err
		}
	}
	return &copy, nil
}

func (c *Config) hydrateTokens(path string) (bool, error) {
	legacy := false
	hydrate := func(access, refresh *string, ref string) error {
		legacy = legacy || *access != "" || *refresh != ""
		if ref == "" {
			return nil
		}
		pair, err := readTokens(path, ref)
		if err != nil {
			return err
		}
		*access = pair.Access
		*refresh = pair.Refresh
		return nil
	}
	if err := hydrate(&c.Gmail.AccessToken, &c.Gmail.RefreshToken, c.Gmail.TokenRef); err != nil {
		return false, err
	}
	for i := range c.Sources {
		s := &c.Sources[i]
		if err := hydrate(&s.Google.AccessToken, &s.Google.RefreshToken, s.Google.TokenRef); err != nil {
			return false, err
		}
	}
	return legacy, nil
}

// Keys are independent of the source position so deleting a sibling cannot
// change the identity of the token being compared.
func (c *Config) googleVersions() map[string]string {
	versions := map[string]string{}
	for slot, g := range c.googleBySlot() {
		data, _ := json.Marshal([]string{g.AccessToken, g.RefreshToken, g.TokenExpiry})
		versions[slot] = googleDigest(string(data))
	}
	return versions
}

func (c *Config) googleBySlot() map[string]GoogleConfig {
	slots := map[string]GoogleConfig{}
	if c.Gmail.Email != "" || c.Gmail.TokenRef != "" || c.Gmail.RefreshToken != "" {
		slots[googleSlot("legacy-gmail", c.Gmail.Email)] = GoogleConfig{AccessToken: c.Gmail.AccessToken, RefreshToken: c.Gmail.RefreshToken, TokenExpiry: c.Gmail.TokenExpiry, TokenRef: c.Gmail.TokenRef}
	}
	for _, s := range c.Sources {
		if s.Google.Email != "" || s.Google.TokenRef != "" || s.Google.RefreshToken != "" {
			slots[googleSlot("source:"+s.ID, s.Google.Email)] = s.Google
		}
	}
	return slots
}

// Compare all grants before writing any slot. A stale settings edit may
// preserve a newer refresh, but two different refreshes require a reload.
func (c *Config) mergeGoogleUpdates(path string) (*Config, error) {
	if len(c.googleBase) == 0 {
		return c, nil
	}
	disk, err := readProtectedConfig(path)
	if err != nil {
		return nil, err
	}
	if _, err := disk.hydrateTokens(path); err != nil {
		return nil, err
	}
	latest := disk.googleVersions()
	values := disk.googleBySlot()
	merged := *c
	merged.Sources = append([]SourceConfig(nil), c.Sources...)
	for slot, want := range c.googleVersions() {
		before, ok := c.googleBase[slot]
		if !ok || latest[slot] == before || latest[slot] == want {
			continue
		}
		current, exists := values[slot]
		if !exists || before != want {
			return nil, errors.New("Google credentials changed in another session, reload before saving")
		}
		if slot == googleSlot("legacy-gmail", c.Gmail.Email) {
			merged.Gmail.AccessToken, merged.Gmail.RefreshToken, merged.Gmail.TokenExpiry = current.AccessToken, current.RefreshToken, current.TokenExpiry
			continue
		}
		for i := range merged.Sources {
			s := &merged.Sources[i]
			if slot == googleSlot("source:"+s.ID, s.Google.Email) {
				s.Google.AccessToken, s.Google.RefreshToken, s.Google.TokenExpiry = current.AccessToken, current.RefreshToken, current.TokenExpiry
			}
		}
	}
	return &merged, nil
}
