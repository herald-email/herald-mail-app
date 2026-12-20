package smtp

import (
	"bytes"
	"fmt"
	"html"
	"mime/multipart"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/yuin/goldmark"
	goldmarkhtml "github.com/yuin/goldmark/renderer/html"
)

// InlineImage holds a resolved inline image to embed in the outgoing email.
type InlineImage struct {
	ContentID   string // e.g. "img001@herald"
	MIMEType    string // e.g. "image/png"
	Data        []byte
	AltText     string
	OriginalRef string // the original src path reference
}

// ComposeBody separates the user's selected files into ordinary attachments
// and related image parts for both SMTP and the Gmail API.
type ComposeBody struct {
	HTML        string
	Plain       string
	Inlines     []InlineImage
	Attachments []models.ComposeAttachment
}

// Goldmark emits the image source first. Only replace that attribute.
var imgTagRe = regexp.MustCompile(`<img src="([^"]+)"`)

// BuildComposeBody treats Markdown as untrusted, including in restored drafts.
// A local reference can only select bytes the user already attached to this
// message. Never open an image path during MIME generation.
func BuildComposeBody(markdown string, attachments []models.ComposeAttachment) (ComposeBody, error) {
	rendered, plain := MarkdownToHTMLAndPlain(markdown)
	body := ComposeBody{HTML: rendered, Plain: plain, Attachments: attachments}
	matches := imgTagRe.FindAllStringSubmatchIndex(rendered, -1)
	if len(matches) == 0 {
		return body, nil
	}

	selected := make(map[string][]byte)
	paths := make([]string, len(attachments))
	for i, a := range attachments {
		if a.Path == "" || a.Data == nil {
			continue
		}
		path, err := filepath.Abs(a.Path)
		if err != nil {
			continue
		}
		paths[i] = path
		if previous, ok := selected[path]; ok && (previous == nil || !bytes.Equal(previous, a.Data)) {
			// A file changed between selections. Do not silently choose a version.
			selected[path] = nil
		} else {
			selected[path] = a.Data
		}
	}
	cids := make(map[string]string)
	var b strings.Builder
	offset := 0
	for _, m := range matches {
		src := html.UnescapeString(rendered[m[2]:m[3]])
		if !strings.HasPrefix(src, "/") && !strings.HasPrefix(src, "~/") {
			continue
		}
		path, err := url.PathUnescape(src)
		if err != nil {
			return ComposeBody{}, fmt.Errorf("invalid local inline image path")
		}
		if strings.HasPrefix(path, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return ComposeBody{}, fmt.Errorf("expand home dir: %w", err)
			}
			path = filepath.Join(home, path[2:])
		}
		path = filepath.Clean(path)
		data, ok := selected[path]
		if !ok {
			return ComposeBody{}, fmt.Errorf("attach each local inline image to this message before sending")
		}
		if data == nil {
			return ComposeBody{}, fmt.Errorf("multiple versions of an inline image are attached, select only one")
		}
		cid := cids[path]
		if cid == "" {
			cid = fmt.Sprintf("img%03d@herald", len(body.Inlines)+1)
			cids[path] = cid
			body.Inlines = append(body.Inlines, InlineImage{
				ContentID: cid, MIMEType: mimeTypeFromExt(filepath.Ext(path)),
				Data: data, OriginalRef: src,
			})
		}
		b.WriteString(rendered[offset:m[2]])
		b.WriteString("cid:" + cid)
		offset = m[3]
	}
	if len(cids) == 0 {
		return body, nil
	}
	b.WriteString(rendered[offset:])
	body.HTML = b.String()
	// A reopened draft carries pathless attachment snapshots. They cannot
	// authorize a reference, but reselecting the same image makes an identical
	// restored copy redundant. Preserve unrelated files even if names collide.
	embedded := make(map[string][][]byte)
	for i, a := range attachments {
		if cids[paths[i]] != "" {
			embedded[a.Filename] = append(embedded[a.Filename], a.Data)
		}
	}
	body.Attachments = nil
files:
	for i, a := range attachments {
		if cids[paths[i]] != "" {
			continue
		}
		if a.Path == "" && a.Data != nil {
			for _, data := range embedded[a.Filename] {
				if bytes.Equal(data, a.Data) {
					continue files
				}
			}
		}
		body.Attachments = append(body.Attachments, a)
	}
	return body, nil
}

// mimeTypeFromExt returns the MIME type for common image extensions.
func mimeTypeFromExt(ext string) string {
	switch strings.ToLower(ext) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "image/octet-stream"
	}
}

// BuildDraftMessage builds a private stored draft, including Bcc so editing
// can resume without losing recipients. Sending uses separate MIME builders
// which exclude Bcc headers.
func BuildDraftMessage(from, to, cc, bcc, subject, body string, attachments ...models.ComposeAttachment) ([]byte, error) {
	fromHeader, _, err := normalizeMailbox("From", from)
	if err != nil {
		return nil, err
	}
	rcpts, err := normalizeRecipientFields(to, cc, bcc)
	if err != nil {
		return nil, err
	}
	var msg strings.Builder
	msg.WriteString(fmt.Sprintf("From: %s\r\n", fromHeader))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", rcpts.ToHeader))
	if rcpts.CCHeader != "" {
		msg.WriteString(fmt.Sprintf("Cc: %s\r\n", rcpts.CCHeader))
	}
	bccHeader, err := NormalizeAddressListHeader("Bcc", bcc, false)
	if err != nil {
		return nil, err
	}
	if bccHeader != "" {
		msg.WriteString("Bcc: " + bccHeader + "\r\n")
	}
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", EncodeHeaderValue(subject)))
	msg.WriteString(fmt.Sprintf("Date: %s\r\n", time.Now().Format(time.RFC1123Z)))
	msg.WriteString("MIME-Version: 1.0\r\n")
	if len(attachments) == 0 {
		msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n\r\n")
		msg.WriteString(body)
	} else {
		boundary := multipart.NewWriter(&bytes.Buffer{}).Boundary()
		msg.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=%q\r\n\r\n", boundary))
		msg.WriteString("--" + boundary + "\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body + "\r\n")
		for _, att := range attachments {
			if att.Data == nil {
				return nil, fmt.Errorf("attachment %q has no loaded content", att.Filename)
			}
			writeBinaryPart(&msg, boundary, "application/octet-stream", "attachment", att.Filename, "", att.Data)
		}
		msg.WriteString("--" + boundary + "--\r\n")
	}
	return []byte(msg.String()), nil
}

// MarkdownToHTMLAndPlain converts a Markdown string to an HTML body and a
// plain-text fallback. The HTML body is rendered by goldmark; the plain-text
// fallback is produced by stripping HTML tags so recipients see clean prose
// rather than raw Markdown syntax (e.g. **bold** → bold).
func MarkdownToHTMLAndPlain(md string) (htmlOut, plain string) {
	var buf bytes.Buffer
	markdown := goldmark.New(goldmark.WithRendererOptions(goldmarkhtml.WithHardWraps()))
	if err := markdown.Convert([]byte(md), &buf); err != nil {
		// goldmark should never fail on valid UTF-8, but fall back gracefully
		return "", md
	}
	htmlOut = buf.String()
	plain = stripHTMLTags(htmlOut)
	plain = restorePlainSignatureDelimiter(md, plain)
	return
}

func restorePlainSignatureDelimiter(md, plain string) string {
	if !hasStandardSignatureDelimiterLine(md) {
		return plain
	}
	lines := strings.Split(plain, "\n")
	for i, line := range lines {
		if line == "--" {
			lines[i] = "-- "
		}
	}
	return strings.Join(lines, "\n")
}

func hasStandardSignatureDelimiterLine(s string) bool {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	for _, line := range strings.Split(s, "\n") {
		if line == "-- " {
			return true
		}
	}
	return false
}

// stripHTMLTags removes all HTML tags and decodes common entities to produce
// readable plain text. It mirrors the logic in imap/body.go.
func stripHTMLTags(s string) string {
	var sb strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			sb.WriteRune(r)
		}
	}
	// Collapse multiple blank lines that arise from <p> / <br> tags
	result := sb.String()
	for strings.Contains(result, "\n\n\n") {
		result = strings.ReplaceAll(result, "\n\n\n", "\n\n")
	}
	return strings.TrimSpace(result)
}
