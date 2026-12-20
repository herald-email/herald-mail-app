package app

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestForwardFileFocusAndRecovery(t *testing.T) {
	m := newPreservedComposeModel()
	m.loading = false
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openTimelineForwardCompose(m.composePreserved.email, &models.EmailBody{
		TextPlain:   "Original body",
		Attachments: []models.Attachment{{Filename: "report.pdf", Data: []byte("pdf")}, {Filename: "table.csv", Data: []byte("csv")}},
	}, "")
	for _, field := range []int{composeFieldTo, composeFieldSubject, composeFieldBody, composeFieldOriginalMessage} {
		if m.composeField != field {
			t.Fatalf("focus = %d, want %d", m.composeField, field)
		}
		view := stripANSI(m.View().Content)
		if strings.Contains(view, "x remove") || strings.Contains(view, "x: toggle") || !strings.Contains(view, "Tab to files") {
			t.Errorf("field %d should direct user to files without offering x", field)
		}
		m.Update(keyRunes("x"))
		if !m.composePreserved.forwardedAttachments[0].Include {
			t.Fatal("x removed file outside list")
		}
		m.Update(keyCode(tea.KeyTab))
	}
	if m.composeField != composeFieldForwardedAttachments || !strings.Contains(m.composeTo.Value(), "x") || !strings.Contains(m.composeSubject.Value(), "x") || m.composeBody.Value() != "x" {
		t.Fatalf("expected literal x and files focus, got %q %q %q field %d", m.composeTo.Value(), m.composeSubject.Value(), m.composeBody.Value(), m.composeField)
	}
	m.Update(keyRunes("x"))
	for _, size := range [][2]int{{120, 40}, {80, 24}, {80, 18}, {50, 15}, {220, 50}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := stripANSI(m.View().Content)
		if size[0] == 50 {
			continue
		}
		assertFitsHeight(t, size[1], view)
		assertFitsWidth(t, size[0], view)
		for _, want := range []string{"1/2 kept", "> [removed] report.pdf", "[include] table.csv", "x include", "Esc"} {
			if !strings.Contains(view, want) {
				t.Errorf("at %v missing %q", size, want)
			}
		}
		if strings.Contains(view, "x remove") {
			t.Error("unselected file offers x")
		}
	}
	m.Update(keyRunes("j"))
	m.Update(keyRunes("x"))
	if m.composePreserved.forwardedAttachments[0].Include || m.composePreserved.forwardedAttachments[1].Include {
		t.Fatal("expected only second file to change")
	}
}

func TestForwardDraftResume(t *testing.T) {
	for _, mode := range []string{"demo", "virtual-lab"} {
		t.Run(mode, func(t *testing.T) {
			var b backend.Backend = backend.NewDemoBackend()
			if mode == "virtual-lab" {
				lab := testmail.Start(t)
				alice := lab.Account(testmail.DefaultAliceAddress)
				local, err := backend.NewLocal(alice.Config(filepath.Join(t.TempDir(), "forward.db")), "", nil)
				if err != nil {
					t.Fatal(err)
				}
				defer local.Close()
				b = local
			}
			m := New(b, nil, "me@example.test", nil, false)
			m.cfg = &config.Config{Compose: identityConfig()}
			m.loading, m.showDemoWelcome = false, false
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			body := &models.EmailBody{TextPlain: "Original text", Attachments: []models.Attachment{
				{Filename: "checklist.txt", Data: []byte("excluded")},
				{Filename: "routing.csv", Data: []byte("kept-csv")},
			}}
			m.openTimelineForwardCompose(&models.EmailData{MessageID: "msg", Sender: "news@example.test", Subject: "Routing"}, body, "")
			m.restoreComposeIdentity("public@example.test")
			m.composeTo.SetValue("rowan@example.test")
			m.composeBody.SetValue("KeepCSVx")
			m.composeField = composeFieldForwardedAttachments
			m.handleComposeKey(keyRunes("x"))
			saved := m.saveDraftCmd()().(DraftSavedMsg)
			if saved.Err != nil {
				t.Fatal(saved.Err)
			}
			m.Update(saved)
			if !strings.Contains(m.statusMessage, saved.Folder) || strings.Contains(strings.ToLower(m.statusMessage), "session") != (mode == "demo") {
				t.Errorf("missing draft resume location or scope: %q", m.statusMessage)
			}
			draft := &models.EmailData{UID: saved.UID, Folder: saved.Folder, IsDraft: true}
			if mode == "demo" {
				rows, err := b.GetTimelineEmails("Drafts")
				if err != nil || len(rows) < 2 || rows[0].UID != saved.UID || !rows[0].IsDraft || !rows[0].HasAttachments || rows[0].Subject != "Fwd: Routing" {
					t.Fatalf("missing session draft in Drafts: %+v, %v", rows, err)
				}
				draft = rows[0]
			}
			got, err := b.FetchEmailBody(draft.Folder, draft.UID)
			if err != nil {
				t.Fatal(err)
			}
			m.openTimelineDraftCompose(draft, got, "")
			if mailboxAddress(m.composeFromAddress()) != "public@example.test" || mailboxAddress(m.composeTo.Value()) != "rowan@example.test" || !strings.Contains(m.composeBody.Value(), "KeepCSVx") || len(m.composeAttachments) != 1 || m.composeAttachments[0].Filename != "routing.csv" || string(m.composeAttachments[0].Data) != "kept-csv" {
				t.Fatalf("wrong restored draft: %s %s %s %+v", m.composeFromAddress(), m.composeTo.Value(), m.composeBody.Value(), m.composeAttachments)
			}
		})
	}
}

func TestForwardSameFilenameKeepsSelectedPart(t *testing.T) {
	m := newPreservedComposeModel()
	m.backend = backend.NewDemoBackend()
	m.composeTo.SetValue("rowan@example.test")
	m.composeSubject.SetValue("Forward")
	files := m.composePreserved.forwardedAttachments
	files[1].Attachment.Filename = files[0].Attachment.Filename
	files[1].Include = false
	saved := m.saveDraftCmd()().(DraftSavedMsg)
	if saved.Err != nil {
		t.Fatal(saved.Err)
	}
	body, err := m.backend.FetchEmailBody(saved.Folder, saved.UID)
	if err != nil || len(body.Attachments) != 1 || string(body.Attachments[0].Data) != "pdf" {
		t.Fatalf("expected first part only, got %+v, %v", body.Attachments, err)
	}
}

func TestDemoAttachmentSaveIsSimulated(t *testing.T) {
	b := backend.NewDemoBackend()
	m := New(b, nil, "demo@demo.local", nil, false)
	m.loading, m.showDemoWelcome = false, false
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	path := filepath.Join(t.TempDir(), "report.csv")
	for _, contacts := range []bool{false, true} {
		msg := saveAttachmentCmd(b, models.MessageRef{}, &models.Attachment{Filename: "report.csv", Data: []byte("demo")}, path, contacts)()
		m.Update(msg)
		status := m.statusMessage
		if contacts {
			status = m.contactStatusMessage
		}
		if !strings.Contains(status, "Demo") || !strings.Contains(status, "no file written") || strings.Contains(status, path) {
			t.Errorf("contacts=%v misleading status %q", contacts, status)
		}
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("unexpected file: %v", err)
		}
	}
}

func TestForwardDraftHydratesOnlyKeptParts(t *testing.T) {
	m := newPreservedComposeModel()
	b := &preservedForwardSendBackend{attachment: &models.Attachment{Data: []byte("kept bytes")}}
	m.backend = b
	m.composeTo.SetValue("rowan@example.test")
	files := m.composePreserved.forwardedAttachments
	files[0].Attachment.Data = nil
	files[0].Attachment.PartPath = "2"
	files[1].Attachment.Data = nil
	files[1].Attachment.PartPath = "3"
	files[1].Include = false
	if saved := m.saveDraftCmd()().(DraftSavedMsg); saved.Err != nil || b.fetchedLookup != "2" {
		t.Errorf("wanted kept part 2, got %q, err = %v", b.fetchedLookup, saved.Err)
	}
	b.attachment = nil
	if saved := m.saveDraftCmd()().(DraftSavedMsg); saved.Err == nil {
		t.Error("missing kept file must not report successful draft save")
	}
}

func TestDemoForwardDraftShowsSessionAndIdentity(t *testing.T) {
	b := backend.NewMultiDemoBackend()
	if b == nil {
		t.Fatal("no demo accounts")
	}
	defer b.Close()
	m := New(b, nil, "reader@example.test", nil, false)
	m.loading, m.showDemoWelcome = false, false
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(DraftSavedMsg{UID: 50, Folder: "Drafts", SourceID: "work-mail"})
	if !strings.Contains(m.statusMessage, "session only") {
		t.Errorf("missing session notice for multi-demo: %q", m.statusMessage)
	}
	msg := saveAttachmentCmd(b, models.MessageRef{}, &models.Attachment{Filename: "report.csv", Data: []byte("demo")}, filepath.Join(t.TempDir(), "report.csv"), false)()
	m.Update(msg)
	if !strings.Contains(m.statusMessage, "no file written") {
		t.Errorf("misleading multi-demo save: %q", m.statusMessage)
	}
	m = New(backend.NewDemoBackend(), nil, "demo@demo.local", nil, false)
	m.loading, m.showDemoWelcome = false, false
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	m.openTimelineDraftCompose(&models.EmailData{IsDraft: true, MessageID: "draft", UID: 123, Folder: "Drafts"}, &models.EmailBody{From: "demo@demo.local", To: "rowan@example.test", TextPlain: "KeepCSV", Attachments: []models.Attachment{{Filename: "routing.csv", Data: []byte("demo")}}}, "")
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	view := stripANSI(m.View().Content)
	if !strings.Contains(view, "demo@demo.local") || !strings.Contains(view, "routing.csv") || !strings.Contains(view, "rowan@example.test") {
		t.Error("resume must show sender, recipient and kept file")
	}
}

func TestForwardDraftHydratesFromOriginalAccount(t *testing.T) {
	m := newPreservedComposeModel()
	b := &scopedContactFilesBackend{}
	m.backend = b
	m.composeTo.SetValue("rowan@example.test")
	original := &models.EmailData{MessageID: "same-id", SourceID: "work-mail", AccountID: "work", Folder: "Archive", UID: 9}
	m.composePreserved.email = original
	m.composePreserved.forwardedAttachments = []models.ForwardedAttachment{
		{Attachment: models.Attachment{Filename: "data-1.csv", PartPath: "1"}, Include: false},
		{Attachment: models.Attachment{Filename: "data-1.csv", PartPath: "2"}, Include: true},
	}
	want := original.MessageRef()
	save := m.saveDraftCmd()
	original.SourceID = "personal-mail"
	saved := save().(DraftSavedMsg)
	if saved.Err != nil || b.ref != want || b.fetchedID != "" {
		t.Fatalf("need snapshot of original source and MIME part, got %+v unscoped=%q err=%v", b.ref, b.fetchedID, saved.Err)
	}
}

func TestForwardDemoStepThreeAttachmentBytes(t *testing.T) {
	b := backend.NewDemoBackend()
	rows, err := b.SearchEmails("INBOX", "Step 3: Open and save attachments", false)
	if err != nil || len(rows) != 1 {
		t.Fatalf("Step 3 fixture missing, got %d: %v", len(rows), err)
	}
	original, err := b.FetchEmailBody(rows[0].Folder, rows[0].UID)
	if err != nil || len(original.Attachments) != 2 {
		t.Fatalf("missing demo files: %v", err)
	}
	for i, want := range []int{2048, 4096} {
		if got := original.Attachments[i]; len(got.Data) != want || got.Size != want {
			t.Errorf("file %s displays %d bytes but contains %d", got.Filename, got.Size, len(got.Data))
		}
	}
	m := New(b, nil, "demo@demo.local", nil, false)
	m.loading, m.showDemoWelcome = false, false
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.openTimelineForwardCompose(rows[0], original, "")
	m.composeTo.SetValue("rowan@example.test")
	m.composeBody.SetValue("KeepCSVx")
	m.composeField = composeFieldForwardedAttachments
	m.handleComposeKey(keyRunes("x"))
	saved := m.saveDraftCmd()().(DraftSavedMsg)
	if saved.Err != nil {
		t.Fatal(saved.Err)
	}
	got, err := b.FetchEmailBody(saved.Folder, saved.UID)
	if err != nil || len(got.Attachments) != 1 || !bytes.Equal(got.Attachments[0].Data, original.Attachments[1].Data) || !bytes.HasPrefix(got.Attachments[0].Data, []byte("ticket,")) {
		t.Errorf("expected identical nonempty CSV: %v", err)
	}
	m.openTimelineDraftCompose(&models.EmailData{IsDraft: true, MessageID: got.MessageID, UID: saved.UID, Folder: saved.Folder}, got, "")
	for _, h := range []int{40, 18} {
		if h == 18 {
			m.Update(tea.WindowSizeMsg{Width: 80, Height: h})
		}
		view := stripANSI(m.View().Content)
		if !strings.Contains(view, "KeepCSVx") || !strings.Contains(view, "herald-demo-routing.csv  (4.0 KB)") || strings.Contains(view, "checklist.txt") {
			t.Errorf("at %d rows expected note and exact stored file size", h)
		}
	}
}
