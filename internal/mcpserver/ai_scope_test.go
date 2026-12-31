package mcpserver

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
)

type recordingAI struct {
	ai.AIClient
	inputs []string
	after  func()
}

func (f *recordingAI) Chat(m []ai.ChatMessage) (string, error) {
	b, _ := json.Marshal(m)
	f.inputs = append(f.inputs, string(b))
	if f.after != nil {
		f.after()
	}
	return `["item"]`, nil
}

func (f *recordingAI) Classify(sender, subject string) (ai.Category, error) {
	f.inputs = append(f.inputs, sender+" "+subject)
	if f.after != nil {
		f.after()
	}
	return "work", nil
}

func TestAICopyAdmission(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	for _, s := range []string{"a", "b"} {
		cfg.Sources = append(cfg.Sources, config.SourceConfig{ID: s, AccountID: s, Kind: "mail", Provider: "imap"})
	}
	cfg.GrantSharingPermissions(true, false, true, true)
	var selected models.MessageRef
	for i, key := range []string{"a", "b", "b"} {
		folder := "INBOX"
		if i == 2 {
			folder = "Archive"
		}
		e := &models.EmailData{MessageID: "shared", SourceID: models.SourceID(key), AccountID: models.AccountID(key), Folder: folder, UID: uint32(i + 1), UIDValidity: 11, Sender: key + folder, Subject: "meeting"}
		if err := c.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
		if err := c.CacheBodyTextByRef(e.MessageRef(), "payload"+key+folder); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			selected = e.MessageRef()
		}
	}
	f := &recordingAI{}
	s := newMCPServerWithProfile(c, f, cfg, nil, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }, "")
	for _, tool := range []string{"summarise_email", "extract_action_items", "draft_reply", "classify_email", "summarise_thread"} {
		for _, bad := range []map[string]any{{}, {"source_id": "other"}, {"source_id": "b", "folder": "INBOX", "uid_validity": 10}, {"source_id": "b", "account_id": "a"}, {"source_id": 42}} {
			bad["message_id"] = "shared"
			bad["subject"] = "meeting"
			before, err := c.MembershipClassifications("INBOX")
			if err != nil {
				t.Fatal(err)
			}
			f.inputs = nil
			got := callVirtualLabTool(t, s, 1, tool, bad)
			cats, err := c.MembershipClassifications("INBOX")
			if err != nil || len(f.inputs) != 0 || !strings.Contains(got, `"isError":true`) || len(cats) != len(before) {
				t.Errorf("%s admitted invalid selection", tool)
			}
		}
		catsBefore, err := c.MembershipClassifications("INBOX")
		if err != nil {
			t.Fatal(err)
		}
		f.inputs = nil
		args := map[string]any{"message_id": "shared", "subject": "meeting", "source_id": "b", "account_id": "b", "folder": "INBOX", "local_id": selected.LocalID, "uid": 2, "uid_validity": 11}
		got := callVirtualLabTool(t, s, 2, tool, args)
		if tool != "classify_email" {
			catsAfter, err := c.MembershipClassifications("INBOX")
			if err != nil || len(catsAfter) != len(catsBefore) {
				t.Errorf("%s wrote a classification", tool)
			}
		}
		want := "payloadbINBOX"
		if tool == "classify_email" {
			want = "bINBOX meeting"
		}
		if len(f.inputs) != 1 || !strings.Contains(f.inputs[0], want) || strings.Contains(f.inputs[0], "payloada") || strings.Contains(f.inputs[0], "Archive") {
			t.Errorf("%s wrong copy %s", tool, got)
		}
	}
	cats, err := c.MembershipClassifications("INBOX")
	if err != nil || len(cats) != 1 || cats[selected.LocalID] != "work" {
		t.Error("wrong classification target", err)
	}
	f.after = func() { cfg.GrantSharingPermissions(false, false, true, false) }
	if got := callVirtualLabTool(t, s, 3, "classify_email", map[string]any{"message_id": "shared", "local_id": selected.LocalID}); !strings.Contains(got, `"isError":true`) {
		t.Error("accepted revoked write")
	}
}

func TestAIRechecksCopyAfterInference(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	e := &models.EmailData{MessageID: "recheck", Folder: "INBOX", Sender: "sender", Subject: "subject", UID: 4, UIDValidity: 8}
	if err := c.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	stored, err := c.ResolveUniqueRef(models.MessageRef{MessageID: "recheck"})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CacheBodyTextByRef(stored.MessageRef(), "authorized-copy-body"); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(true, false, true, true)
	review := func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }

	revoke := &recordingAI{after: func() { cfg.GrantSharingPermissions(false, false, true, false) }}
	s := newMCPServerWithProfile(c, revoke, cfg, nil, review, "")
	for i, tool := range []string{"summarise_email", "extract_action_items", "draft_reply", "summarise_thread"} {
		cfg.GrantSharingPermissions(true, false, true, true)
		revoke.inputs = nil
		args := map[string]any{"message_id": "recheck", "subject": "subject"}
		got := callVirtualLabTool(t, s, i+1, tool, args)
		if len(revoke.inputs) != 1 || strings.Contains(got, "authorized-copy-body") || !strings.Contains(got, `"isError":true`) {
			t.Errorf("%s returned a result after sharing was revoked", tool)
		}
	}

	cfg.GrantSharingPermissions(true, false, true, true)
	replace := &recordingAI{after: func() {
		_ = c.CacheBodyTextByRef(stored.MessageRef(), "replaced-copy-body")
	}}
	s = newMCPServerWithProfile(c, replace, cfg, nil, review, "")
	got := callVirtualLabTool(t, s, 9, "summarise_email", map[string]any{"message_id": "recheck"})
	if strings.Contains(got, "authorized-copy-body") || strings.Contains(got, "replaced-copy-body") || !strings.Contains(got, `"isError":true`) {
		t.Fatal("summary used a body that no longer matched the selected copy")
	}
	if err := c.CacheBodyTextByRef(stored.MessageRef(), "authorized-copy-body"); err != nil {
		t.Fatal(err)
	}
	replace.after = nil
	ok := callVirtualLabTool(t, s, 10, "summarise_email", map[string]any{"message_id": "recheck"})
	if strings.Contains(ok, `"isError":true`) || !strings.Contains(ok, "item") {
		t.Fatal("approved summary did not complete")
	}
}

func TestAttachmentOutcomes(t *testing.T) {
	for _, state := range []string{"screened", "unsupported", "incomplete", "withheld", "unavailable", "denied"} {
		req := mcp.CallToolRequest{}
		req.Params.Name = "get_attachment"
		r := partError(state)
		if state == "screened" {
			r = screenedPartText(models.Attachment{Data: []byte("café\n"), MIMEType: "text/plain"})
		}
		got := screenMCPResponse(req, r)
		if got.Meta.AdditionalFields["herald/contentScreening"] != state || got.Meta.AdditionalFields["herald/untrustedContent"] != true || got.IsError != (state != "screened") {
			t.Error(state)
		}
	}
}

func TestAISeparateCacheThreadAndCustom(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	cfg := &config.Config{}
	cfg.Cache.DatabasePath = filepath.Join(t.TempDir(), "primary.db")
	for _, s := range []string{"one", "two"} {
		cfg.Sources = append(cfg.Sources, config.SourceConfig{ID: s, AccountID: s, Provider: "imap", Kind: "mail"})
	}
	cfg.GrantSharingPermissions(true, false, true, true)
	p := &models.CustomPrompt{Name: "review", SystemText: "Rate", UserTemplate: "{{.Sender}} {{.Subject}}", OutputVar: "review"}
	if err := c.SaveCustomPrompt(p); err != nil {
		t.Fatal(err)
	}
	db, err := cache.New(backend.SourceCachePath(cfg.Cache.DatabasePath, "", "two"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var ref models.MessageRef
	for i, id := range []string{"main", "reply"} {
		e := &models.EmailData{SourceID: "two", AccountID: "two", Folder: "INBOX", MessageID: id, Subject: "same", Sender: "sender-" + id, UID: uint32(1 + i), UIDValidity: 4}
		if err := db.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
		if err := db.CacheBodyTextByRef(e.MessageRef(), "body-"+id); err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			ref = e.MessageRef()
		}
	}
	f := &recordingAI{}
	s := newMCPServerWithProfile(c, f, cfg, nil, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }, "")
	// A legacy request can select exactly one copy.
	callVirtualLabTool(t, s, 1, "summarise_email", map[string]any{"message_id": "main"})
	if len(f.inputs) != 1 || !strings.Contains(f.inputs[0], "body-main") || strings.Contains(f.inputs[0], "body-reply") {
		t.Fatal("legacy selection")
	}
	callVirtualLabTool(t, s, 2, "summarise_thread", map[string]any{"subject": "same", "source_id": "two"})
	if len(f.inputs) != 2 || !strings.Contains(f.inputs[1], "body-main") || !strings.Contains(f.inputs[1], "body-reply") || !strings.Contains(f.inputs[1], "sender-reply") {
		t.Fatal("thread selection")
	}
	args := map[string]any{"message_id": "main", "prompt_id": p.ID, "local_id": ref.LocalID}
	callVirtualLabTool(t, s, 3, "classify_email_custom", args)
	if len(f.inputs) != 3 || !strings.Contains(f.inputs[2], "sender-main") || strings.Contains(f.inputs[2], "sender-reply") {
		t.Fatal("custom selection")
	}
	if v, err := db.GetCustomCategory(ref.LocalID, p.ID); err != nil || v == "" {
		t.Fatal("missing scoped result", err)
	}
	if _, err := c.GetCustomCategory(ref.LocalID, p.ID); err == nil {
		t.Fatal("primary cache changed")
	}
	callVirtualLabTool(t, s, 4, "classify_email", args)
	if v, err := db.MembershipClassifications("INBOX"); err != nil || v[ref.LocalID] != "work" {
		t.Fatal("missing classification")
	}
}

func TestAIRejectsMissingConsent(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	e := &models.EmailData{MessageID: "single", Folder: "INBOX", Sender: "test", Subject: "test"}
	if err := c.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	f := &recordingAI{}
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	s := newMCPServerWithProfile(c, f, cfg, nil, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }, "")
	callVirtualLabTool(t, s, 1, "classify_email", map[string]any{"message_id": "single"})
	cats, err := c.MembershipClassifications("INBOX")
	if err != nil || len(cats) != 0 || len(f.inputs) != 0 {
		t.Fatal("missing consent did not prevent inference and persistence")
	}
}
