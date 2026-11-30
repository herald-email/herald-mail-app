package smtp

import (
	"net/mail"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestBuildPreservedMIMEMessage_SafeModePreservesHTMLAndCIDImages(t *testing.T) {
	msg, err := BuildPreservedMIMEMessage(PreservedMessageRequest{
		Kind:            models.PreservedMessageKindForward,
		Mode:            models.PreservationModeSafe,
		From:            "me@example.com",
		To:              "you@example.com",
		Subject:         "Fwd: Styled update",
		TopNoteMarkdown: "FYI **team**",
		Original: models.PreservedMessageOriginal{
			Sender:    "sender@example.com",
			Subject:   "Styled update",
			Date:      time.Date(2026, 4, 28, 9, 30, 0, 0, time.UTC),
			TextPlain: "Original plain",
			TextHTML:  `<div style="color: red" onclick="steal()"><script>bad()</script><img src="cid:logo1"><p>Original <b>HTML</b></p></div>`,
			InlineImages: []models.InlineImage{
				{ContentID: "logo1", MIMEType: "image/png", Data: []byte("png")},
			},
		},
	})
	if err != nil {
		t.Fatalf("BuildPreservedMIMEMessage: %v", err)
	}

	for _, want := range []string{
		"Content-Type: multipart/mixed",
		"Content-Type: multipart/related",
		"Content-Type: multipart/alternative",
		"<strong>team</strong>",
		`style="color: red"`,
		`src="cid:logo1"`,
		"Content-ID: <logo1>",
		"Original <b>HTML</b>",
	} {
		if !strings.Contains(msg, want) {
			t.Fatalf("preserved message missing %q:\n%s", want, msg)
		}
	}
	for _, forbidden := range []string{"<script", "onclick=", "bad()"} {
		if strings.Contains(msg, forbidden) {
			t.Fatalf("safe mode should strip %q:\n%s", forbidden, msg)
		}
	}
}

func TestBuildPreservedMIMEMessage_EncodesNonASCIIDisplayNameHeaders(t *testing.T) {
	msg, err := BuildPreservedMIMEMessage(PreservedMessageRequest{
		Kind:            models.PreservedMessageKindForward,
		Mode:            models.PreservationModeSafe,
		From:            "me@example.com",
		To:              "Любимая Катюшка <evgolubtsova@gmail.com>",
		Subject:         "Fwd: Camp update",
		TopNoteMarkdown: "Forwarding this along.",
		Original: models.PreservedMessageOriginal{
			Sender:    "sender@example.com",
			Subject:   "Camp update",
			TextPlain: "Original body",
		},
	})
	if err != nil {
		t.Fatalf("BuildPreservedMIMEMessage: %v", err)
	}
	parsed, err := mail.ReadMessage(strings.NewReader(msg))
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	toHeader := parsed.Header.Get("To")
	if strings.Contains(toHeader, "Любимая") {
		t.Fatalf("To header contains raw UTF-8 display name; want RFC 2047 encoded word: %q", toHeader)
	}
	if !strings.Contains(strings.ToLower(toHeader), "=?utf-8?") {
		t.Fatalf("To header = %q, want UTF-8 encoded word", toHeader)
	}
	to, err := mail.ParseAddress(toHeader)
	if err != nil {
		t.Fatalf("ParseAddress(%q): %v", toHeader, err)
	}
	if to.Name != "Любимая Катюшка" || to.Address != "evgolubtsova@gmail.com" {
		t.Fatalf("decoded To = %q <%s>, want Russian display name and address", to.Name, to.Address)
	}
}

func TestBuildPreservedMIMEMessage_PrivacyModeStripsRemoteImages(t *testing.T) {
	msg, err := BuildPreservedMIMEMessage(PreservedMessageRequest{
		Kind:            models.PreservedMessageKindReply,
		Mode:            models.PreservationModePrivacy,
		From:            "me@example.com",
		To:              "sender@example.com",
		Subject:         "Re: Tracking",
		TopNoteMarkdown: "Thanks",
		Original: models.PreservedMessageOriginal{
			Sender:    "sender@example.com",
			Subject:   "Tracking",
			TextPlain: "Open this",
			TextHTML:  `<p>Open this</p><img src="https://tracker.example/open.gif"><img src="cid:chart">`,
			InlineImages: []models.InlineImage{
				{ContentID: "chart", MIMEType: "image/png", Data: []byte("chart")},
			},
			MessageID: "<orig@example.com>",
		},
	})
	if err != nil {
		t.Fatalf("BuildPreservedMIMEMessage: %v", err)
	}
	if strings.Contains(msg, "tracker.example") {
		t.Fatalf("privacy mode should strip remote image URLs:\n%s", msg)
	}
	if !strings.Contains(msg, `src="cid:chart"`) {
		t.Fatalf("privacy mode should preserve cid images:\n%s", msg)
	}
}

func TestBuildPreservedMIMEMessage_ForwardAttachmentsIncludedAndOmitted(t *testing.T) {
	msg, err := BuildPreservedMIMEMessage(PreservedMessageRequest{
		Kind:            models.PreservedMessageKindForward,
		Mode:            models.PreservationModeSafe,
		From:            "me@example.com",
		To:              "you@example.com",
		Subject:         "Fwd: Files",
		TopNoteMarkdown: "See attached",
		Original: models.PreservedMessageOriginal{
			Sender:    "sender@example.com",
			Subject:   "Files",
			TextPlain: "Files attached",
			Attachments: []models.Attachment{
				{Filename: "report.pdf", MIMEType: "application/pdf", Data: []byte("pdf")},
				{Filename: "secret.pdf", MIMEType: "application/pdf", Data: []byte("secret")},
			},
		},
		OmittedOriginalAttachmentNames: []string{"secret.pdf"},
	})
	if err != nil {
		t.Fatalf("BuildPreservedMIMEMessage: %v", err)
	}
	if !strings.Contains(msg, `filename="report.pdf"`) {
		t.Fatalf("expected included original attachment:\n%s", msg)
	}
	if strings.Contains(msg, `filename="secret.pdf"`) || strings.Contains(msg, "c2VjcmV0") {
		t.Fatalf("expected omitted original attachment to be absent:\n%s", msg)
	}
}

func TestBuildPreservedMIMEMessage_ReplyThreadingHeaders(t *testing.T) {
	msg, err := BuildPreservedMIMEMessage(PreservedMessageRequest{
		Kind:            models.PreservedMessageKindReply,
		Mode:            models.PreservationModeSafe,
		From:            "me@example.com",
		To:              "sender@example.com",
		Subject:         "Re: Hello",
		TopNoteMarkdown: "Replying",
		Original: models.PreservedMessageOriginal{
			Sender:     "sender@example.com",
			Subject:    "Hello",
			TextPlain:  "Original",
			MessageID:  "<orig@example.com>",
			References: "<root@example.com>",
		},
	})
	if err != nil {
		t.Fatalf("BuildPreservedMIMEMessage: %v", err)
	}
	if !strings.Contains(msg, "In-Reply-To: <orig@example.com>\r\n") {
		t.Fatalf("expected In-Reply-To header:\n%s", msg)
	}
	if !strings.Contains(msg, "References: <root@example.com> <orig@example.com>\r\n") {
		t.Fatalf("expected References chain:\n%s", msg)
	}
}

func TestPreservedDraftRetainsBccButOutgoingMessageDoesNot(t *testing.T) {
	req := PreservedMessageRequest{From: "me@example.com", To: "you@example.com", BCC: "hidden@example.com", TopNoteMarkdown: "note"}
	draft, err := BuildPreservedDraftMessage(req)
	if err != nil {
		t.Fatal(err)
	}
	sent, err := BuildPreservedMIMEMessage(req)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(draft, "Bcc: hidden@example.com\r\n") {
		t.Fatal("draft lost Bcc")
	}
	if strings.Contains(sent, "Bcc:") {
		t.Fatal("sent MIME exposed Bcc")
	}
}
