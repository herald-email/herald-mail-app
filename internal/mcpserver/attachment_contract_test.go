package mcpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type attachmentCall struct {
	Content []struct{ Text string }
	State   string `json:"-"`
	Result  struct {
		Content           []struct{ Text string }
		IsError           bool
		StructuredContent struct {
			State     string
			Untrusted bool
		}
		Meta map[string]any `json:"_meta"`
	}
}

func decodeAttachmentCall(t *testing.T, raw string) attachmentCall {
	t.Helper()
	var got attachmentCall
	if json.Unmarshal([]byte(raw), &got) != nil {
		t.Fatal("bad attachment response")
	}
	got.Content = got.Result.Content
	got.State = got.Result.StructuredContent.State
	return got
}

func callAttachment(t *testing.T, s *server.MCPServer, ctx context.Context, tool string, args map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := json.Marshal(s.HandleMessage(ctx, raw))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestAttachmentResponseContract(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	e := &models.EmailData{MessageID: "contract", Folder: "INBOX", UID: 4, UIDValidity: 5}
	if err := c.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	payload := []byte("café\n")
	part := models.Attachment{PartPath: "2", Filename: "note.txt", MIMEType: "text/plain; charset=utf-8", Size: len(payload), Data: payload}
	d := testDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/status" {
			return
		}
		a := part
		if r.URL.Query().Get("mode") == "list" {
			a.Data = nil
		}
		json.NewEncoder(w).Encode(models.PartResponse{Ref: e.MessageRef(), Parts: []models.Attachment{a}})
	}))
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	for _, remote := range []bool{false, true} {
		s := newMCPServerWithProfile(c, nil, cfg, d, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }, "", remoteOptions(remote)...)
		ctx := remoteContext(t, remote)
		list := decodeAttachmentCall(t, callAttachment(t, s, ctx, "list_attachments", map[string]any{"message_id": "contract"}))
		if list.State != "screened" || list.Result.IsError || list.Content[0].Text != "1 attachment(s)\npart_id=2 note.txt (text/plain; charset=utf-8, 6 bytes)\n" || list.Result.Meta["herald/contentScreening"] != "screened" || list.Result.Meta["herald/untrustedContent"] != true || !list.Result.StructuredContent.Untrusted {
			t.Fatalf("list remote=%v %#v", remote, list.Result)
		}
		got := decodeAttachmentCall(t, callAttachment(t, s, ctx, "get_attachment", map[string]any{"message_id": "contract", "part_id": "2"}))
		if got.State != "screened" || got.Result.IsError || got.Content[0].Text != string(payload) || got.Result.Meta["herald/contentScreening"] != "screened" {
			t.Fatalf("utf8 remote=%v %#v", remote, got.Result)
		}
		inspect := decodeAttachmentCall(t, callAttachment(t, s, ctx, "read_attachment_text", map[string]any{"message_id": "contract", "part_id": "2"}))
		if inspect.State != "unsupported" || !inspect.Result.IsError || strings.Contains(inspect.Content[0].Text, "café") {
			t.Fatalf("inspect text remote=%v %#v", remote, inspect.Result)
		}
		cancelled, cancel := context.WithCancel(ctx)
		cancel()
		incomplete := decodeAttachmentCall(t, callAttachment(t, s, cancelled, "get_attachment", map[string]any{"message_id": "contract", "part_id": "2"}))
		if incomplete.State != "incomplete" || strings.Contains(incomplete.Content[0].Text, "café") {
			t.Fatalf("incomplete remote=%v %#v", remote, incomplete.Result)
		}
	}

	legacy := testDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"mimeType":"text/plain","data":"Y2FmZQo="}`))
	}))
	for _, remote := range []bool{false, true} {
		s := newMCPServerWithProfile(c, nil, cfg, legacy, nil, "", remoteOptions(remote)...)
		ctx := remoteContext(t, remote)
		for _, tool := range []string{"list_attachments", "get_attachment", "read_attachment_text"} {
			raw := callAttachment(t, s, ctx, tool, map[string]any{"message_id": "contract", "part_id": "2"})
			got := decodeAttachmentCall(t, raw)
			if got.State != "unavailable" || strings.Contains(raw, "Y2FmZQo=") || strings.Contains(raw, "café") {
				t.Fatalf("legacy %s remote=%v %s", tool, remote, raw)
			}
		}
	}

	down := newMCPServerWithProfile(c, nil, cfg, nil, nil, "")
	missing := decodeAttachmentCall(t, callAttachment(t, down, t.Context(), "list_attachments", map[string]any{"message_id": "contract"}))
	if missing.State != "unavailable" {
		t.Fatal(missing.Result)
	}

	denied := &config.Config{}
	s := newMCPServerWithProfile(c, nil, denied, d, nil, "")
	held := decodeAttachmentCall(t, callAttachment(t, s, t.Context(), "get_attachment", map[string]any{"message_id": "contract", "part_id": "2"}))
	if held.State != "denied" || strings.Contains(held.Content[0].Text, "café") {
		t.Fatal(held.Result)
	}

	dest := filepath.Join(t.TempDir(), "note.txt")
	local := newMCPServerWithProfile(c, nil, cfg, d, func(context.Context, *config.Config, mcp.CallToolRequest) bool { return true }, "")
	saved := callAttachment(t, local, t.Context(), "get_attachment", map[string]any{"message_id": "contract", "part_id": "2", "dest_path": dest})
	if !strings.Contains(saved, "Saved to "+dest) || strings.Contains(saved, `"state":"withheld"`) {
		t.Fatal(saved)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != string(payload) {
		t.Fatal("save changed bytes", err)
	}
	conflict := callAttachment(t, local, t.Context(), "get_attachment", map[string]any{"message_id": "contract", "part_id": "2", "dest_path": dest})
	if !strings.Contains(conflict, "file already exists") || !strings.Contains(conflict, "suggested:") || strings.Contains(conflict, `"herald/contentScreening":"withheld"`) {
		t.Fatal(conflict)
	}
	if data, err := os.ReadFile(dest); err != nil || string(data) != string(payload) {
		t.Fatal("conflict overwrote", err)
	}
	remote := newMCPServerWithProfile(c, nil, cfg, d, nil, "", remoteServerOptions()...)
	blocked := decodeAttachmentCall(t, callAttachment(t, remote, remoteContext(t, true), "get_attachment", map[string]any{"message_id": "contract", "part_id": "2", "dest_path": dest + "-remote"}))
	if blocked.State != "denied" {
		t.Fatal(blocked.Result)
	}
	if _, err := os.Stat(dest + "-remote"); !os.IsNotExist(err) {
		t.Fatal("remote write")
	}
}

func remoteOptions(remote bool) []server.ServerOption {
	if remote {
		return remoteServerOptions()
	}
	return nil
}

func remoteContext(t *testing.T, remote bool) context.Context {
	t.Helper()
	if !remote {
		return t.Context()
	}
	return context.WithValue(t.Context(), remoteIdentityKey{}, remoteIdentity{clientID: "test", subject: "test", scopes: map[string]bool{"mail:read": true}})
}
