package app

import (
	"github.com/herald-email/herald-mail-app/internal/models"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
)

func TestDemoComposeSendSimulatesSuccessWithoutSMTPConfig(t *testing.T) {
	m := New(backend.NewDemoBackend(), appsmtp.New(&config.Config{}), "demo@demo.local", nil, false)
	m.composeTo.SetValue("recipient@example.com")
	m.composeSubject.SetValue("Demo send")
	m.composeBody.SetValue("Hello from demo mode.")

	cmd := m.sendCompose()
	raw := cmd()
	msg, ok := raw.(ComposeStatusMsg)
	if !ok {
		t.Fatalf("sendCompose returned %T, want ComposeStatusMsg", raw)
	}
	if msg.Err != nil {
		t.Fatalf("demo send returned error: %v", msg.Err)
	}
	if msg.Message != "Message sent!" {
		t.Fatalf("demo send message = %q, want %q", msg.Message, "Message sent!")
	}
}

func TestComposeSendSuccessReturnsToTimeline(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.activeTab = tabCompose
	m.composeReturnSet = true
	m.composeReturnTab = tabTimeline
	m.composeReturnPanel = panelTimeline
	m.composeTo.SetValue("recipient@example.com")
	m.composeSubject.SetValue("Demo send")
	m.composeBody.SetValue("Hello from demo mode.")

	model, cmd := m.Update(ComposeStatusMsg{Message: "Message sent!"})
	updated := model.(*Model)

	if cmd != nil {
		t.Fatalf("send success without a tracked draft returned command %T", cmd)
	}
	if updated.activeTab != tabTimeline {
		t.Fatalf("activeTab=%d, want Timeline", updated.activeTab)
	}
	if updated.focusedPanel != panelTimeline {
		t.Fatalf("focusedPanel=%d, want Timeline panel", updated.focusedPanel)
	}
	if updated.statusMessage != "Message sent!" {
		t.Fatalf("statusMessage=%q, want send status on Timeline", updated.statusMessage)
	}
	if updated.composeTo.Value() != "" || updated.composeSubject.Value() != "" || updated.composeBody.Value() != "" {
		t.Fatalf("expected send success to clear compose fields, got to=%q subject=%q body=%q", updated.composeTo.Value(), updated.composeSubject.Value(), updated.composeBody.Value())
	}
}

func TestComposeSendRemovesOriginalDraftAndPreview(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	draft := &models.EmailData{MessageID: "draft", UID: 42, Folder: "DRAFT", IsDraft: true, Subject: "Draft"}
	other := &models.EmailData{MessageID: "other", UID: 43, Folder: "DRAFT", IsDraft: true, Subject: "Other"}
	m.timeline.emails = []*models.EmailData{draft, other}
	m.timeline.selectedEmail = draft
	m.timeline.bodyMessageID = "draft"
	m.timeline.body = &models.EmailBody{TextPlain: "old draft"}
	m.updateTimelineTable()
	m.openTimelineDraftCompose(draft, &models.EmailBody{To: "to@example.com", Subject: "Draft", TextPlain: "body"}, "")
	m.Update(ComposeStatusMsg{Message: "Message sent!"})
	for _, email := range m.timeline.emails {
		if email.MessageID == "draft" {
			t.Fatal("sent draft remains actionable")
		}
	}
	if m.timeline.selectedEmail != nil && m.timeline.selectedEmail.MessageID == "draft" {
		t.Fatal("sent draft preview remains actionable")
	}
	if len(m.timeline.emails) != 1 || m.timeline.emails[0] != other {
		t.Fatal("unrelated draft removed")
	}
}

func TestComposeValidationFailureKeepsDraft(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.composeBody.SetValue("unsaved body")
	msg := m.sendCompose()().(ComposeStatusMsg)
	if msg.Err == nil {
		t.Fatal("validation failure reported as success")
	}
	m.Update(msg)
	if m.composeBody.Value() != "unsaved body" {
		t.Fatal("validation cleared content")
	}
}

func TestComposeSendWaitsForSaveAndDoesNotDispatchTwice(t *testing.T) {
	m := New(backend.NewDemoBackend(), nil, "demo@example.com", nil, false)
	m.composeTo.SetValue("to@example.com")
	m.composeSubject.SetValue("Subject")
	m.composeBody.SetValue("body")
	m.draftSaving = true
	if cmd := m.sendCompose(); cmd != nil {
		t.Fatal("send raced the in-flight autosave")
	}
	_, cmd := m.Update(DraftSavedMsg{UID: 42, Folder: "Drafts"})
	if cmd == nil {
		t.Fatal("queued send did not resume")
	}
	if second := m.sendCompose(); second != nil {
		t.Fatal("duplicate send dispatched")
	}
}

func TestStaleComposeSendDoesNotDeleteInboxGraft(t *testing.T) {
	m := New(backend.NewDemoBackend(), nil, "demo@example.com", nil, false)
	m.composeTo.SetValue("to@example.com")
	m.composeSubject.SetValue("Subject")
	m.lastDraftUID = 42
	m.lastDraftFolder = "INBOX"
	m.lastDraftReplaceable = false
	msg := m.sendCompose()()
	m.clearComposeFieldsForBlankMessage()
	m.composeBody.SetValue("new unsent message")
	_, cmd := m.Update(msg)
	if cmd != nil {
		t.Fatal("late send attempted to delete a non-draft Inbox message")
	}
	if m.composeBody.Value() != "new unsent message" {
		t.Fatal("late send cleared new compose")
	}
}

func TestLeavingComposeDuringSendDoesNotStartAnotherDraft(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.activeTab = tabCompose
	m.composeBody.SetValue("body")
	m.composeSending = true
	if cmds := m.composeExitCmds(); len(cmds) != 0 {
		t.Fatal("leaving a pending send started a new draft")
	}
}

func TestSentDraftReconciliationKeepsOtherAccountCopy(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	draft := &models.EmailData{SourceID: "personal", AccountID: "personal", LocalID: "personal-draft", MessageID: "shared-id", UID: 42, Folder: "DRAFT", IsDraft: true}
	other := &models.EmailData{SourceID: "work", AccountID: "work", LocalID: "work-draft", MessageID: "shared-id", UID: 42, Folder: "DRAFT", IsDraft: true}
	m.timeline.emails = []*models.EmailData{draft, other}
	m.timeline.selectedEmail = other
	m.retireSentDraft(draft.MessageRef())
	if len(m.timeline.emails) != 1 || m.timeline.emails[0] != other || m.timeline.selectedEmail != other {
		t.Fatal("sent-draft reconciliation touched another account")
	}
}

func TestComposeSendRetiresRefreshedDraftRevision(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	original := &models.EmailData{MessageID: "old", UID: 42, Folder: "DRAFT", IsDraft: true}
	m.openTimelineDraftCompose(original, &models.EmailBody{To: "to@example.com", Subject: "Draft", TextPlain: "body"}, "")
	m.lastDraftUID = 43
	m.timeline.emails = []*models.EmailData{{MessageID: "new", UID: 43, Folder: "DRAFT", IsDraft: true}}
	m.Update(ComposeStatusMsg{Message: "Message sent!"})
	if len(m.timeline.emails) != 0 {
		t.Fatal("refreshed draft revision remains actionable after send")
	}
}
