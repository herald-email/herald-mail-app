package backend

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestGmailUserLabelsPreserveInboxAndUnrelatedMemberships(t *testing.T) {
	fake := newFakeGmailAPIServer(t)
	defer fake.Close()
	fake.labelPages = []fakeGmailLabelPage{{Labels: []map[string]string{
		{"id": "INBOX", "name": "INBOX", "type": "system"},
		{"id": "Label_42", "name": "Later", "type": "user"},
		{"id": "Label_43", "name": "Projects", "type": "user"},
	}}}
	fake.messagePayloads["msg-1"]["labelIds"] = []string{"INBOX", "STARRED", "Label_42"}
	c, err := cache.New(filepath.Join(t.TempDir(), "labels.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	source := newTestGmailAPIMailSource(t, fake.URL(), c)
	if err := source.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	emails, err := c.GetEmailsSortedByDate("INBOX")
	if err != nil || len(emails) != 1 {
		t.Fatalf("emails=%v err=%v", emails, err)
	}
	b := &LocalBackend{mailSource: source}
	labels, ok := any(b).(MailLabelBackend)
	if !ok {
		t.Fatal("local Gmail backend lacks independent label capability")
	}
	got, err := labels.MailLabels(emails[0].MessageRef())
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Name != "Later" || !got[0].Applied || got[1].Applied {
		t.Fatalf("labels=%v", got)
	}
	fake.resetCalls()
	if err := labels.ModifyMailLabels(emails[0].MessageRef(), []string{"Label_43"}, []string{"Label_42"}); err != nil {
		t.Fatal(err)
	}
	fake.assertModify(t, "msg-1", []string{"Label_43"}, []string{"Label_42"})
	fake.resetCalls()
	if err := labels.ModifyMailLabels(emails[0].MessageRef(), nil, []string{"INBOX"}); err == nil {
		t.Fatal("system label removal accepted")
	}
	for _, call := range fake.calls {
		if call.Method == "POST" {
			t.Fatal("invalid request mutated mail")
		}
	}
}

func TestMailLabelsRejectUnsupportedProvider(t *testing.T) {
	b := &LocalBackend{mailSource: newFakeMailSource()}
	labels, ok := any(b).(MailLabelBackend)
	if !ok {
		t.Fatal("missing capability routing")
	}
	if _, err := labels.MailLabels(models.MessageRef{}); err == nil {
		t.Fatal("unsupported source reported success")
	}
}

type labelRoutingBackend struct {
	*recordingAccountBackend
	calls int
	ref   models.MessageRef
}

func (b *labelRoutingBackend) MailLabels(ref models.MessageRef) ([]models.MailLabel, error) {
	b.calls++
	b.ref = ref
	return []models.MailLabel{{ID: "a", Name: "Later"}}, nil
}
func (b *labelRoutingBackend) ModifyMailLabels(ref models.MessageRef, _, _ []string) error {
	b.calls++
	b.ref = ref
	return nil
}
func TestMailLabelsRouteToMessageAccountNotActiveAccount(t *testing.T) {
	work := &labelRoutingBackend{recordingAccountBackend: newRecordingAccountBackend("work", []string{"INBOX"}, nil, "")}
	personal := &labelRoutingBackend{recordingAccountBackend: newRecordingAccountBackend("personal", []string{"INBOX"}, nil, "")}
	m, err := NewMultiBackend([]AccountBackend{{Info: AccountInfo{SourceID: "work-mail", AccountID: "work"}, Backend: work}, {Info: AccountInfo{SourceID: "personal-mail", AccountID: "personal"}, Backend: personal}})
	if err != nil {
		t.Fatal(err)
	}
	ref := models.MessageRef{SourceID: "personal-mail", AccountID: "personal", Folder: "INBOX", MessageID: "same-id"}
	if _, err = m.MailLabels(ref); err != nil {
		t.Fatal(err)
	}
	if err = m.ModifyMailLabels(ref, []string{"a"}, nil); err != nil {
		t.Fatal(err)
	}
	if work.calls != 0 || personal.calls != 2 {
		t.Fatalf("wrong account: work=%d personal=%d", work.calls, personal.calls)
	}
	if _, err = m.MailLabels(models.MessageRef{MessageID: "same-id"}); err == nil {
		t.Fatal("ambiguous account accepted")
	}
}
