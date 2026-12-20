package backend

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestComposeInlineImagesRequireSelectedBytes(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	b, err := NewLocal(alice.Config(filepath.Join(t.TempDir(), "cache.db")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	path := filepath.Join(t.TempDir(), "graph.png")
	if err := os.WriteFile(path, []byte("changed after selection"), 0600); err != nil {
		t.Fatal(err)
	}
	req := ComposeSendRequest{
		From: alice.Address, To: testmail.DefaultBobAddress, Subject: "Inline image",
		MarkdownBody: fmt.Sprintf("![graph](%s) ![again](%s)", path, path),
	}
	// A restored draft can supply an attachment name but has no local path selection.
	req.Attachments = []models.ComposeAttachment{{Filename: "graph.png", Data: []byte("draft bytes")}}
	if raw, err := buildGmailAPIComposeRaw(req); err == nil || !strings.Contains(err.Error(), "attach") || raw != "" {
		t.Error("Gmail did not reject a path without a matching selection")
	}
	if err := b.SendCompose(req); err == nil || !strings.Contains(err.Error(), "attach") || len(lab.CapturedSMTP()) != 0 {
		t.Error("SMTP did not reject a path before submission")
	}

	req.Attachments = []models.ComposeAttachment{
		{Filename: "graph.png", Data: []byte("selected bytes")}, // Restored from the draft.
		{Path: path, Filename: "graph.png", Data: []byte("selected bytes")},
		{Filename: "extra.txt", Data: []byte("ordinary file")},
	}
	raw, err := buildGmailAPIComposeRaw(req)
	if err != nil {
		t.Fatal(err)
	}
	if err := b.SendCompose(req); err != nil {
		t.Fatal(err)
	}
	sent := lab.CapturedSMTP()
	if len(sent) != 1 {
		t.Fatalf("captured %d messages, want 1", len(sent))
	}
	selected := base64.StdEncoding.EncodeToString([]byte("selected bytes"))
	changed := base64.StdEncoding.EncodeToString([]byte("changed after selection"))
	for provider, body := range map[string]string{"Gmail": raw, "SMTP": string(sent[0].Data)} {
		if strings.Count(body, "cid:img001@herald") != 2 || strings.Count(body, "Content-ID:") != 1 ||
			strings.Count(body, selected) != 1 || strings.Contains(body, changed) || strings.Contains(body, path) {
			t.Errorf("%s did not emit exactly one selected inline image", provider)
		}
		if strings.Count(body, "Content-Disposition: attachment") != 1 || !strings.Contains(body, "extra.txt") {
			t.Errorf("%s did not preserve just the unrelated file attachment", provider)
		}
	}
}
