package app

import (
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestDirectComposeLocalImageRequiresSelectionAndCanRetry(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	m := New(&stubBackend{}, appsmtp.New(alice.Config("")), alice.Address, nil, false)
	m.activeTab = tabCompose
	m.composeTo.SetValue(testmail.DefaultBobAddress)
	m.composeSubject.SetValue("Illustration")
	const md = "![diagram](/chosen/diagram.png)"
	m.composeBody.SetValue(md)
	msg := m.sendCompose()().(ComposeStatusMsg)
	if msg.Err == nil || !strings.Contains(msg.Message, "attach") || len(lab.CapturedSMTP()) != 0 {
		t.Fatalf("expected attach instruction before sending, got %v", msg.Err)
	}
	m.Update(msg)
	if m.composeSending || m.composeBody.Value() != md || m.activeTab != tabCompose {
		t.Fatal("failed image authorization discarded or locked the message")
	}
	m.composeAttachments = []models.ComposeAttachment{{Path: "/chosen/diagram.png", Filename: "diagram.png", Data: []byte("snapshot")}}
	retry := m.sendCompose()().(ComposeStatusMsg)
	if retry.Err != nil {
		t.Fatal(retry.Err)
	}
	sent := lab.CapturedSMTP()
	if len(sent) != 1 || !strings.Contains(string(sent[0].Data), "cid:img001@herald") || strings.Contains(string(sent[0].Data), "Content-Disposition: attachment") {
		t.Fatal("expected a single inline part after selecting the file")
	}
}
