package imap

import (
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestReconcilePreservesLaterMarkUnread(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	ref := alice.AppendEML("INBOX", []byte("From: bob@herald.test\r\nTo: alice@herald.test\r\nSubject: Flag ordering\r\nMessage-ID: <flag@herald.test>\r\n\r\nBody\r\n"), "\\Seen")
	db, err := cache.New(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	c := New(alice.Config(""), "", db, nil)
	defer c.Close()
	if err := c.Connect(); err != nil {
		t.Fatal(err)
	}
	if err := c.ProcessEmailsIncremental("INBOX"); err != nil {
		t.Fatal(err)
	}
	if msg, err := db.GetEmailByID(ref.MessageID); err != nil || !msg.IsRead {
		t.Fatalf("expected read fixture, got %v, err %v", msg, err)
	}

	// Use the first notification after the UID fetch releases the connection
	// as a scheduling point. A new operation can now finish before reconciliation
	// continues. Match the daemon's ordering of the IMAP and cache writes.
	updated := false
	logger.SetLogCallback(func(_, message string) {
		if !strings.Contains(message, "UIDs on server for INBOX") {
			return
		}
		if err := c.MarkUnread(ref.UID, "INBOX"); err != nil {
			t.Error(err)
			return
		}
		if err := db.MarkUnread(ref.MessageID); err != nil {
			t.Error(err)
			return
		}
		updated = true
	})
	defer logger.SetLogCallback(nil)
	ids := make(chan map[string]bool, 1)
	c.StartBackgroundReconcile("INBOX", ids)
	for range ids {
	}
	if !updated {
		t.Fatal("did not mark unread after UID fetch")
	}
	msg, err := db.GetEmailByID(ref.MessageID)
	if err != nil {
		t.Fatal(err)
	}
	if msg.IsRead {
		t.Fatal("older reconciliation snapshot overwrote a completed mark_unread")
	}
}
