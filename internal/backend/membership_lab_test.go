//go:build !race

package backend

import (
	"context"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestMembershipFlagLab(t *testing.T) {
	lab := testmail.Start(t)
	defer lab.Close()
	var accounts []AccountBackend
	var refs []models.MessageRef
	var locals []*LocalBackend
	for i, address := range []string{testmail.DefaultAliceAddress, testmail.DefaultBobAddress} {
		a := lab.Account(address)
		id := []string{"a", "b"}[i]
		for range 2 {
			a.AppendEML("INBOX", []byte("From: sender@example.test\r\nSubject: fixture\r\nMessage-ID: <same@example.test>\r\n\r\ntext\r\n"))
		}
		db := newMemoryCache(t)
		info := AccountInfo{SourceID: models.SourceID(id), AccountID: models.AccountID(id)}
		source := NewScopedIMAPMailSource(a.Config(""), "", db, nil, info.SourceID, info.AccountID)
		defer source.Close()
		if err := source.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
			t.Fatal(err)
		}
		local := &LocalBackend{mailSource: source, cache: db}
		locals = append(locals, local)
		accounts = append(accounts, AccountBackend{Info: info, Backend: local})
		for _, uid := range []uint32{1, 2} {
			e, err := db.GetEmailByFolderUID("INBOX", uid)
			if err != nil {
				t.Fatal(err)
			}
			refs = append(refs, e.MessageRef())
		}
	}
	m, err := NewMultiBackend(accounts)
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range refs {
		stale := r
		stale.UIDValidity++
		if err := m.MarkReadByRef(stale); err == nil {
			t.Fatal("accepted stale ref")
		}
		for _, on := range []bool{true, false} {
			read, star := m.MarkReadByRef, m.MarkStarredByRef
			if !on {
				read, star = m.MarkUnreadByRef, m.UnmarkStarredByRef
			}
			if err := read(r); err != nil {
				t.Fatal(err)
			}
			if err := star(r); err != nil {
				t.Fatal(err)
			}
			for _, b := range locals {
				if err := b.mailSource.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
					t.Fatal(err)
				}
			}
			for j, ref := range refs {
				e, err := locals[j/2].cache.GetEmailByRef(ref)
				if err != nil || e.IsRead != (i == j && on) || e.IsStarred != (i == j && on) {
					t.Fatalf("target %d affected %d: %+v %v", i, j, e, err)
				}
			}
		}
	}
}
