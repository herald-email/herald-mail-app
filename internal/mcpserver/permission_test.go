package mcpserver

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/mark3labs/mcp-go/mcp"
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

func TestRemoteGrantPermitsScopedDraftWithoutGeneralWriteConsent(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	cfg.GrantSharing(false, false, true)
	s := newMCPServerWithProfile(c, nil, cfg, nil, func(context.Context, *config.Config, mcp.CallToolRequest) bool {
		return false
	}, "", remoteServerOptions()...)
	ctx := context.WithValue(context.Background(), remoteIdentityKey{}, remoteIdentity{
		clientID: "assistant", subject: "owner", scopes: map[string]bool{"mail:read": true, "mail:draft": true},
	})
	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_draft","arguments":{"to":"test@example.test","subject":"test","body":"test"}}}`)
	raw, err := json.Marshal(s.HandleMessage(ctx, request))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "MCP write access") || strings.Contains(string(raw), "local approval") {
		t.Fatalf("explicit remote draft grant blocked by general mutation policy: %s", raw)
	}
	stdio := newMCPServerWithConfig(c, nil, cfg)
	raw, err = json.Marshal(stdio.HandleMessage(context.Background(), request))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "MCP write access") {
		t.Fatalf("unauthenticated draft call bypassed policy: %s", raw)
	}
}

func TestRemoteDraftGrantStillRequiresGoogleWriteReview(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{GoogleDataReviewRequired: true}
	cfg.Credentials.Username = "synthetic@example.test"
	cfg.Credentials.Password = "synthetic-password"
	cfg.Server.Host = "imap.example.test"
	cfg.Server.Port = 993
	cfg.GrantSharing(false, false, true)
	profile := filepath.Join(t.TempDir(), "profile.yaml")
	if err := cfg.Save(profile); err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(profile)
	if err != nil {
		t.Fatal(err)
	}
	decisions := map[string]config.GoogleReviewDecision{
		"mcp": {Fingerprint: loaded.GoogleReviewFingerprint("mcp"), Evidence: "synthetic-read-review", Expires: time.Now().Add(time.Hour)},
	}
	writeReview := func() {
		t.Helper()
		raw, err := json.Marshal(decisions)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(profile+config.GoogleReviewFileSuffix, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeReview()
	if err := loaded.CheckSharing("mcp"); err != nil {
		t.Fatalf("read review did not establish the prerequisite: %v", err)
	}
	s := newMCPServerWithProfile(c, nil, loaded, nil, nil, profile, remoteServerOptions()...)
	ctx := context.WithValue(t.Context(), remoteIdentityKey{}, remoteIdentity{
		clientID: "assistant", subject: "owner", scopes: map[string]bool{"mail:read": true, "mail:draft": true},
	})
	request := []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"save_draft","arguments":{"to":"example@test.invalid","subject":"Test","body":"Test"}}}`)
	raw, err := json.Marshal(s.HandleMessage(ctx, request))
	if err != nil || !strings.Contains(string(raw), "Google data processing is on hold") {
		t.Fatalf("remote draft escaped Google write review: %s (%v)", raw, err)
	}
	decisions["mcp_write"] = config.GoogleReviewDecision{
		Fingerprint: loaded.GoogleReviewFingerprint("mcp_write"), Evidence: "synthetic-draft-review", Expires: time.Now().Add(time.Hour),
	}
	writeReview()
	raw, err = json.Marshal(s.HandleMessage(ctx, request))
	if err != nil || strings.Contains(string(raw), "Google data processing is on hold") || !strings.Contains(string(raw), "daemon not running") {
		t.Fatalf("current independent review did not reach draft handler: %s (%v)", raw, err)
	}
}
