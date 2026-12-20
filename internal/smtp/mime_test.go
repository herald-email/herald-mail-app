package smtp

import (
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestBuildInlineImages_NoLocalPaths(t *testing.T) {
	body, err := BuildComposeBody("Hello **world**", nil)
	if err != nil || len(body.Inlines) != 0 || !strings.Contains(body.HTML, "world") {
		t.Fatalf("plain message lost its HTML or gained attachments: %v", err)
	}
}

func TestBuildInlineImages_HttpPathIgnored(t *testing.T) {
	body, err := BuildComposeBody("![logo](https://example.com/logo.png)", nil)
	if err != nil || len(body.Inlines) != 0 || !strings.Contains(body.HTML, "https://example.com/logo.png") {
		t.Fatalf("remote image rewritten: %v", err)
	}
}

func TestBuildInlineImages_LocalPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	path := filepath.Join(home, "a & b.png")
	// No backing file exists. The selected snapshot is the only image source.
	file := models.ComposeAttachment{Path: path, Filename: filepath.Base(path), Data: []byte("png")}
	body, err := BuildComposeBody("![logo](<~/a & b.png>) ![second](~/a%20&%20b.png)", []models.ComposeAttachment{file})
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Inlines) != 1 || len(body.Attachments) != 0 || body.Inlines[0].MIMEType != "image/png" || string(body.Inlines[0].Data) != "png" || strings.Count(body.HTML, `src="cid:img001@herald"`) != 2 {
		t.Fatalf("expected two references to a single inline PNG, got %q", body.HTML)
	}
}

func TestBuildInlineImages_MultipleImages(t *testing.T) {
	paths := []string{"/illustrations/one.png", "/illustrations/two.jpg", "/illustrations/three.gif"}
	var selected []models.ComposeAttachment
	var md strings.Builder
	for _, path := range paths {
		selected = append(selected, models.ComposeAttachment{Path: path, Filename: filepath.Base(path), Data: []byte("image")})
		fmt.Fprintf(&md, "![picture](%s) ", path)
	}
	body, err := BuildComposeBody(md.String(), selected)
	if err != nil {
		t.Fatal(err)
	}
	if len(body.Inlines) != len(paths) || len(body.Attachments) != 0 || strings.Contains(body.HTML, "/illustrations/") {
		t.Fatalf("unexpected MIME body %q", body.HTML)
	}
	for i, want := range []string{"image/png", "image/jpeg", "image/gif"} {
		cid := fmt.Sprintf("img%03d@herald", i+1)
		if body.Inlines[i].MIMEType != want || body.Inlines[i].ContentID != cid || !strings.Contains(body.HTML, `src="cid:`+cid+`"`) {
			t.Fatalf("wrong MIME type or cid for image %d", i)
		}
	}
}

func TestBuildInlineImagesRejectsUnselectedReferences(t *testing.T) {
	selected := []models.ComposeAttachment{
		{Path: "/chosen/image.png", Filename: "image.png", Data: []byte("selected")},
		{Path: "/empty.png", Filename: "empty.png", Data: nil},
		{Filename: "image.png", Data: []byte("restored draft")},
	}
	for _, ref := range []string{"/other/image.png", "~/image.png", "/empty.png", "/chosen/%2e%2e/other/image.png"} {
		body, err := BuildComposeBody("![ok](/chosen/image.png) ![unknown]("+ref+")", selected)
		if err == nil || !strings.Contains(err.Error(), "attach") || strings.Contains(err.Error(), ref) || body.HTML != "" || len(body.Inlines) != 0 {
			t.Errorf("expected a generic rejection and no partial result for %q", ref)
		}
	}
}

func TestBuildInlineImagesAmbiguousSelection(t *testing.T) {
	a := models.ComposeAttachment{Path: "/chosen/image.png", Filename: "image.png", Data: []byte("one")}
	b := a
	b.Data = []byte("two")
	const md = "![chosen](/chosen/image.png)"
	if _, err := BuildComposeBody(md, []models.ComposeAttachment{a, b}); err == nil {
		t.Fatal("distinct snapshots with the same path must not silently replace each other")
	}
	body, err := BuildComposeBody(md, []models.ComposeAttachment{a, a})
	if err != nil || len(body.Inlines) != 1 || len(body.Attachments) != 0 {
		t.Fatal("identical selections should yield one related part")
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

func TestResumedDraftInlineCollapsesOnlyIdenticalRestoredCopy(t *testing.T) {
	const md = "![graph](/chosen/graph.png) ![again](/chosen/graph.png)"
	files := []models.ComposeAttachment{
		{Filename: "graph.png", Data: []byte("image")},
		{Filename: "graph.png", Data: []byte("other")},
		{Filename: "other.png", Data: []byte("image")},
		{Path: "/other/graph.png", Filename: "graph.png", Data: []byte("image")},
	}
	if _, err := BuildComposeBody(md, files); err == nil {
		t.Fatal("restored files authorized an unselected path")
	}
	files = append(files, models.ComposeAttachment{Path: "/chosen/graph.png", Filename: "graph.png", Data: []byte("image")})
	b, err := BuildComposeBody(md, files)
	if err != nil || len(b.Inlines) != 1 || len(b.Attachments) != 3 {
		t.Fatalf("unexpected parts after reselecting image: %d inline, %d regular, %v", len(b.Inlines), len(b.Attachments), err)
	}
	for i, a := range b.Attachments {
		want := files[i+1]
		if a.Path != want.Path || a.Filename != want.Filename || string(a.Data) != string(want.Data) {
			t.Fatalf("changed unrelated attachment %d", i)
		}
	}
}
