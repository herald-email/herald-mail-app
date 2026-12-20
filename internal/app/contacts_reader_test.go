package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func contactsReader(t *testing.T, width, height int) *Model {
	t.Helper()
	m := contactsNavigationModel(t, width, height)
	m.demoMode = true
	m.Update(keyRunes("/"))
	for _, r := range "north" {
		m.Update(keyRune(r))
	}
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyTab))
	m.contactDetailEmails = []*models.EmailData{
		{Subject: "First message", MessageID: "shared", Folder: "INBOX", UID: 2, SourceID: "work", AccountID: "a"},
		{Subject: "Second message", MessageID: "shared", Folder: "Archive", UID: 8, SourceID: "other", AccountID: "b"},
	}
	return m
}

func openContactReaderFixture(t *testing.T, m *Model, row int) {
	t.Helper()
	m.contactDetailIdx = row
	m.Update(keyCode(tea.KeyEnter))
	email := m.contactDetailEmails[row]
	body := &models.EmailBody{TextPlain: strings.Repeat("Visible text\n\n", 45), Attachments: []models.Attachment{
		{Filename: fmt.Sprintf("file-%d.pdf", row), PartPath: "1", Size: 184320},
		{Filename: fmt.Sprintf("data-%d.csv", row), PartPath: "2", Size: 1024},
	}}
	m.Update(EmailBodyMsg{MessageRef: email.MessageRef(), MessageID: email.MessageID, Body: body})
}

func contactScreen(t *testing.T, m *Model) string {
	t.Helper()
	view := stripANSI(m.View().Content)
	assertFitsWidth(t, m.windowWidth, view)
	assertFitsHeight(t, m.windowHeight, view)
	return view
}

func TestContactsReaderNorthstarDemoParity(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	b := backend.NewDemoBackend()
	emails, err := b.GetContactEmails("billing@northstar-cloud.example", 20)
	if err != nil || len(emails) != 2 {
		t.Fatalf("expected two Northstar emails: %v", err)
	}
	for row, email := range emails {
		t.Run(email.Subject, func(t *testing.T) {
			m := contactsReader(t, 120, 40)
			m.backend = b
			m.contactDetailEmails = emails
			m.contactDetailIdx = row
			_, cmd := m.handleContactsKey(keyCode(tea.KeyEnter))
			msg := cmd().(EmailBodyMsg)
			m.Update(msg)
			fromTimeline, err := b.GetEmailByID(email.MessageID)
			if err != nil || fromTimeline == nil || fromTimeline.MessageRef() != msg.MessageRef || !fromTimeline.Date.Equal(m.contactPreviewEmail.Date) {
				t.Fatal("wrong identity or date")
			}
			timelineBody, err := b.FetchEmailBody(fromTimeline.Folder, fromTimeline.UID)
			if err != nil || len(timelineBody.Attachments) != len(m.contactPreviewBody.Attachments) {
				t.Fatal("wrong file count")
			}
			t.Logf("row %d ID %s folder %s UID %d local %s files %d", row+1, msg.MessageID, msg.Folder, msg.UID, email.Date.Local().Format(time.RFC1123), len(timelineBody.Attachments))
			view := contactScreen(t, m)
			stamp := email.Date.Local().Format("Mon, Jan 2, 2006 at 3:04 PM MST")
			requireHintSegments(t, view, email.Subject, stamp, "/north", "back to contact")
			requireHintSegments(t, stripANSI(strings.Join(renderPreviewHeaderLines(fromTimeline, timelineBody, "", false, 74, true), "\n")), stamp)
			if row == 0 {
				requireHintSegments(t, view, "northstar-orion-invoice.pdf", "180.0 KB", "Attachments (1)", "s: save")
				answers := topHelpAnswers(m, "save")
				if !strings.HasPrefix(answers, "s ") || strings.Contains(answers, "Timeline") {
					t.Fatalf("wrong Save route: %s", answers)
				}
				m.Update(keyRunes("s"))
				requireHintSegments(t, contactScreen(t, m), "Save to:", "northstar-orion-invoice.pdf")
				m.Update(keyCode(tea.KeyEsc))
			} else {
				requireHintSegments(t, view, "No attachments")
				m.Update(keyRunes("s"))
				if strings.Contains(contactScreen(t, m), "Save to:") || strings.Contains(view, "s: save") {
					t.Fatal("offered Save for an empty file list")
				}
			}
			m.Update(keyCode(tea.KeyEsc))
			if m.contactDetailIdx != row || m.contactFocusPanel != 1 || m.contactPreviewEmail != nil {
				t.Fatal("did not return to the selected recent email")
			}
		})
	}
}

func TestContactsReaderSaveAndReturn(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, size := range [][2]int{{80, 18}, {80, 24}, {120, 40}, {220, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := contactsReader(t, size[0], size[1])
			b := &attachmentBackend{}
			m.backend = b
			m.timeline.selectedEmail = &models.EmailData{MessageID: "another"}
			m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "hidden.txt"}}}
			for row := range 2 {
				openContactReaderFixture(t, m, row)
				email, body := m.contactPreviewEmail, m.contactPreviewBody
				if m.attachmentsFolded() {
					m.Update(keyCode(tea.KeyF9))
				}
				m.Update(keyRunes("]"))
				m.Update(keyCode(tea.KeyDown))
				before := contactScreen(t, m)
				if m.contactPreviewScroll != 1 {
					t.Fatalf("initial scroll=%d, wrapped lines=%d\n%s", m.contactPreviewScroll, len(m.contactsPreviewSelectableRows()), before)
				}
				file := fmt.Sprintf("data-%d.csv", row)
				requireHintSegments(t, before, "s: save", file, "180.0 KB", "Visible text", "F9")
				m.Update(keyRunes("s"))
				requireHintSegments(t, contactScreen(t, m), file, "Save to:", "Esc: cancel", "F12: help")
				m.Update(keyRunes("?"))
				m.Update(keyCode(tea.KeyF12))
				requireHintSegments(t, contactScreen(t, m), "Save attachment")
				m.Update(keyCode(tea.KeyEsc))
				m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				// The temporary home can put a line break inside the filename.
				// Check the rendered prompt and the full edited destination separately.
				requireHintSegments(t, contactScreen(t, m), "Save to:", file, "?")
				if got, want := m.contactFiles.attachmentSaveInput.Value(), filepath.Join(os.Getenv("HOME"), "Downloads", file+"?"); got != want {
					t.Fatalf("save destination after Help and resize = %q, want %q", got, want)
				}
				m.Update(keyCode(tea.KeyEsc))
				if b.savedAttachment != nil || m.timeline.selectedAttachment != 0 || m.timeline.attachmentSavePrompt || m.contactPreviewEmail != email || m.contactPreviewBody != body || m.contactPreviewScroll != 1 {
					t.Fatalf("cancel changed reader: scroll=%d bodySame=%v emailSame=%v hiddenFileIndex=%d hiddenPrompt=%v saved=%v", m.contactPreviewScroll, m.contactPreviewBody == body, m.contactPreviewEmail == email, m.timeline.selectedAttachment, m.timeline.attachmentSavePrompt, b.savedAttachment)
				}
				m.Update(keyRunes("1"))
				m.Update(keyRunes("2"))
				if m.activeTab != tabContacts || m.contactPreviewEmail != email || m.contactPreviewScroll != 1 || m.contactPreviewBody != body {
					t.Fatal("workspace return lost the reader")
				}
				m.Update(keyCode(tea.KeyEsc))
				if m.contactDetail == nil || m.contactDetailIdx != row || m.contactFocusPanel != 1 || m.contactSearch != "north" || len(m.contactsFiltered) != 1 {
					t.Fatal("reader return lost the selected contact, query or recent index")
				}
			}
		})
	}
}

func TestContactsReaderResumeAfterRefresh(t *testing.T) {
	m := contactsReader(t, 80, 24)
	m.contactDetailIdx = 1
	m.Update(keyRunes("1"))
	m.Update(keyRunes("2"))
	m.Update(ContactsLoadedMsg{Contacts: m.contactsList})
	if m.contactDetail == nil || m.contactFocusPanel != 1 || m.contactDetailIdx != 1 || len(m.contactsFiltered) != 1 || m.contactSearch != "north" {
		t.Fatal("switching workspaces dropped filtered detail")
	}
	requireHintSegments(t, contactScreen(t, m), "Recent Emails (2/2)", "Second message", "/north")
}

func TestContactsReaderMappedFileCommands(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := contactsReader(t, 80, 18)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  contacts:\n    normal:\n      f11: mail.attachments_toggle\n      a: mail.attachment_next\n      b: mail.attachment_prev\n      w: mail.attachment_save\n")); err != nil {
		t.Fatal(err)
	}
	openContactReaderFixture(t, m, 0)
	requireHintSegments(t, contactScreen(t, m), "F11", "w: save", "b/a")
	m.Update(keyCode(tea.KeyF11))
	m.Update(keyRunes("a"))
	m.Update(keyRunes("w"))
	requireHintSegments(t, contactScreen(t, m), "Save to:", "data-0.csv")
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyRunes("b"))
	m.Update(keyRunes("w"))
	requireHintSegments(t, contactScreen(t, m), "Save to:", "file-0.pdf")
	m.Update(keyCode(tea.KeyEsc))
	if !strings.HasPrefix(topHelpAnswers(m, "download"), "w ") {
		t.Fatal("Help missed remapped Save")
	}
}

type scopedContactFilesBackend struct {
	attachmentBackend
	ref models.MessageRef
}

func (b *scopedContactFilesBackend) GetMessage(_ context.Context, ref models.MessageRef) (backend.MessageReadResult, error) {
	b.ref = ref
	return backend.MessageReadResult{Body: &models.EmailBody{Attachments: []models.Attachment{
		{Filename: "data-1.csv", PartPath: "1", Data: []byte("wrong")},
		{Filename: "data-1.csv", PartPath: "2", Data: []byte("right")},
	}}}, nil
}

func TestContactsReaderSaveUsesScopedPart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.Mkdir(filepath.Join(home, "Downloads"), 0700); err != nil {
		t.Fatal(err)
	}
	m := contactsReader(t, 120, 40)
	b := &scopedContactFilesBackend{}
	m.backend = b
	openContactReaderFixture(t, m, 1)
	want := m.contactPreviewEmail.MessageRef()
	m.Update(keyRunes("]"))
	m.Update(keyRunes("s"))
	_, cmd, handled := m.handleOverlayKey(keyCode(tea.KeyEnter))
	if !handled || cmd == nil {
		t.Fatal("no attachment save command")
	}
	m.Update(cmd())
	if b.ref != want || b.savedAttachment == nil || string(b.savedAttachment.Data) != "right" || b.fetchedID != "" {
		t.Fatal("save lost account, folder or MIME part identity")
	}
	requireHintSegments(t, contactScreen(t, m), "Saved")
}

func TestContactsReaderInterruptedBodyLoad(t *testing.T) {
	m := contactsReader(t, 120, 40)
	b := backend.NewDemoBackend()
	m.backend = b
	emails, err := b.GetContactEmails("billing@northstar-cloud.example", 20)
	if err != nil || len(emails) != 2 {
		t.Fatal("missing demo messages")
	}
	m.contactDetailEmails = emails
	_, loadContact := m.handleContactsKey(keyCode(tea.KeyEnter))
	m.Update(keyRunes("1"))
	m.timeline.selectedEmail = emails[1]
	m.timeline.bodyLoading = true
	loadTimeline := m.loadEmailBodyForRefCmd(emails[1].MessageRef())
	m.Update(loadTimeline())
	if m.timeline.body == nil || m.timeline.bodyLoading || !m.contactPreviewLoading {
		t.Fatal("pending Contacts fetch intercepted Timeline body")
	}
	m.Update(loadContact())
	m.Update(keyRunes("2"))
	requireHintSegments(t, contactScreen(t, m), "northstar-orion-invoice.pdf")
	if !strings.Contains(m.timeline.body.TextPlain, "storage replication") {
		t.Fatal("wrong Timeline body after switching workspaces")
	}
}

func TestContactsReaderSavePromptOwnsFile(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	m := contactsReader(t, 80, 18)
	b := &attachmentBackend{}
	m.backend = b
	openContactReaderFixture(t, m, 0)
	m.contactPreviewBody.Attachments[0].Filename = "../invoice.pdf"
	m.Update(keyRunes("s"))
	view := contactScreen(t, m)
	if strings.Contains(view, "back to contact") {
		t.Fatal("contradictory Esc target in save prompt")
	}
	requireHintSegments(t, view, "Downloads/invoice.pdf", "Esc: cancel")
	m.Update(keyCode(tea.KeyF1))
	if m.activeTab != tabContacts {
		t.Fatal("Save leaked a global tab key")
	}
	m.contactPreviewEmail = m.contactDetailEmails[1]
	_, cmd, _ := m.handleOverlayKey(keyCode(tea.KeyEnter))
	if cmd != nil || b.savedAttachment != nil {
		t.Fatal("stale selection authorized saving another message")
	}
}

func TestContactsReaderResumeFromFullTimeline(t *testing.T) {
	m := contactsReader(t, 120, 40)
	openContactReaderFixture(t, m, 1)
	m.Update(keyRunes("1"))
	m.timeline.selectedEmail = &models.EmailData{MessageID: "other", Subject: "Hidden full reader"}
	m.timeline.bodyMessageID = "other"
	m.timeline.body = &models.EmailBody{TextPlain: "Other content"}
	m.timeline.fullScreen = true
	m.Update(keyRunes("2"))
	if m.activeTab != tabContacts || m.timeline.fullScreen {
		t.Fatal("Timeline full-screen reader covers resumed Contacts")
	}
	requireHintSegments(t, contactScreen(t, m), "Second message", "/north")
}

func TestContactsReaderReopenCancelledRequest(t *testing.T) {
	m := contactsReader(t, 120, 40)
	b := backend.NewDemoBackend()
	m.backend = b
	m.contactDetailEmails, _ = b.GetContactEmails("billing@northstar-cloud.example", 20)
	_, first := m.handleContactsKey(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyEsc))
	_, second := m.handleContactsKey(keyCode(tea.KeyEnter))
	m.Update(first())
	m.Update(second())
	requireHintSegments(t, contactScreen(t, m), "northstar-orion-invoice.pdf")
}

func TestContactsReaderLocalMidnight(t *testing.T) {
	m := contactsReader(t, 80, 18)
	date := time.Date(2026, 3, 31, 0, 15, 0, 0, time.UTC)
	if date.Local().Day() == date.Day() {
		date = time.Date(2026, 3, 31, 0, 15, 0, 0, time.FixedZone("East", 14*60*60))
	}
	m.contactDetailEmails[0].Date = date
	requireHintSegments(t, contactScreen(t, m), date.Local().Format("2006-01-02"))
	openContactReaderFixture(t, m, 0)
	want := date.Local().Format("Jan 2 3:04 PM MST")
	requireHintSegments(t, contactScreen(t, m), want)
	requireHintSegments(t, stripANSI(strings.Join(m.compactPreviewHeaderLines(m.contactPreviewEmail, m.contactPreviewBody, "", 46, true), "\n")), want)
}
