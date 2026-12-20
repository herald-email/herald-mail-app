package testmail

import (
	imap "github.com/emersion/go-imap"
	"testing"
)

func TestConcurrentLabDeliveryAndSync(t *testing.T) {
	a := Start(t).Account("alice@herald.test")
	user, err := a.server.Backend.Login(nil, a.Address, a.Password)
	if err != nil {
		t.Fatal(err)
	}
	mailbox, err := user.GetMailbox("INBOX")
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		for range 60 {
			if _, err := mailbox.Status([]imap.StatusItem{imap.StatusMessages, imap.StatusUidNext}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for range 60 {
		a.AppendEML("INBOX", []byte("Subject: test\r\n\r\nsynthetic\r\n"))
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
