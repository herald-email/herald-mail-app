package config

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/gofrs/flock"
	"github.com/zalando/go-keyring"
	"gopkg.in/yaml.v3"
)

// Cleanup is saved atomically with the profile. It contains references to
// already-protected credentials, never copies of access or refresh tokens.
type googleCleanupEntry struct {
	Ref       string `yaml:"ref"`
	Owner     string `yaml:"owner,omitempty"`
	Slot      string `yaml:"slot"`
	LocalOnly bool   `yaml:"local_only,omitempty"`
}

func googleDigest(s string) string {
	if s == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func googleOwner(email string) string {
	return googleDigest(strings.ToLower(strings.TrimSpace(email)))
}

// Changing the Google identity in the same source slot must not overwrite
// the old grant before it can be retired.
func googleSlot(slot, email string) string {
	return "google:" + googleDigest(slot) + ":" + googleOwner(email)
}

func (c *Config) googleEntries(path string) []googleCleanupEntry {
	var entries []googleCleanupEntry
	add := func(slot, email, ref string) {
		if ref == "" {
			return
		}
		id, _ := tokenStoreID(path, slot)
		if !strings.HasSuffix(ref, ":"+id) {
			slot = googleSlot(slot, email)
		} // migrate pre-disconnect IDs
		entries = append(entries, googleCleanupEntry{Ref: ref, Owner: googleOwner(email), Slot: slot})
	}
	for i, s := range c.Sources {
		add(fmt.Sprintf("source:%s:%d", s.ID, i), s.Google.Email, s.Google.TokenRef)
	}
	add("legacy-gmail", c.Gmail.Email, c.Gmail.TokenRef)
	return entries
}

func readProtectedConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var disk Config
	if err := yaml.Unmarshal(data, &disk); err != nil {
		return nil, errors.New("cannot read credential references")
	}
	return &disk, nil
}

// Run under the profile lock. A stale in-memory copy must not resurrect
// already-completed work or discard a retry from another Herald process.
func (c *Config) queueGoogleCleanup(path string) error {
	c.PendingGoogleCleanup = nil
	old, err := readProtectedConfig(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	owners := map[string]bool{}
	for _, entry := range c.googleEntries(path) {
		seen[entry.Ref] = true
		if entry.Owner != "" {
			owners[entry.Owner] = true
		}
	}
	for _, entry := range append(old.PendingGoogleCleanup, old.googleEntries(path)...) {
		if seen[entry.Ref] {
			continue
		}
		seen[entry.Ref] = true
		// A later removal of the still-linked service owns its own revocation.
		entry.LocalOnly = entry.LocalOnly || owners[entry.Owner]
		c.PendingGoogleCleanup = append(c.PendingGoogleCleanup, entry)
	}
	return nil
}

func (e googleCleanupEntry) delete(path string) error {
	kind, id, _ := strings.Cut(e.Ref, ":")
	var err error
	switch kind {
	case "encrypted":
		err = os.Remove(filepath.Join(path+".tokens", id))
	case "keyring":
		err = keyringDelete(tokenService, id)
	default:
		return errors.New("invalid token store")
	}
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, keyring.ErrNotFound) {
		return nil
	}
	return err
}

// RetryGoogleDisconnect rechecks the latest profile before revoking. The
// short, bounded revocation runs under the same lock as Save so a concurrent
// sign-in cannot publish a new grant between this check and the network call.
func RetryGoogleDisconnect(ctx context.Context, path string, revoke func(context.Context, string) error) error {
	lock := flock.New(path+".lock", flock.SetPermissions(0600))
	if err := lock.Lock(); err != nil {
		return err
	}
	defer lock.Close()
	disk, err := readProtectedConfig(path)
	if err != nil {
		return err
	}
	if len(disk.PendingGoogleCleanup) == 0 {
		return nil
	}
	refs, owners, linked := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, entry := range disk.googleEntries(path) {
		refs[entry.Ref] = true
		if entry.Owner != "" {
			owners[entry.Owner] = true
		}
		pair, err := readTokens(path, entry.Ref)
		if err != nil {
			return errors.New("cannot verify active Google credentials")
		}
		linked[pair.Access], linked[pair.Refresh] = true, true
	}
	delete(linked, "")
	attempted := map[string]bool{}
	var pending []googleCleanupEntry
	for _, entry := range disk.PendingGoogleCleanup {
		if refs[entry.Ref] {
			continue
		}
		// Never delete an arbitrary keyring entry taken from editable YAML.
		expected, err := tokenStoreID(path, entry.Slot)
		kind, id, ok := strings.Cut(entry.Ref, ":")
		if err != nil || !ok || id != expected || (kind != "encrypted" && kind != "keyring") || (!strings.HasPrefix(entry.Slot, "google:") && !strings.HasPrefix(entry.Slot, "source:") && entry.Slot != "legacy-gmail") {
			return errors.New("invalid pending Google credential reference")
		}
		if !entry.LocalOnly && !owners[entry.Owner] {
			pair, err := readTokens(path, entry.Ref)
			if errors.Is(err, os.ErrNotExist) || errors.Is(err, keyring.ErrNotFound) {
				continue
			}
			if err != nil {
				pending = append(pending, entry)
				continue
			}
			token := pair.Refresh
			if token == "" {
				token = pair.Access
			}
			if token != "" && !linked[pair.Refresh] && !linked[pair.Access] && !attempted[token] {
				attempted[token] = true
				if err := revoke(ctx, token); err != nil {
					pending = append(pending, entry)
					continue
				}
			}
		}
		if err := entry.delete(path); err != nil {
			entry.LocalOnly = true
			pending = append(pending, entry)
		}
	}
	disk.PendingGoogleCleanup = pending
	if err := writeProtectedConfig(path, disk); err != nil {
		return err
	}
	if len(pending) > 0 {
		return errors.New("Google credential cleanup pending")
	}
	return nil
}
