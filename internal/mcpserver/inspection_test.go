package mcpserver

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestAttachmentReadAndApprovalBoundaries(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	e := &models.EmailData{MessageID: "fixture", UID: 1, UIDValidity: 99, Folder: "INBOX"}
	if err := c.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	original := []byte{0, 1, 2, 255, 12, 9, 10}
	a := models.Attachment{PartPath: "2", Filename: "file.png", MIMEType: "image/png", Size: len(original), Data: original}
	d := testDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/status" {
			return
		}
		if r.Method != "GET" || r.URL.Query().Has("dest_path") {
			t.Error("unexpected mutation")
		}
		json.NewEncoder(w).Encode(models.PartResponse{Ref: e.MessageRef(), Parts: []models.Attachment{a}})
	}))
	cfg := &config.Config{}
	cfg.GrantSharingPermissions(false, false, true, true)
	revoke := false
	review := func(context.Context, *config.Config, mcp.CallToolRequest) bool {
		if revoke {
			cfg.GrantSharingPermissions(false, false, true, false)
		}
		return true
	}
	local := newMCPServerWithProfile(c, nil, cfg, d, review, "")
	remote := newMCPServerWithProfile(c, nil, cfg, d, review, "", remoteServerOptions()...)
	ctx := context.WithValue(t.Context(), remoteIdentityKey{}, remoteIdentity{scopes: map[string]bool{"mail:read": true}})
	out, _ := json.Marshal(remote.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"get_attachment","arguments":{"message_id":"fixture","part_id":"2"}}}`)))
	for _, r := range []string{string(out), callVirtualLabTool(t, local, 1, "get_attachment", map[string]any{"message_id": "fixture", "part_id": "2"})} {
		if !strings.Contains(r, "unsupported") || !strings.Contains(r, "herald/untrustedContent") || strings.Contains(r, base64.StdEncoding.EncodeToString(original)) {
			t.Fatal(r)
		}
	}
	dest := filepath.Join(t.TempDir(), "original.png")
	args := map[string]any{"message_id": "fixture", "part_id": "2", "dest_path": dest}
	callVirtualLabTool(t, local, 2, "get_attachment", args)
	if data, err := os.ReadFile(dest); err != nil || string(data) != string(original) {
		t.Fatal("manual save changed bytes", err)
	}
	revoke = true
	args["dest_path"] = dest + "-revoked"
	callVirtualLabTool(t, local, 3, "get_attachment", args)
	if _, err := os.Stat(dest + "-revoked"); !os.IsNotExist(err) {
		t.Fatal("revoked write")
	}
}

func TestVirtualLabInspectionProjection(t *testing.T) {
	dir := os.Getenv("HERALD_INSPECTION_FIXTURES")
	if dir == "" {
		t.Skip("local worker fixture directory required")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "image.jpg"))
	if err != nil {
		t.Fatal(err)
	}
	h := startMCPVirtualLabDaemon(t)
	eml := rawVirtualLabAttachmentMessage(h.bob.Address, h.alice.Address, "Image part", "<projection@herald.test>", "fixture.jpg", string(raw))
	eml = []byte(strings.Replace(string(eml), "text/plain; name=", "image/jpeg; name=", 1))
	id := h.appendAliceInboxAndSync(t, eml)
	e := h.requireCachedEmail(t, id)
	got := callVirtualLabTool(t, h.mcp, 1, "read_attachment_text", map[string]any{"message_id": id, "filename": "fixture.jpg"})
	if !strings.Contains(got, "Invoice total 420") || strings.Contains(got, base64.StdEncoding.EncodeToString(raw[:24])) {
		t.Fatal(got)
	}
	if body, err := h.cache.GetPreviewBodyByRef(e.MessageRef()); err != nil || body != nil {
		t.Fatal("inspection populated preview cache", err)
	}
	if h.requireCachedEmail(t, id).IsRead != e.IsRead {
		t.Fatal("inspection changed flags")
	}
}
