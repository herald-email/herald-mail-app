package backend

import (
	"bytes"
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestLocalBackendUsesVirtualMailLabForSendDraftAndReply(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))

	b, err := NewLocal(cfg, "", nil)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	defer b.Close()
	if err := b.mailSource.Connect(context.Background()); err != nil {
		t.Fatalf("connect virtual IMAP: %v", err)
	}

	if err := b.SendEmail(bob.Address, "Backend send", "Hello Bob.", alice.Address); err != nil {
		t.Fatalf("SendEmail: %v", err)
	}
	lab.WaitForSubject(bob.Address, "INBOX", "Backend send")
	lab.WaitForSubject(alice.Address, "Sent", "Backend send")

	draftUID, draftFolder, err := b.SaveDraft(bob.Address, "", "", "Backend draft", "Draft body")
	if err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}
	if draftUID == 0 || draftFolder != "Drafts" {
		t.Fatalf("draft saved to uid=%d folder=%q, want nonzero Drafts", draftUID, draftFolder)
	}
	lab.WaitForSubject(alice.Address, "Drafts", "Backend draft")

	originalRaw := []byte("From: " + bob.Address + "\r\n" +
		"To: " + alice.Address + "\r\n" +
		"Subject: Backend original\r\n" +
		"Date: Wed, 20 May 2026 10:00:00 -0700\r\n" +
		"Message-ID: <backend-original@herald.test>\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"\r\n" +
		"Original body.\r\n")
	original := alice.AppendEML("INBOX", originalRaw)
	if err := b.cache.CacheEmail(&models.EmailData{
		MessageID:   original.MessageID,
		UID:         original.UID,
		Sender:      bob.Address,
		Subject:     "Backend original",
		Date:        time.Date(2026, 5, 20, 10, 0, 0, 0, time.FixedZone("PDT", -7*60*60)),
		Folder:      "INBOX",
		LastUpdated: time.Now(),
	}); err != nil {
		t.Fatalf("cache original: %v", err)
	}

	if err := b.ReplyToEmail(original.MessageID, "Thanks for the note."); err != nil {
		t.Fatalf("ReplyToEmail: %v", err)
	}
	lab.WaitForSubject(bob.Address, "INBOX", "Re: Backend original")

	captured := lab.CapturedSMTP()
	if len(captured) < 2 {
		t.Fatalf("captured SMTP count = %d, want at least send and reply", len(captured))
	}
	reply := captured[len(captured)-1].Data
	if !bytes.Contains(reply, []byte("In-Reply-To: <backend-original@herald.test>")) {
		t.Fatalf("reply missing In-Reply-To header:\n%s", string(reply))
	}
	if !strings.Contains(string(reply), "Thanks for the note.") {
		t.Fatalf("reply missing top note:\n%s", string(reply))
	}
}

func TestLocalBackendDeleteEmailsByRefMovesBatchToTrashInVirtualMailLab(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))

	b, err := NewLocal(cfg, "", nil)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	defer b.Close()
	if err := b.mailSource.Connect(context.Background()); err != nil {
		t.Fatalf("connect virtual IMAP: %v", err)
	}

	subjects := make([]string, 0, 5)
	for i := 1; i <= 5; i++ {
		subject := fmt.Sprintf("Bulk delete virtual lab %02d", i)
		subjects = append(subjects, subject)
		raw := []byte(fmt.Sprintf("From: %s\r\n"+
			"To: %s\r\n"+
			"Subject: %s\r\n"+
			"Date: Wed, 20 May 2026 10:%02d:00 -0700\r\n"+
			"Message-ID: <bulk-delete-%02d@herald.test>\r\n"+
			"Content-Type: text/plain; charset=utf-8\r\n"+
			"\r\n"+
			"Bulk delete body %02d.\r\n", bob.Address, alice.Address, subject, i, i, i))
		alice.AppendEML("INBOX", raw)
	}

	if err := b.mailSource.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
		t.Fatalf("ProcessEmailsIncremental: %v", err)
	}
	emails, err := b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatalf("GetTimelineEmails: %v", err)
	}
	refs := make([]models.MessageRef, 0, len(subjects))
	for _, subject := range subjects {
		var found *models.EmailData
		for _, email := range emails {
			if email.Subject == subject {
				found = email
				break
			}
		}
		if found == nil {
			t.Fatalf("cached subject %q not found", subject)
		}
		refs = append(refs, found.MessageRef())
	}

	if err := b.DeleteEmailsByRef(refs); err != nil {
		t.Fatalf("DeleteEmailsByRef: %v", err)
	}

	emails, err = b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatalf("GetTimelineEmails after delete: %v", err)
	}
	for _, subject := range subjects {
		for _, email := range emails {
			if email.Subject == subject {
				t.Fatalf("deleted subject %q remained in cache", subject)
			}
		}
		lab.WaitForSubject(alice.Address, "Trash", subject)
	}
}

func TestLocalBackendArchiveEmailsByRefMovesBatchToArchiveInVirtualMailLab(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))

	b, err := NewLocal(cfg, "", nil)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	defer b.Close()
	if err := b.mailSource.Connect(context.Background()); err != nil {
		t.Fatalf("connect virtual IMAP: %v", err)
	}

	subjects := make([]string, 0, 5)
	for i := 1; i <= 5; i++ {
		subject := fmt.Sprintf("Bulk archive virtual lab %02d", i)
		subjects = append(subjects, subject)
		raw := []byte(fmt.Sprintf("From: %s\r\n"+
			"To: %s\r\n"+
			"Subject: %s\r\n"+
			"Date: Wed, 20 May 2026 11:%02d:00 -0700\r\n"+
			"Message-ID: <bulk-archive-%02d@herald.test>\r\n"+
			"Content-Type: text/plain; charset=utf-8\r\n"+
			"\r\n"+
			"Bulk archive body %02d.\r\n", bob.Address, alice.Address, subject, i, i, i))
		alice.AppendEML("INBOX", raw)
	}

	if err := b.mailSource.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
		t.Fatalf("ProcessEmailsIncremental: %v", err)
	}
	emails, err := b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatalf("GetTimelineEmails: %v", err)
	}
	refs := make([]models.MessageRef, 0, len(subjects))
	for _, subject := range subjects {
		var found *models.EmailData
		for _, email := range emails {
			if email.Subject == subject {
				found = email
				break
			}
		}
		if found == nil {
			t.Fatalf("cached subject %q not found", subject)
		}
		refs = append(refs, found.MessageRef())
	}

	if err := b.ArchiveEmailsByRef(refs); err != nil {
		t.Fatalf("ArchiveEmailsByRef: %v", err)
	}

	emails, err = b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatalf("GetTimelineEmails after archive: %v", err)
	}
	for _, subject := range subjects {
		for _, email := range emails {
			if email.Subject == subject {
				t.Fatalf("archived subject %q remained in cache", subject)
			}
		}
		lab.WaitForSubject(alice.Address, "Archive", subject)
	}
}

func TestLocalBackendSendComposePreservesSignatureLineBreaksInVirtualMailLab(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))

	b, err := NewLocal(cfg, "", nil)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	defer b.Close()

	body := strings.Join([]string{
		"Release smoke:",
		"",
		"-- ",
		"Cheers, Anton",
		"Sent with Herald · https://herald-mail.app",
	}, "\n")
	if err := b.SendCompose(ComposeSendRequest{
		From:         alice.Address,
		To:           bob.Address,
		Subject:      "Virtual signature line breaks",
		MarkdownBody: body,
	}); err != nil {
		t.Fatalf("SendCompose: %v", err)
	}
	lab.WaitForSubject(bob.Address, "INBOX", "Virtual signature line breaks")

	captured := lab.CapturedSMTP()
	if len(captured) != 1 {
		t.Fatalf("captured SMTP count = %d, want 1", len(captured))
	}
	raw := string(captured[0].Data)
	normalizedRaw := strings.ReplaceAll(raw, "\r\n", "\n")
	for _, want := range []string{
		"--<br>",
		"Cheers, Anton<br>",
		"-- \nCheers, Anton",
		"Cheers, Anton\nSent with Herald",
	} {
		if !strings.Contains(normalizedRaw, want) {
			t.Fatalf("outgoing MIME missing preserved signature line %q:\n%s", want, raw)
		}
	}
}

func TestLocalBackendFetchesVirtualMailScenarios(t *testing.T) {
	names := []testmail.ScenarioName{
		testmail.ScenarioPlainThread,
		testmail.ScenarioCalendlyInvite,
		testmail.ScenarioNewsletterTable,
		testmail.ScenarioReceiptHTML,
		testmail.ScenarioMalformedCharset,
		testmail.ScenarioInlineCIDImage,
		testmail.ScenarioLongLinkTracking,
		testmail.ScenarioUnsubscribeHeaders,
		testmail.ScenarioPromptInjection,
	}

	for _, name := range names {
		t.Run(string(name), func(t *testing.T) {
			seeded := testmail.StartScenario(t, name)
			backendByAccount := make(map[string]*LocalBackend)
			t.Cleanup(func() {
				for _, b := range backendByAccount {
					_ = b.Close()
				}
			})

			getBackend := func(account string) *LocalBackend {
				if b := backendByAccount[account]; b != nil {
					return b
				}
				virtualAccount := seeded.Lab.Account(account)
				if virtualAccount == nil {
					t.Fatalf("missing virtual account %q", account)
				}
				cacheName := strings.NewReplacer("@", "_", ".", "_").Replace(account) + ".db"
				b, err := NewLocal(virtualAccount.Config(filepath.Join(t.TempDir(), cacheName)), "", nil)
				if err != nil {
					t.Fatalf("NewLocal(%s): %v", account, err)
				}
				if err := b.mailSource.Connect(context.Background()); err != nil {
					t.Fatalf("connect virtual IMAP for %s: %v", account, err)
				}
				backendByAccount[account] = b
				return b
			}

			for _, msg := range seeded.Messages {
				ref, ok := seeded.Refs[msg.Key]
				if !ok {
					t.Fatalf("missing ref for %q", msg.Key)
				}
				body, err := getBackend(msg.Account).FetchEmailBody(ref.Folder, ref.UID)
				if err != nil {
					t.Fatalf("FetchEmailBody(%s/%s/%d): %v", msg.Account, ref.Folder, ref.UID, err)
				}
				if body.Subject != msg.Subject {
					t.Fatalf("%s subject = %q, want %q", msg.Key, body.Subject, msg.Subject)
				}
				if body.MessageID != msg.MessageID {
					t.Fatalf("%s message ID = %q, want %q", msg.Key, body.MessageID, msg.MessageID)
				}
				if strings.TrimSpace(body.TextPlain) == "" && strings.TrimSpace(body.TextHTML) == "" && len(body.InlineImages) == 0 {
					t.Fatalf("%s fetched no previewable body content: %+v", msg.Key, body)
				}

				switch name {
				case testmail.ScenarioCalendlyInvite:
					if !strings.Contains(body.TextPlain, "Bob invited you") || !strings.Contains(body.TextHTML, "Join meeting") {
						t.Fatalf("calendly-like body lost expected text/html parts: %+v", body)
					}
				case testmail.ScenarioMalformedCharset:
					if !strings.Contains(body.TextPlain, "fall back without blanking") {
						t.Fatalf("malformed charset fallback missing readable text: %q", body.TextPlain)
					}
				case testmail.ScenarioInlineCIDImage:
					if len(body.InlineImages) != 1 || body.InlineImages[0].ContentID != "chart-001@herald.test" {
						t.Fatalf("inline CID images = %#v, want chart-001@herald.test", body.InlineImages)
					}
				case testmail.ScenarioUnsubscribeHeaders:
					wantListID := ""
					if msg.Key == "one-click" {
						wantListID = "Herald Digest <digest.herald.test>"
					}
					if body.ListID != wantListID {
						t.Errorf("%s body List-ID = %q, want %q", msg.Key, body.ListID, wantListID)
					}
					preview, err := getBackend(msg.Account).FetchPreviewBody(msg.MessageID, ref.Folder, ref.UID)
					if err != nil || preview == nil || preview.ListID != wantListID {
						t.Fatalf("%s preview = %+v, err = %v, want List-ID %q", msg.Key, preview, err, wantListID)
					}
					switch msg.Key {
					case "one-click":
						if body.ListUnsubscribe != "<https://unsubscribe.herald.test/one-click>" {
							t.Fatalf("one-click List-Unsubscribe = %q", body.ListUnsubscribe)
						}
						if body.ListUnsubscribePost != "List-Unsubscribe=One-Click" {
							t.Fatalf("one-click List-Unsubscribe-Post = %q", body.ListUnsubscribePost)
						}
					case "mailto":
						if body.ListUnsubscribe != "<mailto:unsubscribe@herald.test?subject=unsubscribe>" {
							t.Fatalf("mailto List-Unsubscribe = %q", body.ListUnsubscribe)
						}
						if body.ListUnsubscribePost != "" {
							t.Fatalf("mailto List-Unsubscribe-Post = %q, want empty", body.ListUnsubscribePost)
						}
					case "no-header":
						if body.ListUnsubscribe != "" || body.ListUnsubscribePost != "" {
							t.Fatalf("no-header unsubscribe headers = %q / %q", body.ListUnsubscribe, body.ListUnsubscribePost)
						}
					}
				}
			}
		})
	}
}

func TestLocalBackendMoveEmailInVirtualMailLab(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	b, err := NewLocal(alice.Config(filepath.Join(t.TempDir(), "move-cache.db")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err := b.mailSource.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	subject := "Move to chosen folder"
	alice.AppendEML("INBOX", []byte("From: sender@example.test\r\nTo: "+alice.Address+"\r\nSubject: "+subject+"\r\nMessage-ID: <chosen-folder@herald.test>\r\n\r\nMove body\r\n"))
	if err := b.mailSource.ProcessEmailsIncremental(context.Background(), "INBOX"); err != nil {
		t.Fatal(err)
	}
	rows, err := b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatal(err)
	}
	var target *models.EmailData
	for _, row := range rows {
		if row.Subject == subject {
			target = row
			break
		}
	}
	if target == nil {
		t.Fatal("fixture missing from cache")
	}
	if err := b.MoveEmail(target.MessageID, "INBOX", "Archive"); err != nil {
		t.Fatal(err)
	}
	lab.WaitForSubject(alice.Address, "Archive", subject)
	rows, err = b.GetTimelineEmails("INBOX")
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.MessageID == target.MessageID {
			t.Fatal("moved row remained in source cache")
		}
	}
	status, err := b.GetFolderStatus([]string{"INBOX", "Archive"})
	if err != nil {
		t.Fatal(err)
	}
	if status["INBOX"].Total != 0 || status["Archive"].Total != 1 {
		t.Fatalf("wrong IMAP move counts: %+v", status)
	}
}

func TestLocalBackendComposeIdentityInVirtualMailLab(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	b, err := NewLocal(alice.Config(filepath.Join(t.TempDir(), "identity.db")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err = b.mailSource.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	from := "Shopping <shopping@herald.test>"
	if err = b.SendCompose(ComposeSendRequest{From: from, To: bob.Address, Subject: "Alias sender", MarkdownBody: "hello"}); err != nil {
		t.Fatal(err)
	}
	lab.WaitForSubject(bob.Address, "INBOX", "Alias sender")
	sent := lab.CapturedSMTP()
	if len(sent) != 1 || sent[0].From != "shopping@herald.test" || !bytes.Contains(sent[0].Data, []byte("shopping@herald.test>")) {
		t.Fatalf("unexpected identity SMTP: %+v", sent)
	}
	raw, err := appsmtp.BuildDraftMessage(from, bob.Address, "", "", "Alias draft", "body")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = b.SaveRawDraft(raw); err != nil {
		t.Fatal(err)
	}
	lab.WaitForSubject(alice.Address, "Drafts", "Alias draft")
}

func TestVirtualMailLabSentDraftIsRemovedAndCannotSendAgain(t *testing.T) {
	lab := testmail.Start(t)
	alice := lab.Account(testmail.DefaultAliceAddress)
	bob := lab.Account(testmail.DefaultBobAddress)
	b, err := NewLocal(alice.Config(filepath.Join(t.TempDir(), "draft-send.db")), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if err = b.mailSource.Connect(context.Background()); err != nil {
		t.Fatal(err)
	}
	uid, folder, err := b.SaveDraft(bob.Address, "", "", "Send once", "draft body")
	if err != nil {
		t.Fatal(err)
	}
	if err = b.SendDraft(uid, folder); err != nil {
		t.Fatal(err)
	}
	lab.WaitForSubject(bob.Address, "INBOX", "Send once")
	drafts, err := b.ListDrafts()
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range drafts {
		if d.UID == uid {
			t.Fatal("sent provider draft remains")
		}
	}
	if err = b.SendDraft(uid, folder); err == nil {
		t.Fatal("deleted draft accepted another send")
	}
	if got := len(lab.CapturedSMTP()); got != 1 {
		t.Fatalf("delivered %d messages, want one", got)
	}
}
