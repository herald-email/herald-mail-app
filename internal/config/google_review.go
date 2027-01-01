package config

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

const GoogleReviewFileSuffix = ".google-data-review.json"

var errGoogleReview = errors.New("Google data processing is on hold pending a current recipient review decision")

// GoogleReviewDecision records an operator/assessor decision. The evidence
// identifier references a private record; the file contains no credentials.
type GoogleReviewDecision struct {
	Fingerprint      string    `json:"fingerprint"`
	Evidence         string    `json:"evidence"`
	ContractEvidence string    `json:"contract_evidence,omitempty"`
	Expires          time.Time `json:"expires"`
}

// RequiresGoogleDataReview is intentionally profile-wide. Derived content may
// mix accounts and retained history, even after a source is disconnected.
func (c *Config) RequiresGoogleDataReview() bool {
	if c == nil {
		return false
	}
	if c.GoogleDataReviewRequired || c.Gmail.TokenRef != "" || c.Gmail.RefreshToken != "" {
		return true
	}
	for _, source := range c.sharingSources() {
		switch strings.ToLower(source.Provider) {
		case "gmail", "gmail_api", "google_calendar":
			return true
		}
	}
	return false
}

// GoogleReviewFingerprint identifies the review configuration without exposing
// credentials. ServiceRef changes whenever the protected credential bundle
// changes. All configured destinations are included for mixed-source processing.
func (c *Config) GoogleReviewFingerprint(kind string) string {
	agentProvider, agentURL := c.AgentDestination()
	raw, _ := json.Marshal([]any{"herald-google-review-v1", kind, c.SharingFingerprint("ai"), c.SharingFingerprint("mcp_write"), c.ServiceRef,
		valueOr(c.AI.Provider, "ollama"), valueOr(c.Ollama.Model, "gemma3:4b"), valueOr(c.OpenAI.Model, DefaultOpenAIModel), valueOr(c.Claude.Model, "claude-sonnet-4-6"), c.EffectiveEmbeddingModel(), agentProvider, agentURL, c.AI.Agent.Model, c.AI.Agent.ReasoningEffort})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func (c *Config) googleReviewAt(path, kind string) error {
	if !c.RequiresGoogleDataReview() {
		return nil
	}
	// External rule destinations require separate per-rule review; no blanket
	// automation decision can authorize arbitrary newly configured recipients.
	if path == "" || kind == "automation" {
		return errGoogleReview
	}
	switch kind {
	case "ai", "background", "mcp", "mcp_write":
	default:
		return errGoogleReview
	}
	path += GoogleReviewFileSuffix
	file, err := storageguard.OpenRegular(path)
	if err != nil {
		return errGoogleReview
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64*1024 || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		return errGoogleReview
	}
	data, err := io.ReadAll(io.LimitReader(file, 64*1024+1))
	if err != nil || len(data) > 64*1024 {
		return errGoogleReview
	}

	var decisions map[string]GoogleReviewDecision
	if json.Unmarshal(data, &decisions) != nil {
		return errGoogleReview
	}
	purposes := []string{kind}
	if kind == "background" {
		purposes = append(purposes, "ai")
	}
	if kind == "mcp_write" {
		purposes = append(purposes, "mcp")
	}
	now := time.Now()
	for _, purpose := range purposes {
		decision := decisions[purpose]
		if (purpose == "ai" || purpose == "background") && c.UsesKimiDestination() && strings.TrimSpace(decision.ContractEvidence) == "" {
			return errGoogleReview
		}
		if decision.Fingerprint != c.GoogleReviewFingerprint(purpose) || strings.TrimSpace(decision.Evidence) == "" || !decision.Expires.After(now) {
			return errGoogleReview
		}
	}

	return nil
}

// UsesKimiDestination reports whether chat, embeddings or the agent would send
// content to a Moonshot/Kimi API host. Standard OpenPlatform terms permit
// training and reuse unless a binding restriction is recorded separately.
func (c *Config) UsesKimiDestination() bool {
	if c == nil {
		return false
	}
	agentProvider, agentURL := c.AgentDestination()
	if agentProvider == "kimi" || kimiAPIHost(agentURL) {
		return true
	}
	provider := strings.ToLower(valueOr(c.AI.Provider, "ollama"))
	chat := valueOr(c.Ollama.Host, "")
	switch provider {
	case "openai":
		chat = valueOr(c.OpenAI.BaseURL, "")
	case "claude", "anthropic":
		chat = ""
	}
	return kimiAPIHost(chat) || kimiAPIHost(c.EmbeddingEndpoint())
}

func kimiAPIHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "api.moonshot.ai" || strings.HasSuffix(host, ".moonshot.ai")
}

// CheckGoogleDataReview is independent of consent and rechecks the decision
// file each time. No network calls or assessor approvals are made here.
func (c *Config) CheckGoogleDataReview(kind string) error {
	return c.googleReviewAt(c.sharingPath, kind)
}

// CheckGoogleExternalAutomation holds unreviewed rule exports even if the
// current worker was constructed before Google was linked in another session.
func (c *Config) CheckGoogleExternalAutomation() error {
	if c.RequiresGoogleDataReview() {
		return errGoogleReview
	}
	if c.sharingPath != "" {
		latest, err := readProtectedConfig(c.sharingPath)
		if err != nil || latest.RequiresGoogleDataReview() {
			return errGoogleReview
		}
	}
	return nil
}
