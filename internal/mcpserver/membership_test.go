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
