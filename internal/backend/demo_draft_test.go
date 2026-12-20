package backend

import (
	"testing"
)

func TestDemoDraftRoundtrip(t *testing.T) {
	b := NewDemoBackend()

	uid, folder, err := b.SaveDraft("to@example.com", "", "", "Test Subject", "Hello body")
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if uid == 0 {
		t.Error("expected non-zero UID")
	}
	if folder != "Drafts" {
		t.Errorf("expected folder Drafts, got %s", folder)
	}

	drafts, err := b.ListDrafts()
	if err != nil {
		t.Fatalf("ListDrafts: %v", err)
	}
	if len(drafts) != 1 {
		t.Fatalf("expected 1 draft, got %d", len(drafts))
	}
	if drafts[0].Subject != "Test Subject" {
		t.Errorf("expected subject 'Test Subject', got %q", drafts[0].Subject)
	}
	if drafts[0].To != "to@example.com" {
		t.Errorf("expected to 'to@example.com', got %q", drafts[0].To)
	}

	if err := b.DeleteDraft(uid, folder); err != nil {
		t.Fatalf("DeleteDraft: %v", err)
	}

	drafts, _ = b.ListDrafts()
	if len(drafts) != 0 {
		t.Errorf("expected 0 drafts after delete, got %d", len(drafts))
	}
}

func TestDemoDraftDelete_NotFoundIsNoError(t *testing.T) {
	b := NewDemoBackend()
	if err := b.DeleteDraft(99, "Drafts"); err != nil {
		t.Errorf("DeleteDraft for nonexistent UID should not error: %v", err)
	}
}

func TestDemoDraftUID_AutoIncrement(t *testing.T) {
	b := NewDemoBackend()
	uid1, _, _ := b.SaveDraft("a@b.com", "", "", "S1", "B1")
	uid2, _, _ := b.SaveDraft("a@b.com", "", "", "S2", "B2")
	if uid2 <= uid1 {
		t.Errorf("expected uid2 > uid1, got %d <= %d", uid2, uid1)
	}
}

func TestDemoBackend_SaveDraft_WithCC(t *testing.T) {
	b := NewDemoBackend()
	uid, folder, err := b.SaveDraft("to@e.com", "cc@e.com", "", "Subj", "Body")
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if uid == 0 {
		t.Fatal("expected non-zero uid")
	}
	if folder == "" {
		t.Fatal("expected non-empty folder")
	}
	drafts, _ := b.ListDrafts()
	if len(drafts) != 1 {
		t.Fatalf("expected 1 draft, got %d", len(drafts))
	}
	if drafts[0].CC != "cc@e.com" {
		t.Fatalf("expected CC=cc@e.com, got %q", drafts[0].CC)
	}
}

func TestDemoBackend_SaveDraft_WithBCC(t *testing.T) {
	b := NewDemoBackend()
	_, _, err := b.SaveDraft("to@e.com", "", "bcc@e.com", "Subj", "Body")
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	drafts, _ := b.ListDrafts()
	if len(drafts) != 1 {
		t.Fatalf("expected 1 draft, got %d", len(drafts))
	}
	if drafts[0].BCC != "bcc@e.com" {
		t.Fatalf("expected BCC=bcc@e.com, got %q", drafts[0].BCC)
	}
}

func TestDemoSessionDraftVisibilityAndCleanup(t *testing.T) {
	info := AccountInfo{SourceID: "work-mail", AccountID: "work", Address: "reader@example.test"}
	b := NewScopedDemoBackend(info)
	fixed, _ := b.GetTimelineEmails("Drafts")
	inbox, _ := b.GetTimelineEmails("INBOX")
	uid, folder, err := b.SaveDraft("friend@example.test", "", "", "Forward review", "private-session-note")
	if err != nil {
		t.Fatal(err)
	}
	rows, err := b.GetTimelineEmails(folder)
	if err != nil || len(rows) != len(fixed)+1 || rows[0].UID != uid || rows[0].SourceID != info.SourceID || rows[0].AccountID != info.AccountID || !rows[0].IsDraft {
		t.Fatalf("new draft missing or unscoped: %+v %v", rows, err)
	}
	if got, _ := b.GetTimelineEmails("INBOX"); len(got) != len(inbox) {
		t.Error("session draft leaked into tutorial Inbox")
	}
	if got, _ := b.SearchEmails(folder, "private-session-note", true); len(got) != 1 {
		t.Error("draft body search failed")
	}
	if got, _ := NewDemoBackend().GetTimelineEmails(folder); len(got) != len(fixed) {
		t.Error("session draft persisted across demo sessions")
	}
	if err := b.DeleteDraft(uid, folder); err != nil {
		t.Fatal(err)
	}
	if got, _ := b.GetTimelineEmails(folder); len(got) != len(fixed) || got[0].MessageID != fixed[0].MessageID {
		t.Error("wrong draft deleted")
	}
	if got, _ := b.ListDrafts(); len(got) != 0 {
		t.Error("stale draft in ListDrafts")
	}
	if got, _ := b.FetchAndCacheBody(rows[0].MessageID); got != nil {
		t.Error("stale deleted body")
	}
}
