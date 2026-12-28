package mcpserver

import (
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/demo"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestMailboxMembershipMCPBody(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	s := newConsentedTestMCPServer(c, demo.NewAI())
	const id = "shared@example.test"
	for _, folder := range []string{"INBOX", "All Mail"} {
		e := &models.EmailData{MessageID: id, Folder: folder, Date: time.Now(), Subject: "Newsletter"}
		if err := c.CacheEmail(e); err != nil {
			t.Fatal(err)
		}
		if err := c.CacheBodyTextByRef(e.MessageRef(), "Body from "+folder); err != nil {
			t.Fatal(err)
		}
	}
	for i, folder := range []string{"INBOX", "All Mail"} {
		r := models.MessageRef{MessageID: id, Folder: folder}.WithDefaults()
		result := callVirtualLabTool(t, s, i+1, "get_email_body", map[string]any{"message_id": id, "local_id": r.LocalID})
		if !strings.Contains(result, "Body from "+folder) {
			t.Fatalf("%s body: %s", folder, result)
		}
	}
}

func TestClassificationMembershipCount(t *testing.T) {
	c := newScopedMutationTestMCP(t)
	s := newConsentedTestMCPServer(c, demo.NewAI())
	e := &models.EmailData{MessageID: "shared", Folder: "INBOX", UID: 11, UIDValidity: 101, Date: time.Now()}
	if err := c.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	if err := c.SetClassificationByRef(e.MessageRef(), "one"); err != nil {
		t.Fatal(err)
	}
	out := callVirtualLabTool(t, s, 1, "get_email_classifications", map[string]any{"folder": "INBOX"})
	if !strings.Contains(out, "(1 tagged)") {
		t.Fatal(out)
	}
}
