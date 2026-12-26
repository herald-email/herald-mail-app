package backend

import (
	"errors"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

type draftListOverride struct {
	Backend
	drafts []*models.Draft
}

func (b draftListOverride) ListDrafts() ([]*models.Draft, error) { return b.drafts, nil }

func TestReadDraftRejectsAmbiguousIdentity(t *testing.T) {
	b := draftListOverride{drafts: []*models.Draft{
		{UID: 7, Folder: "Drafts", BodyLoaded: true, Subject: "First"},
		{UID: 7, Folder: "Drafts", BodyLoaded: true, Subject: "Second"},
	}}
	if _, err := ReadDraft(b, 7, "Drafts"); !errors.Is(err, ErrDraftNotFound) {
		t.Fatalf("ambiguous draft identity was accepted: %v", err)
	}
}

type draftSaveFailure struct{ Backend }

func (b draftSaveFailure) SaveRawDraft([]byte) (uint32, string, error) {
	return 0, "", errors.New("synthetic append failure")
}

func TestReplaceTextDraftPreservesOriginalOnAppendFailure(t *testing.T) {
	b := NewDemoBackend()
	uid, folder, err := b.SaveDraft("recipient@example.test", "", "", "Original", "Before")
	if err != nil {
		t.Fatal(err)
	}
	next := "After"
	if _, err := ReplaceTextDraft(draftSaveFailure{b}, uid, folder, DraftPatch{Body: &next}); err == nil {
		t.Fatal("append failure was ignored")
	}
	got, err := ReadDraft(b, uid, folder)
	if err != nil || got.Body != "Before" {
		t.Fatalf("original draft was not preserved: %v", err)
	}
}

func TestReplaceTextDraftRejectsMultiplePlainMIMEParts(t *testing.T) {
	b := NewDemoBackend()
	raw := []byte("From: sender@example.test\r\nTo: recipient@example.test\r\nSubject: Multiple parts\r\nMIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=parts\r\n\r\n--parts\r\nContent-Type: text/plain\r\n\r\nFirst part\r\n--parts\r\nContent-Type: text/plain\r\n\r\nSecond part\r\n--parts--\r\n")
	uid, folder, err := b.SaveRawDraft(raw)
	if err != nil {
		t.Fatal(err)
	}
	next := "Replacement"
	if _, err := ReplaceTextDraft(b, uid, folder, DraftPatch{Body: &next}); !errors.Is(err, ErrDraftUneditable) {
		t.Fatalf("multipart draft accepted for lossy editing: %v", err)
	}
	if _, err := ReadDraft(b, uid, folder); err != nil {
		t.Fatal("original multipart draft disappeared")
	}
}

func TestDraftSelfReferenceIsNotAReplyThread(t *testing.T) {
	body := &models.EmailBody{MessageID: "<draft@proton.example.test>", TextPlain: "Plain draft", References: "<draft@proton.example.test>"}
	if DraftHasComplexContent(body) {
		t.Fatal("provider-added self-reference must not prevent editing a standalone draft")
	}
	body.References = "<other@example.test> <draft@proton.example.test>"
	if !DraftHasComplexContent(body) {
		t.Fatal("actual thread references must remain protected")
	}
	body.References = "<draft@proton.example.test>"
	body.InReplyTo = "<other@example.test>"
	if !DraftHasComplexContent(body) {
		t.Fatal("reply drafts must remain protected")
	}
}
