package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/gofrs/flock"
)

// ServiceRef contains a store kind and a random slot name. Unlike an OAuth
// reference, it is resolved relative to the profile, never a caller-chosen ID.
const serviceMarker = "herald-services-v1"

type serviceSlot struct {
	name, scope string
	value       *string
	command     bool
}

func (c *Config) serviceSlots() []serviceSlot {
	effective := *c
	effective.ApplyVendorPreset()
	url := c.OpenAI.BaseURL
	if url == "" {
		url = "https://api.openai.com/v1"
	}
	slots := []serviceSlot{}
	add := func(name string, value *string, command bool, dest ...any) {
		scope, _ := json.Marshal(dest)
		slots = append(slots, serviceSlot{name, googleDigest(string(scope)), value, command})
	}
	add("mail", &c.Credentials.Password, c.Credentials.PasswordCommand != nil, c.Credentials.Username, effective.Server, effective.SMTP)
	add("openai", &c.OpenAI.APIKey, false, url)
	add("embedding", &c.Semantic.OpenAIAPIKey, false, c.EmbeddingEndpoint())
	add("claude", &c.Claude.APIKey, false, "anthropic")
	provider, endpoint := c.AgentDestination()
	add("agent", &c.AI.Agent.APIKey, false, provider, endpoint)
	for i := range c.Sources {
		s := &c.Sources[i]
		prefix := fmt.Sprintf("%d:%s:", i, s.ID)
		add(prefix+"mail", &s.Credentials.Password, s.Credentials.PasswordCommand != nil, s.Provider, s.Credentials.Username, s.IMAP, s.SMTP)
		add(prefix+"caldav", &s.CalDAV.Password, false, s.CalDAV.Username, s.CalDAV.URL)
	}
	return slots
}

type serviceValue struct{ Scope, Value string }
type serviceBundle map[string]serviceValue

func resolveServiceRef(path, ref string) (string, error) {
	kind, slot, ok := strings.Cut(ref, ":")
	if !ok || len(slot) < 26 || strings.Trim(slot, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" || (kind != "encrypted" && kind != "keyring") {
		return "", errors.New("invalid protected service reference")
	}
	id, err := tokenStoreID(path, serviceMarker+":"+slot)
	if err != nil {
		return "", err
	}
	return kind + ":" + id, nil
}

func readServiceBundle(path, ref string) (serviceBundle, error) {
	if ref == "" {
		return serviceBundle{}, nil
	}
	resolved, err := resolveServiceRef(path, ref)
	if err != nil {
		return nil, err
	}
	pair, err := readStoredPair(path, resolved)
	var bundle serviceBundle
	if err != nil || pair.Refresh != serviceMarker || json.Unmarshal([]byte(pair.Access), &bundle) != nil || bundle == nil {
		return nil, errors.New("cannot unlock service credentials; check your OS credential store or HERALD_TOKEN_STORE_KEY")
	}
	return bundle, nil
}

func (c *Config) hydrateServices(path string) (bool, error) {
	bundle, err := readServiceBundle(path, c.ServiceRef)
	if err != nil {
		return false, err
	}
	migrate := false
	for _, s := range c.serviceSlots() {
		v, exists := bundle[s.name]
		delete(bundle, s.name)
		if *s.value != "" || s.command {
			migrate = migrate || *s.value != "" || exists
			continue
		}
		if !exists {
			continue
		}
		if v.Scope != s.scope {
			return false, errors.New("service destination changed; supply credentials for the new destination")
		}
		*s.value = v.Value
	}
	return migrate || len(bundle) > 0, nil
}

// Each update writes a fresh slot before publishing the reference by atomic
// rename. Unchanged background saves never rotate or rewrite the credential.
func (c *Config) protectServices(path string) error {
	old, err := readServiceBundle(path, c.ServiceRef)
	if err != nil {
		return err
	}
	next := serviceBundle{}
	for _, s := range c.serviceSlots() {
		if *s.value == "" {
			continue
		}
		if s.command {
			return errors.New("use either a password command or a service password")
		}
		next[s.name] = serviceValue{s.scope, *s.value}
		*s.value = ""
	}
	if len(next) == 0 {
		c.ServiceRef = ""
		return nil
	}
	if len(old) == len(next) {
		same := true
		for k, v := range next {
			if old[k] != v {
				same = false
				break
			}
		}
		if same {
			return nil
		}
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	slot := rand.Text()
	ref, err := storeTokens(path, serviceMarker+":"+slot, string(raw), serviceMarker)
	if err != nil {
		return errors.New("cannot protect service credentials; unlock your OS credential store or configure HERALD_TOKEN_STORE_KEY")
	}
	kind, _, _ := strings.Cut(ref, ":")
	c.ServiceRef = kind + ":" + slot
	return nil
}

func deleteServiceBundle(path, ref string) error {
	if ref == "" {
		return nil
	}
	resolved, err := resolveServiceRef(path, ref)
	if err != nil {
		return err
	}
	return (googleCleanupEntry{Ref: resolved}).delete(path)
}

// Run with the profile lock held. Profile replacement is the commit point.
// A locked store or a failed second rename must leave a durable retry, never
// report a rollback that would keep the old account running.
func (c *Config) retireServiceBundles(path string) {
	if len(c.PendingServiceCleanup) == 0 {
		return
	}
	var remaining []string
	for _, ref := range c.PendingServiceCleanup {
		if ref == c.ServiceRef {
			continue
		}
		if err := deleteServiceBundle(path, ref); err != nil {
			remaining = append(remaining, ref)
		}
	}
	if len(remaining) == len(c.PendingServiceCleanup) {
		return
	}
	saved := c.PendingServiceCleanup
	c.PendingServiceCleanup = remaining
	if err := writeProtectedConfig(path, c); err != nil {
		c.PendingServiceCleanup = saved // already missing slots are safe to retry
	}
}

func (c *Config) retryServiceCleanup(path string) {
	lock := flock.New(path+".lock", flock.SetPermissions(0600))
	if err := lock.Lock(); err != nil {
		return
	}
	defer lock.Close()
	// Reload under the lock. Never rewrite the hydrated copy from Load.
	disk, err := readProtectedConfig(path)
	if err != nil || disk.ServiceRef != c.ServiceRef {
		return
	}
	disk.retireServiceBundles(path)
	c.PendingServiceCleanup = disk.PendingServiceCleanup
}

func (c *Config) writeWithServices(path string, protected *Config) error {
	// Always preserve retries from the locked disk snapshot. Caller copies
	// can predate the last successful retry or contain a stale queue.
	protected.PendingServiceCleanup = nil
	if disk, err := readProtectedConfig(path); err == nil {
		protected.PendingServiceCleanup = disk.PendingServiceCleanup
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := protected.protectServices(path); err != nil {
		return err
	}
	old := c.ServiceRef
	if old != "" && old != protected.ServiceRef {
		protected.PendingServiceCleanup = append(protected.PendingServiceCleanup, old)
	}
	if err := writeProtectedConfig(path, protected); err != nil {
		if old != protected.ServiceRef {
			err = errors.Join(err, deleteServiceBundle(path, protected.ServiceRef))
		}
		return err
	}
	if old != protected.ServiceRef {
		c.ServiceRef = protected.ServiceRef
	}
	protected.retireServiceBundles(path)
	return nil
}
