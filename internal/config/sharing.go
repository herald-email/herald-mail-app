package config

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"gopkg.in/yaml.v3"
)

// Grants are versioned fingerprints, not a default-on feature switch. Changing
// accounts or recipients invalidates them and requires another affirmative choice.
type SharingConfig struct {
	// A fresh revision distinguishes explicit decisions even when the
	// permission set returns to the same value between two saves.
	Revision   string `yaml:"revision,omitempty"`
	AI         string `yaml:"ai,omitempty"`
	Background string `yaml:"background,omitempty"`
	MCP        string `yaml:"mcp,omitempty"`
	MCPWrite   string `yaml:"mcp_write,omitempty"`
}

func valueOr(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return strings.TrimSpace(value)
}

func (c *Config) aiRecipients() (string, error) {
	provider := strings.ToLower(valueOr(c.AI.Provider, "ollama"))
	chat := valueOr(c.Ollama.Host, aipolicy.Ollama)
	switch provider {
	case "openai":
		chat = valueOr(c.OpenAI.BaseURL, aipolicy.OpenAI)
	case "claude", "anthropic":
		chat = aipolicy.Anthropic
	case "disabled":
		chat = "disabled"
	case "ollama":
	default:
		return "", fmt.Errorf("unsupported AI provider")
	}
	embed := valueOr(c.EmbeddingEndpoint(), aipolicy.Ollama)
	agentProvider, agentURL := c.AgentDestination()
	switch agentProvider {
	case "openai", "claude", "anthropic", "kimi", "fireworks", "ollama", "disabled":
	default:
		return "", fmt.Errorf("unsupported AI agent provider")
	}
	if provider != "disabled" {
		for _, endpoint := range []string{chat, embed, agentURL} {
			if err := aipolicy.Validate(endpoint); err != nil {
				return "", err
			}
		}
	}
	return fmt.Sprintf("Chat (%s): %s\nEmbeddings (%s): %s\nAgent (%s): %s", provider, chat, c.EffectiveEmbeddingProvider(), embed, agentProvider, agentURL), nil
}

// ValidateAIRecipients checks exactly the endpoints shown when granting consent.
func (c *Config) ValidateAIRecipients() error {
	_, err := c.aiRecipients()
	return err
}

func (c *Config) SharingRecipients() string {
	recipients, err := c.aiRecipients()
	if err != nil {
		return err.Error()
	}
	return recipients
}

// Select identity fields only. Copying the live Config or a whole source
// would read tokens and calendar state while background workers update them.
func (c *Config) sharingSources() []SourceConfig {
	var identities []SourceConfig
	if len(c.Sources) == 0 {
		var profile Config
		profile.Credentials.Username = c.Credentials.Username
		profile.Server.Host = c.Server.Host
		profile.Gmail.Email = c.Gmail.Email
		if c.Gmail.TokenRef != "" || c.Gmail.RefreshToken != "" {
			profile.Gmail.TokenRef = "present"
		}
		return profile.NormalizedSources()
	}
	for i := range c.Sources {
		s := &c.Sources[i]
		id := SourceConfig{ID: s.ID, Kind: s.Kind, Provider: s.Provider, AccountID: s.AccountID}
		id.Google.Email = s.Google.Email
		id.Credentials.Username = s.Credentials.Username
		id.CalDAV.Username = s.CalDAV.Username
		id.CalDAV.URL = s.CalDAV.URL
		id.IMAP.Host = s.IMAP.Host
		identities = append(identities, id)
	}
	return normalizeExplicitSources(identities, "")
}

// SharingRecipientOrigins displays destinations without embedded credentials. User info, paths and query strings may contain secrets.
func (cfg Config) SharingRecipientOrigins() string {
	for _, field := range []*string{&cfg.OpenAI.BaseURL, &cfg.Ollama.Host, &cfg.AI.Agent.BaseURL, &cfg.Semantic.OpenAIBaseURL, &cfg.Semantic.OllamaHost} {
		if strings.TrimSpace(*field) == "" {
			continue
		}
		u, err := url.Parse(strings.TrimSpace(*field))
		if err != nil || u.Hostname() == "" {
			*field = "(invalid endpoint)"
		} else {
			*field = u.Scheme + "://" + u.Host
		}
	}
	return cfg.SharingRecipients()
}

func (c *Config) SharingFingerprint(kind string) string {
	accounts := []string{}
	for _, s := range c.sharingSources() {
		identity, _ := json.Marshal([]string{s.ID, s.Kind, s.Provider, s.AccountID, s.Google.Email, s.Credentials.Username, s.CalDAV.Username, s.CalDAV.URL, s.IMAP.Host})
		accounts = append(accounts, string(identity))
	}
	sort.Strings(accounts)
	recipients := "attached MCP clients (read)"
	if kind == "mcp_write" {
		recipients = "attached MCP clients (actions): " + c.MCPApprovalCommand
	}
	if kind != "mcp" && kind != "mcp_write" {
		recipients = c.SharingRecipients()
	}
	raw, _ := json.Marshal([]any{"herald-sharing-v2", kind, accounts, recipients})
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// GrantSharing grants at most read access to attached MCP clients.
func (c *Config) GrantSharing(ai, background, mcp bool) {
	c.GrantSharingPermissions(ai, background, mcp, false)
}

func (c *Config) GrantSharingPermissions(ai, background, mcp, write bool) {
	c.Sharing = SharingConfig{Revision: rand.Text()}
	ai = ai && c.ValidateAIRecipients() == nil
	if ai {
		c.Sharing.AI = c.SharingFingerprint("ai")
	}
	if ai && background {
		c.Sharing.Background = c.SharingFingerprint("background")
	}
	if mcp {
		c.Sharing.MCP = c.SharingFingerprint("mcp")
		if write {
			c.Sharing.MCPWrite = c.SharingFingerprint("mcp_write")
		}
	}
}

// SetMCPSharing changes read access only; revoking reads revokes actions too.
func (c *Config) SetMCPSharing(allow bool) {
	preserveWrite := c.sharingAllowed("mcp_write")
	c.Sharing.Revision = rand.Text()
	if !allow {
		c.Sharing.MCP, c.Sharing.MCPWrite = "", ""
		return
	}
	c.Sharing.MCP = c.SharingFingerprint("mcp")
	if !preserveWrite {
		c.Sharing.MCPWrite = ""
	}
}

func (c *Config) sharingAllowed(kind string) bool {
	if c == nil {
		return false
	}
	if kind != "mcp" && kind != "mcp_write" && c.ValidateAIRecipients() != nil {
		return false
	}
	grant := ""
	switch kind {
	case "ai":
		grant = c.Sharing.AI
	case "background":
		grant = c.Sharing.Background
	case "mcp":
		grant = c.Sharing.MCP
	case "mcp_write":
		if !c.sharingAllowed("mcp") {
			return false
		}
		grant = c.Sharing.MCPWrite
	}
	return grant != "" && grant == c.SharingFingerprint(kind)
}

// sharingForSave runs under the config file lock. Only an explicit consent
// decision may replace the current policy. Background writers keep the policy
// on disk, even if their copy predates a revocation or a narrower grant.
func (c *Config) sharingForSave(path string) (SharingConfig, error) {
	var latest Config
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) && c.sharingPath == "" {
		return c.Sharing, nil
	}
	if err != nil {
		return SharingConfig{}, fmt.Errorf("read current sharing policy: %w", err)
	}
	if err := yaml.Unmarshal(data, &latest); err != nil {
		return SharingConfig{}, fmt.Errorf("cannot verify current sharing policy, check the configuration file")
	}
	if c.ServiceRef != latest.ServiceRef {
		return SharingConfig{}, fmt.Errorf("service credentials changed, reload before saving")
	}
	latest.ApplyVendorPreset()
	latest.applyDefaults()
	if c.sharingScope != "" && (c.sharingScope != latest.SharingFingerprint("ai") || c.MCPApprovalCommand != latest.MCPApprovalCommand) {
		return SharingConfig{}, fmt.Errorf("accounts or recipients changed in another session, reload before saving")
	}
	if c.Sharing != c.sharingBase {
		if latest.Sharing != c.sharingBase {
			return SharingConfig{}, fmt.Errorf("sharing settings changed in another session, reload before saving")
		}
		return c.Sharing, nil
	}
	// An obsolete fingerprint must not become valid again when an address or
	// account changes back. Invalidate only the affected permissions.
	policy := latest.Sharing
	if !latest.sharingAllowed("ai") || policy.AI != c.SharingFingerprint("ai") {
		policy.AI, policy.Background = "", ""
	}
	if !latest.sharingAllowed("background") || policy.Background != c.SharingFingerprint("background") {
		policy.Background = ""
	}
	if !latest.sharingAllowed("mcp") || policy.MCP != c.SharingFingerprint("mcp") {
		policy.MCP = ""
	}
	if policy.MCP == "" || !latest.sharingAllowed("mcp_write") || policy.MCPWrite != c.SharingFingerprint("mcp_write") {
		policy.MCPWrite = ""
	}
	return policy, nil
}

// CheckSharing also observes revocation from another Herald process. The loaded
// client must still match the newly saved recipients before using private data.
func (c *Config) CheckSharing(kind string) error {
	denied := func() error {
		if kind == "mcp" {
			return fmt.Errorf("MCP access needs consent. Run 'herald settings mcp' with the same config, or press Shift+S in Herald and open Settings > MCP access. Review access before choosing Allow and Save")
		}
		return fmt.Errorf("%s data sharing needs consent: open Settings > AI, review recipients, and explicitly allow sharing", kind)
	}
	if !c.sharingAllowed(kind) {
		return denied()
	}
	if err := c.CheckGoogleDataReview(kind); err != nil {
		return err
	}
	if c.sharingPath != "" {
		data, err := os.ReadFile(c.sharingPath)
		if err != nil {
			return denied()
		}
		var latest Config
		if yaml.Unmarshal(data, &latest) != nil {
			return denied()
		}
		latest.ApplyVendorPreset()
		latest.applyDefaults()
		if !latest.sharingAllowed(kind) || latest.SharingFingerprint(kind) != c.SharingFingerprint(kind) {
			return denied()
		}
		if err := latest.googleReviewAt(c.sharingPath, kind); err != nil {
			return err
		}
		if (latest.RequiresGoogleDataReview() || c.RequiresGoogleDataReview()) && latest.GoogleReviewFingerprint(kind) != c.GoogleReviewFingerprint(kind) {
			return errGoogleReview
		}
	}
	return nil
}

// SharingAccounts describes the combined scope used by cross-folder retrieval.
// Clients must not silently narrow the displayed set to the focused account.
func (c *Config) SharingAccounts() string {
	var accounts []string
	for _, s := range c.sharingSources() {
		label := valueOr(sourceAddress(s), valueOr(s.AccountID, s.ID))
		accounts = append(accounts, strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, label)+" ("+s.Kind+")")
	}
	if len(accounts) == 0 {
		return "all configured accounts"
	}
	return strings.Join(accounts, ", ")
}

// AgentDestination resolves the endpoint used by both consent and credential storage.
func (c *Config) AgentDestination() (string, string) {
	agentProvider := strings.ToLower(valueOr(c.AI.Agent.Provider, strings.ToLower(valueOr(c.AI.Provider, "ollama"))))
	agentURL := strings.TrimSpace(c.AI.Agent.BaseURL)
	if agentURL == "" {
		switch agentProvider {
		case "openai":
			agentURL = valueOr(c.OpenAI.BaseURL, aipolicy.OpenAI)
		case "anthropic", "claude":
			agentURL = aipolicy.Anthropic
		case "kimi":
			agentURL = aipolicy.Kimi
		case "fireworks":
			agentURL = aipolicy.Fireworks
		default:
			agentURL = valueOr(c.Ollama.Host, aipolicy.Ollama)
		}
	}
	return agentProvider, agentURL
}
