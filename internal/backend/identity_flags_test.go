package backend

import (
	"context"
	"errors"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

type refusingFlags struct{ *fakeMailSource }

func (f refusingFlags) MarkRead(context.Context, uint32, string) error { return errors.New("denied") }
func TestFlagProviderFailureAndAmbiguity(t *testing.T) {
	db := newMemoryCache(t)
	b := &LocalBackend{cache: db, mailSource: refusingFlags{newFakeMailSource()}}
	a := &models.EmailData{Folder: "INBOX", UID: 11, UIDValidity: 100, MessageID: "same"}
	if err := db.CacheEmail(a); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkRead("same", "INBOX"); err == nil {
		t.Error("provider failure swallowed")
	}
	if got, _ := db.GetEmailByRef(a.MessageRef()); got.IsRead {
		t.Error("wrong cache flags")
	}
	if err := db.CacheEmail(&models.EmailData{Folder: "INBOX", UID: 12, UIDValidity: 100, MessageID: "same"}); err != nil {
		t.Fatal(err)
	}
	if err := b.MarkStarred("same", "INBOX"); err == nil {
		t.Error("accepted ambiguous identity")
	}
}
