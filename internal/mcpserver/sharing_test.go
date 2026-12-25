package mcpserver

import (
	"context"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
	"strings"
	"testing"
)

func newConsentedTestMCPServer(c *cache.Cache, classifier ai.AIClient) *server.MCPServer {
	return newConsentedTestMCPWithDaemon(c, classifier, nil)
}

func newConsentedTestMCPWithDaemon(c *cache.Cache, classifier ai.AIClient, daemon *daemonConnection) *server.MCPServer {
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	return newMCPServerWithReview(c, classifier, cfg, daemon, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true })
}
func TestMCPConsentBlocksPrivateDataAndRevokes(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	s := newMCPServerWithConfig(c, nil, cfg)
	denied := callVirtualLabTool(t, s, 1, "list_recent_emails", map[string]any{"folder": "INBOX", "limit": 5})
	if !strings.Contains(denied, "needs consent") {
		t.Fatal("MCP read allowed before consent")
	}
	cfg.GrantSharing(false, false, true)
	allowed := callVirtualLabTool(t, s, 2, "list_recent_emails", map[string]any{"folder": "INBOX", "limit": 5})
	if strings.Contains(allowed, "needs consent") {
		t.Fatal("MCP grant not effective")
	}
	cfg.GrantSharing(false, false, false)
	denied = callVirtualLabTool(t, s, 3, "list_calendar_events", map[string]any{})
	if !strings.Contains(denied, "needs consent") {
		t.Fatalf("MCP calendar gate missing: %s", denied)
	}
}

func TestMCPGoogleReviewHoldPrecedesReadEvenWithConsent(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{Sources: []config.SourceConfig{{ID: "synthetic-google", Kind: "mail", Provider: "gmail"}}}
	cfg.GrantSharingPermissions(true, true, true, true)
	s := newMCPServerWithConfig(c, nil, cfg)
	got := callVirtualLabTool(t, s, 1, "list_recent_emails", map[string]any{"folder": "INBOX"})
	if !strings.Contains(got, "Google data processing is on hold") {
		t.Fatalf("MCP read escaped Google review hold: %s", got)
	}
}
