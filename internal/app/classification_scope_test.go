package app

import (
	"errors"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

type scopedClassificationBackend struct {
	stubBackend
	ref      models.MessageRef
	category string
}

func (b *scopedClassificationBackend) SetClassificationByRef(ref models.MessageRef, category string) error {
	b.ref = ref
	b.category = category
	return nil
}

func TestClassifyProgressMsgUsesScopedClassificationKey(t *testing.T) {
	email := &models.EmailData{
		SourceID:  "work-mail",
		AccountID: "work",
		MessageID: "duplicate-id",
		Sender:    "alice@example.com",
		Subject:   "Scoped",
		Date:      time.Now(),
		Folder:    "INBOX",
	}
	ref := email.MessageRef()
	m := makeReclassifyModel(&stubClassifier{category: "news"})
	m.timeline.emails = []*models.EmailData{email}

	result, _ := m.Update(ClassifyProgressMsg{
		MessageRef: ref,
		MessageID:  ref.MessageID,
		Category:   "news",
		Done:       1,
		Total:      1,
	})
	updated := result.(*Model)

	if updated.classifications[ref.LocalID] != "news" {
		t.Fatalf("scoped classification = %q, want news", updated.classifications[ref.LocalID])
	}
	if updated.classifications[ref.MessageID] != "news" {
		t.Fatalf("legacy classification = %q, want news", updated.classifications[ref.MessageID])
	}
}

func TestReclassifyEmailCmdStoresClassificationByRef(t *testing.T) {
	email := &models.EmailData{
		SourceID:  "work-mail",
		AccountID: "work",
		MessageID: "msg-42",
		Sender:    "boss@corp.com",
		Subject:   "Urgent: Q4 review",
		Folder:    "INBOX",
	}
	backend := &scopedClassificationBackend{}
	m := makeReclassifyModel(&stubClassifier{category: "imp"})
	m.backend = backend

	msg := m.reclassifyEmailCmd(email)().(ReclassifyResultMsg)
	if msg.Err != nil {
		t.Fatalf("unexpected error: %v", msg.Err)
	}
	want := email.MessageRef()
	if msg.MessageRef != want {
		t.Fatalf("MessageRef = %#v, want %#v", msg.MessageRef, want)
	}
	if backend.ref != want || backend.category != "imp" {
		t.Fatalf("backend stored ref/category = %#v/%q, want %#v/imp", backend.ref, backend.category, want)
	}
}

type failingClassificationBackend struct {
	stubBackend
	err error
}

func (*failingClassificationBackend) GetUnclassifiedIDs(string) ([]string, error) {
	return []string{"msg-new", "msg-next"}, nil
}

func (*failingClassificationBackend) GetEmailByID(id string) (*models.EmailData, error) {
	return &models.EmailData{MessageID: id, Folder: "INBOX"}, nil
}

func (b *failingClassificationBackend) SetClassificationByRef(ref models.MessageRef, _ string) error {
	if ref.MessageID == "msg-new" {
		return b.err
	}
	return nil
}

func TestBatchClassificationPublishesOnlySavedTags(t *testing.T) {
	m := makeAutoClassifyModel(&stubClassifier{category: "news"})
	m.backend = &failingClassificationBackend{err: errors.New("save failed")}
	m.classifyCh = make(chan ClassifyProgressMsg, 2)

	if _, ok := m.startClassification()().(ClassifyDoneMsg); !ok {
		t.Fatal("classification batch did not finish")
	}
	if got := len(m.classifyCh); got != 1 {
		t.Fatalf("got %d tag results, want only the saved tag", got)
	}
	progress := <-m.classifyCh
	if progress.MessageID != "msg-next" || progress.Category != "news" || progress.Done != 1 || progress.Total != 2 {
		t.Fatalf("want one saved tag for msg-next out of two attempts, got %+v", progress)
	}
	select {
	case <-m.classifyCh:
	default:
		t.Fatal("batch did not close progress channel")
	}
}

func TestClassificationSaveFailureDoesNotPublishTag(t *testing.T) {
	m := makeAutoClassifyModel(&stubClassifier{category: "news"})
	saveErr := errors.New("save failed")
	m.backend = &failingClassificationBackend{err: saveErr}
	email := m.timeline.emails[0]

	manual := m.reclassifyEmailCmd(email)().(ReclassifyResultMsg)
	if !errors.Is(manual.Err, saveErr) || manual.Category != "" {
		t.Errorf("manual result = %+v, want save error without category", manual)
	}

	auto := m.autoClassifyEmailCmd(email)().(AutoClassifyResultMsg)
	if !errors.Is(auto.Err, saveErr) || auto.Category != "" {
		t.Errorf("automatic result = %+v, want save error without category", auto)
	}
	m.Update(auto)
	if category := m.classificationForEmail(email); category != "" {
		t.Errorf("displayed unsaved category %q", category)
	}
	select {
	case event := <-m.ruleRequestCh:
		if event.Email.MessageID != email.MessageID || event.Category != "" {
			t.Errorf("unexpected message or unsaved category in rule event: %+v", event)
		}
	default:
		t.Fatal("arrival rules should still receive the untagged email")
	}
}
