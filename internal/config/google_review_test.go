package config

import (
	"encoding/json"
	"gopkg.in/yaml.v3"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestGoogleReviewRequiresCurrentDecisionAndConsent(t *testing.T) {
	cfg := &Config{Sources: []SourceConfig{{ID: "g", Kind: "mail", Provider: "gmail", AccountID: "google"}, {ID: "p", Kind: "mail", Provider: "imap", AccountID: "personal"}}}
	cfg.applyDefaults()
	cfg.GrantSharingPermissions(true, true, true, true)
	cfg.sharingPath = filepath.Join(t.TempDir(), "profile.yaml")
	// Directly exercise the review boundary; normal CheckSharing also requires consent.
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("unreviewed mixed profile allowed")
	}
	decision := GoogleReviewDecision{Fingerprint: cfg.GoogleReviewFingerprint("ai"), Evidence: "synthetic-review", Expires: time.Now().Add(time.Hour)}
	write := func(d GoogleReviewDecision) {
		t.Helper()
		raw, err := json.Marshal(map[string]GoogleReviewDecision{"ai": d})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(cfg.sharingPath+GoogleReviewFileSuffix, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(decision)
	if err := cfg.CheckGoogleDataReview("ai"); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckGoogleDataReview("background") == nil || cfg.CheckGoogleDataReview("mcp") == nil {
		t.Fatal("one decision inherited by different purpose")
	}
	cfg.Ollama.Model = "different"
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("model change inherited decision")
	}
	cfg.Ollama.Model = "gemma3:4b"
	decision.Fingerprint = cfg.GoogleReviewFingerprint("ai")
	decision.Expires = time.Now().Add(-time.Hour)
	write(decision)
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("expired decision accepted")
	}
}

func TestGoogleReviewNonGoogleAndRetainedProfile(t *testing.T) {
	cfg := &Config{Sources: []SourceConfig{{Provider: "imap"}}}
	if err := cfg.CheckGoogleDataReview("ai"); err != nil {
		t.Fatal(err)
	}
	cfg.GoogleDataReviewRequired = true
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("retained Google data lost review requirement")
	}
}

func TestGoogleReviewLivePolicyChange(t *testing.T) {
	cfg := &Config{Sources: []SourceConfig{{ID: "g", Kind: "mail", Provider: "gmail", AccountID: "google"}}}
	cfg.applyDefaults()
	cfg.GrantSharingPermissions(true, false, true, false)
	cfg.sharingPath = filepath.Join(t.TempDir(), "profile.yaml")
	persist := func(next *Config) {
		t.Helper()
		raw, err := yaml.Marshal(next)
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(cfg.sharingPath, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	persist(cfg)
	path := cfg.sharingPath + GoogleReviewFileSuffix
	decision := GoogleReviewDecision{Fingerprint: cfg.GoogleReviewFingerprint("ai"), Evidence: "synthetic-approval", Expires: time.Now().Add(time.Hour)}
	raw, _ := json.Marshal(map[string]GoogleReviewDecision{"ai": decision})
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckSharing("ai"); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckSharing("mcp") == nil {
		t.Fatal("MCP inherited AI review")
	}
	next := *cfg
	next.Ollama.Model = "changed-model"
	persist(&next)
	if cfg.CheckSharing("ai") == nil {
		t.Fatal("running request accepted changed deployment")
	}
	persist(cfg)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckSharing("ai") == nil {
		t.Fatal("running request accepted withdrawn review")
	}
}

func TestGoogleReviewRetainsHoldOnSourceRemoval(t *testing.T) {
	cfg, path := disconnectFixture(t)
	next := *cfg
	next.Sources = []SourceConfig{{ID: "new-mail", Kind: "mail", Provider: "imap", AccountID: "new", Credentials: CredentialsConfig{Username: "fixture@example.test"}}}
	next.syncLegacyFieldsFromFirstMailSource()
	next.GoogleDataReviewRequired = false // simulate an older settings snapshot
	if err := next.Save(path); err != nil {
		t.Fatal(err)
	}
	disk, err := readProtectedConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if !disk.GoogleDataReviewRequired || !disk.RequiresGoogleDataReview() {
		t.Fatal("removing Google sources cleared retained-data hold")
	}
}

func TestGoogleReviewKimiRequiresContractAndCredentialBinding(t *testing.T) {
	cfg := &Config{Sources: []SourceConfig{{Provider: "gmail"}}}
	cfg.applyDefaults()
	cfg.AI.Agent.Provider = "kimi"
	cfg.sharingPath = filepath.Join(t.TempDir(), "profile.yaml")
	decision := GoogleReviewDecision{Fingerprint: cfg.GoogleReviewFingerprint("ai"), Evidence: "synthetic deployment approval", Expires: time.Now().Add(time.Hour)}
	write := func() {
		t.Helper()
		raw, _ := json.Marshal(map[string]GoogleReviewDecision{"ai": decision})
		if err := os.WriteFile(cfg.sharingPath+GoogleReviewFileSuffix, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("standard Kimi terms authorized")
	}
	decision.ContractEvidence = "synthetic binding agreement"
	write()
	if err := cfg.CheckGoogleDataReview("ai"); err != nil {
		t.Fatal(err)
	}
	cfg.ServiceRef = "replacement-service-reference"
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("credential rotation inherited approval")
	}
}

func TestGoogleReviewKimiHostRequiresContractWhenProviderRenamed(t *testing.T) {
	cfg := &Config{Sources: []SourceConfig{{Provider: "gmail"}}}
	cfg.applyDefaults()
	cfg.AI.Provider = "openai"
	cfg.OpenAI.BaseURL = "https://api.moonshot.ai/v1"
	cfg.AI.Agent.Provider = "openai"
	cfg.AI.Agent.BaseURL = "https://api.moonshot.ai/v1"
	cfg.sharingPath = filepath.Join(t.TempDir(), "profile.yaml")
	decision := GoogleReviewDecision{Fingerprint: cfg.GoogleReviewFingerprint("ai"), Evidence: "synthetic deployment approval", Expires: time.Now().Add(time.Hour)}
	raw, _ := json.Marshal(map[string]GoogleReviewDecision{"ai": decision})
	if err := os.WriteFile(cfg.sharingPath+GoogleReviewFileSuffix, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if cfg.CheckGoogleDataReview("ai") == nil {
		t.Fatal("Moonshot host authorized without contract evidence")
	}
	decision.ContractEvidence = "synthetic binding agreement"
	raw, _ = json.Marshal(map[string]GoogleReviewDecision{"ai": decision})
	if err := os.WriteFile(cfg.sharingPath+GoogleReviewFileSuffix, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := cfg.CheckGoogleDataReview("ai"); err != nil {
		t.Fatal(err)
	}
}
