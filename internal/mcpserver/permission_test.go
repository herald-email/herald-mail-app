package mcpserver

import (
	"context"
	"github.com/mark3labs/mcp-go/mcp"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestMCPConsentReadOnlyDeniesEffects(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	cfg.GrantSharing(false, false, true)
	s := newMCPServerWithConfig(c, nil, cfg)
	for i, tc := range []struct {
		tool string
		args map[string]any
	}{
		{"send_email", map[string]any{}}, {"delete_email", map[string]any{}}, {"update_calendar_event", map[string]any{}},
		{"get_attachment", map[string]any{"dest_path": "unused"}}, {"add_rule", map[string]any{}}, {"run_cleanup_rules", map[string]any{}},
	} {
		result := callVirtualLabTool(t, s, 100+i, tc.tool, tc.args)
		if !strings.Contains(result, "MCP write access") {
			t.Errorf("%s reached the handler without write consent", tc.tool)
		}
	}
}

func TestMCPConsentActionNeedsIndependentReview(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	s := newMCPServerWithConfig(c, nil, cfg)
	for i, name := range []string{"send_email", "delete_calendar_event", "bulk_delete", "run_cleanup_rules", "get_attachment"} {
		got := callVirtualLabTool(t, s, 50+i, name, map[string]any{"dest_path": "synthetic"})
		if !strings.Contains(got, "local approval") {
			t.Errorf("%s reached handler before local approval", name)
		}
	}
}

func TestMCPReviewIsLocalAndChecksRevocationAfterApproval(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	cfg.MCPApprovalCommand = filepath.Join(t.TempDir(), "review")
	cfg.GrantSharingPermissions(false, false, true, true)
	if err := os.WriteFile(cfg.MCPApprovalCommand, []byte("#!/bin/sh\n[ -z \"$HERALD_TOKEN_STORE_KEY\" ] && [ $# -eq 0 ] && grep -q 'synthetic-review-target'\n"), 0700); err != nil {
		t.Fatal(err)
	}
	s := newMCPServerWithConfig(c, nil, cfg)
	if got := callVirtualLabTool(t, s, 1, "send_email", map[string]any{"to": "synthetic-review-target"}); strings.Contains(got, "local approval") {
		t.Fatal("approved request rejected")
	}
	if got := callVirtualLabTool(t, s, 2, "send_email", map[string]any{"confirm": true}); !strings.Contains(got, "local approval") {
		t.Fatal("approval reused or client self-approved")
	}
	s = newMCPServerWithReview(c, nil, cfg, nil, func(context.Context, *config.Config, mcp.CallToolRequest) bool {
		cfg.GrantSharing(false, false, true)
		return true
	})
	if got := callVirtualLabTool(t, s, 3, "send_email", map[string]any{}); !strings.Contains(got, "local approval") {
		t.Fatal("dispatched after revocation")
	}
}
