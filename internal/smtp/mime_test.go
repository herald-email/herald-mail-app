package smtp

import (
	"encoding/base64"
	"fmt"
	"github.com/herald-email/herald-mail-app/internal/models"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"os"
	"strings"
	"testing"
)

func TestBuildInlineImages_NoLocalPaths(t *testing.T) {
	html, inlines, err := BuildInlineImages("Hello **world**")
	if err != nil {
		t.Fatal(err)
	}
	if len(inlines) != 0 {
		t.Errorf("expected 0 inlines, got %d", len(inlines))
	}
	if !strings.Contains(html, "world") {
		t.Error("expected html to contain 'world'")
	}
}

func TestBuildInlineImages_LocalPath(t *testing.T) {
	tmpFile, err := os.CreateTemp("", "test-*.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tmpFile.Write([]byte("fakepng")); err != nil {
		t.Fatal(err)
	}
	tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	md := fmt.Sprintf("![logo](%s)", tmpFile.Name())
	html, inlines, err := BuildInlineImages(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(inlines) != 1 {
		t.Fatalf("expected 1 inline, got %d", len(inlines))
	}
	if !strings.Contains(html, "cid:") {
		t.Error("expected html to contain cid: reference")
	}
	if inlines[0].MIMEType != "image/png" {
		t.Errorf("expected image/png, got %s", inlines[0].MIMEType)
	}
}

func TestBuildInlineImages_HttpPathIgnored(t *testing.T) {
	md := "![logo](https://example.com/logo.png)"
	_, inlines, err := BuildInlineImages(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(inlines) != 0 {
		t.Errorf("expected 0 inlines for http path, got %d", len(inlines))
	}
}

func TestBuildInlineImages_MultipleImages(t *testing.T) {
	tmp1, _ := os.CreateTemp("", "test1-*.png")
	tmp1.Write([]byte("png1"))
	tmp1.Close()
	defer os.Remove(tmp1.Name())

	tmp2, _ := os.CreateTemp("", "test2-*.jpg")
	tmp2.Write([]byte("jpg1"))
	tmp2.Close()
	defer os.Remove(tmp2.Name())

	md := fmt.Sprintf("![a](%s) ![b](%s)", tmp1.Name(), tmp2.Name())
	html, inlines, err := BuildInlineImages(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(inlines) != 2 {
		t.Fatalf("expected 2 inlines, got %d", len(inlines))
	}
	if inlines[0].ContentID == inlines[1].ContentID {
		t.Error("expected unique Content-IDs for each inline image")
	}
	if inlines[0].MIMEType != "image/png" {
		t.Errorf("expected image/png for first image, got %s", inlines[0].MIMEType)
	}
	if inlines[1].MIMEType != "image/jpeg" {
		t.Errorf("expected image/jpeg for second image, got %s", inlines[1].MIMEType)
	}
	if strings.Count(html, "cid:") != 2 {
		t.Errorf("expected 2 cid: references in html, got %d", strings.Count(html, "cid:"))
	}
}

func TestBuildInlineImages_CIDSubstitution(t *testing.T) {
	tmpFile, _ := os.CreateTemp("", "test-*.gif")
	tmpFile.Write([]byte("gif"))
	tmpFile.Close()
	defer os.Remove(tmpFile.Name())

	md := fmt.Sprintf("![anim](%s)", tmpFile.Name())
	html, inlines, err := BuildInlineImages(md)
	if err != nil {
		t.Fatal(err)
	}
	if len(inlines) != 1 {
		t.Fatalf("expected 1 inline")
	}
	expectedCIDRef := fmt.Sprintf(`src="cid:%s"`, inlines[0].ContentID)
	if !strings.Contains(html, expectedCIDRef) {
		t.Errorf("expected html to contain %q\ngot: %s", expectedCIDRef, html)
	}
	if strings.Contains(html, fmt.Sprintf(`src="%s"`, tmpFile.Name())) {
		t.Error("original src path should have been replaced with cid: reference")
	}
	if inlines[0].MIMEType != "image/gif" {
		t.Errorf("expected image/gif, got %s", inlines[0].MIMEType)
	}
}

func TestMarkdownToHTMLAndPlainPreservesComposeSignatureLineBreaks(t *testing.T) {
	body := strings.Join([]string{
		"Quick note:",
		"",
		"-- ",
		"Cheers, Anton",
		"Sent with Herald · https://herald-mail.app",
	}, "\n")

	html, plain := MarkdownToHTMLAndPlain(body)

	for _, want := range []string{
		"--<br",
		"Cheers, Anton<br",
		"Sent with Herald",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTML output should preserve signature line break marker %q, got:\n%s", want, html)
		}
	}
	for _, want := range []string{
		"-- \nCheers, Anton",
		"Cheers, Anton\nSent with Herald",
	} {
		if !strings.Contains(plain, want) {
			t.Fatalf("plain output should preserve signature line break %q, got:\n%s", want, plain)
		}
	}
}

func TestMimeTypeFromExt(t *testing.T) {
	cases := []struct {
		ext      string
		expected string
	}{
		{".png", "image/png"},
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".gif", "image/gif"},
		{".webp", "image/webp"},
		{".bmp", "image/octet-stream"},
		{"", "image/octet-stream"},
	}
	for _, c := range cases {
		got := mimeTypeFromExt(c.ext)
		if got != c.expected {
			t.Errorf("mimeTypeFromExt(%q) = %q, want %q", c.ext, got, c.expected)
		}
	}
}

func TestBuildMIMEMessage_CCHeader(t *testing.T) {
	msg := buildMIMEMessage("from@e.com", "to@e.com", "Subj", "plain", "", "cc@e.com")
	if !strings.Contains(msg, "Cc: cc@e.com\r\n") {
		t.Fatalf("expected Cc header, got:\n%s", msg)
	}
}

func TestBuildMIMEMessage_BCCNotInHeaders(t *testing.T) {
	// BCC is no longer a param; verify empty cc produces no Cc header
	msg := buildMIMEMessage("from@e.com", "to@e.com", "Subj", "plain", "", "")
	if strings.Contains(msg, "Bcc:") {
		t.Fatalf("Bcc: must not appear in message headers, got:\n%s", msg)
	}
	if strings.Contains(msg, "Cc:") {
		t.Fatalf("Cc: must not appear when cc is empty, got:\n%s", msg)
	}
}

func TestBuildMIMEMessage_NoCCOmitsHeader(t *testing.T) {
	msg := buildMIMEMessage("from@e.com", "to@e.com", "Subj", "plain", "", "")
	if strings.Contains(msg, "Cc:") {
		t.Fatalf("Cc: must not appear when cc is empty, got:\n%s", msg)
	}
}

func TestParseAddrs(t *testing.T) {
	cases := []struct {
		input string
		want  []string
	}{
		{"", nil},
		{"alice@example.com", []string{"alice@example.com"}},
		{"alice@example.com, bob@example.com", []string{"alice@example.com", "bob@example.com"}},
		{"  alice@example.com  ,  bob@example.com  ", []string{"alice@example.com", "bob@example.com"}},
		{",, ,", nil},
	}
	for _, tc := range cases {
		got := parseAddrs(tc.input)
		if len(got) != len(tc.want) {
			t.Errorf("parseAddrs(%q) len = %d, want %d (got %v)", tc.input, len(got), len(tc.want), got)
			continue
		}
		for i := range got {
			if got[i] != tc.want[i] {
				t.Errorf("parseAddrs(%q)[%d] = %q, want %q", tc.input, i, got[i], tc.want[i])
			}
		}
	}
}

func TestBuildDraftMessage_CCHeader(t *testing.T) {
	raw, err := BuildDraftMessage("from@e.com", "to@e.com", "cc@e.com", "", "Subj", "body")
	if err != nil {
		t.Fatalf("BuildDraftMessage: %v", err)
	}
	if !strings.Contains(string(raw), "Cc: cc@e.com\r\n") {
		t.Fatalf("expected Cc header in draft, got:\n%s", raw)
	}
}

func TestBuildDraftMessage_PreservesBCCForResume(t *testing.T) {
	raw, err := BuildDraftMessage("from@e.com", "to@e.com", "", "bcc@e.com", "Subj", "body")
	if err != nil {
		t.Fatalf("BuildDraftMessage: %v", err)
	}
	if !strings.Contains(string(raw), "Bcc: bcc@e.com\r\n") {
		t.Fatalf("private stored draft must preserve Bcc, got:\n%s", raw)
	}
}

func TestBuildDraftMessage(t *testing.T) {
	raw, err := BuildDraftMessage("from@example.com", "to@example.com", "", "", "Test Subject", "Hello body")
	if err != nil {
		t.Fatalf("BuildDraftMessage: %v", err)
	}
	if len(raw) == 0 {
		t.Fatal("expected non-empty message bytes")
	}
	msg := string(raw)
	if !strings.Contains(msg, "From: from@example.com") {
		t.Error("missing From header")
	}
	if !strings.Contains(msg, "To: to@example.com") {
		t.Error("missing To header")
	}
	if !strings.Contains(msg, "Subject: Test Subject") {
		t.Error("missing Subject header")
	}
	if !strings.Contains(msg, "MIME-Version: 1.0") {
		t.Error("missing MIME-Version header")
	}
	if !strings.Contains(msg, "Content-Type: text/plain") {
		t.Error("missing Content-Type header")
	}
	if !strings.Contains(msg, "Hello body") {
		t.Error("missing body content")
	}
}

func TestDraftAttachmentRoundTrip(t *testing.T) {
	raw, err := BuildDraftMessage("from@e.com", "to@e.com", "", "hidden@e.com", "Draft", "body v2", models.ComposeAttachment{Filename: "notes.txt", Data: []byte("saved bytes")})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	reader := multipart.NewReader(msg.Body, params["boundary"])
	body, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	text, _ := io.ReadAll(body)
	if string(text) != "body v2" {
		t.Fatalf("body=%q", text)
	}
	att, err := reader.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, att))
	if err != nil {
		t.Fatal(err)
	}
	if att.FileName() != "notes.txt" || string(data) != "saved bytes" {
		t.Fatalf("attachment=%q %q", att.FileName(), data)
	}
	if msg.Header.Get("Bcc") != "hidden@e.com" {
		t.Fatal("lost Bcc")
	}
}
