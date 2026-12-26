package imap

import (
	"slices"
	"testing"

	protocol "github.com/emersion/go-imap"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestDeleteDraftDoesNotExpungeAnotherMarkedDraft(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	target := alice.AppendEML("Drafts", []byte("From: alice@herald.test\r\nTo: bob@herald.test\r\nSubject: Target\r\n\r\nTarget"), "\\Draft")
	other := alice.AppendEML("Drafts", []byte("From: alice@herald.test\r\nTo: bob@herald.test\r\nSubject: Other\r\n\r\nOther"), "\\Draft", "\\Deleted")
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
	deleteErr := c.DeleteDraft(target.UID, "Drafts")
	if _, err := c.client.Select("Drafts", true); err != nil {
		t.Fatal(err)
	}
	uids, err := c.client.UidSearch(protocol.NewSearchCriteria())
	if err != nil || !slices.Contains(uids, other.UID) {
		t.Fatalf("unrelated marked draft disappeared: %v, %v", uids, err)
	}
	if deleteErr != nil && !slices.Contains(uids, target.UID) {
		t.Fatal("failed deletion removed its target")
	}
}

func TestUniqueAppendedDraftUID(t *testing.T) {
	for _, tc := range []struct {
		next uint32
		uids []uint32
		want uint32
	}{
		{next: 10, uids: []uint32{1, 9, 10}, want: 10},
		{next: 10, uids: []uint32{9}},
		{next: 10, uids: []uint32{10, 11}},
		{next: 0, uids: []uint32{1}},
	} {
		if got := uniqueAppendedDraftUID(tc.next, tc.uids); got != tc.want {
			t.Errorf("UIDNEXT %d, candidates %v: got %d, want %d", tc.next, tc.uids, got, tc.want)
		}
	}
}
