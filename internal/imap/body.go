package imap

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"strings"

	"github.com/emersion/go-imap"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
	emailrender "github.com/herald-email/herald-mail-app/internal/render"
	htmlcharset "golang.org/x/net/html/charset"
)

// FetchEmailBody retrieves the full MIME body of the email identified by uid
// in the given folder. It returns parsed plain text and any inline images.
// On connection errors (broken pipe, EOF), it reconnects once and retries.
func (c *Client) FetchEmailBody(uid uint32, folder string) (*models.EmailBody, error) {
	return c.FetchMembershipBody(models.MessageRef{Folder: folder, UID: uid})
}
func (c *Client) FetchMembershipBody(ref models.MessageRef) (*models.EmailBody, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	body, err := c.fetchEmailBodyLocked(ref.UID, ref.Folder, ref.UIDValidity)
	if err != nil && isConnectionError(err) {
		logger.Info("FetchEmailBody: connection error, reconnecting: %v", err)
		if reconErr := c.Reconnect(); reconErr != nil {
			return nil, fmt.Errorf("reconnect failed: %w (original: %v)", reconErr, err)
		}
		body, err = c.fetchEmailBodyLocked(ref.UID, ref.Folder, ref.UIDValidity)
	}
	return body, err
}

// FetchEmailPreviewBody retrieves only lightweight preview content: useful
// headers, text/plain and text/html parts, plus attachment metadata. It avoids
// downloading attachment and inline-image bytes.
func (c *Client) FetchEmailPreviewBody(uid uint32, folder string) (*models.EmailBody, error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	body, err := c.fetchEmailPreviewBodyLocked(uid, folder)
	if err != nil && isConnectionError(err) {
		logger.Info("FetchEmailPreviewBody: connection error, reconnecting: %v", err)
		if reconErr := c.Reconnect(); reconErr != nil {
			return nil, fmt.Errorf("reconnect failed: %w (original: %v)", reconErr, err)
		}
		body, err = c.fetchEmailPreviewBodyLocked(uid, folder)
	}
	return body, err
}

func (c *Client) fetchEmailPreviewBodyLocked(uid uint32, folder string) (*models.EmailBody, error) {
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}
	if _, err := retryAfterReconnect(func() (*imap.MailboxStatus, error) {
		return c.client.Select(folder, true)
	}, c.Reconnect); err != nil {
		return nil, fmt.Errorf("select folder %s: %w", folder, err)
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)

	headerSection := &imap.BodySectionName{
		BodyPartName: imap.BodyPartName{
			Specifier: imap.HeaderSpecifier,
			Fields: []string{
				"From", "To", "Cc", "Bcc", "Subject", "Message-Id",
				"In-Reply-To", "References", "List-ID", "List-Unsubscribe", "List-Unsubscribe-Post",
			},
		},
		Peek: true,
	}
	items := []imap.FetchItem{imap.FetchBodyStructure, headerSection.FetchItem()}

	var msg *imap.Message
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "uid fetch preview structure",
		Folder:        folder,
		Phase:         "preview",
		RangeLabel:    fmt.Sprintf("uid=%d", uid),
		MessageBuffer: 1,
	}, func(messages chan *imap.Message) error {
		return c.client.UidFetch(seqset, items, messages)
	}, func(fetched *imap.Message) error {
		if msg == nil {
			msg = fetched
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("uid fetch preview structure: %w", err)
	}
	if msg == nil {
		return nil, fmt.Errorf("%w: uid %d in %s", ErrMessageNotFound, uid, folder)
	}
	if msg.BodyStructure == nil {
		logger.Warn("FetchEmailPreviewBody: no BODYSTRUCTURE for uid %d in %s, falling back to full body", uid, folder)
		return c.fetchEmailBodyLocked(uid, folder, 0)
	}

	result := &models.EmailBody{}
	if headerReader := msg.GetBody(headerSection); headerReader != nil {
		if rawHeader, err := io.ReadAll(headerReader); err == nil {
			applyPreviewHeaders(rawHeader, result)
		}
	}
	result.Attachments = previewAttachmentMetadata(msg.BodyStructure)
	result.CalendarInvitations = previewCalendarInvitationMetadata(msg.BodyStructure)

	plainPath, plainPart, htmlPath, htmlPart := previewTextParts(msg.BodyStructure)
	calendarParts := previewInlineCalendarParts(msg.BodyStructure)
	var textSections []*imap.BodySectionName
	if len(plainPath) > 0 {
		textSections = append(textSections, &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: plainPath}, Peek: true})
	}
	if len(htmlPath) > 0 {
		textSections = append(textSections, &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: htmlPath}, Peek: true})
	}
	for _, part := range calendarParts {
		textSections = append(textSections, &imap.BodySectionName{BodyPartName: imap.BodyPartName{Path: part.Path}, Peek: true})
	}
	if len(textSections) == 0 {
		return result, nil
	}

	textItems := make([]imap.FetchItem, 0, len(textSections))
	for _, section := range textSections {
		textItems = append(textItems, section.FetchItem())
	}
	msg = nil
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "uid fetch preview text",
		Folder:        folder,
		Phase:         "preview",
		RangeLabel:    fmt.Sprintf("uid=%d", uid),
		MessageBuffer: 1,
	}, func(messages chan *imap.Message) error {
		return c.client.UidFetch(seqset, textItems, messages)
	}, func(fetched *imap.Message) error {
		if msg == nil {
			msg = fetched
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("uid fetch preview text: %w", err)
	}
	if msg == nil {
		return result, nil
	}
	if len(plainPath) > 0 {
		if reader := msg.GetBody(textSections[0]); reader != nil {
			if text := decodePreviewTextPart(plainPart, reader); text != "" {
				result.TextPlain = text
			}
		}
	}
	if len(htmlPath) > 0 {
		idx := 0
		if len(plainPath) > 0 {
			idx = 1
		}
		if reader := msg.GetBody(textSections[idx]); reader != nil {
			if text := decodePreviewTextPart(htmlPart, reader); text != "" {
				result.TextHTML = text
			}
		}
	}
	calendarStart := 0
	if len(plainPath) > 0 {
		calendarStart++
	}
	if len(htmlPath) > 0 {
		calendarStart++
	}
	for i, part := range calendarParts {
		sectionIdx := calendarStart + i
		if sectionIdx >= len(textSections) {
			continue
		}
		reader := msg.GetBody(textSections[sectionIdx])
		if reader == nil {
			continue
		}
		data, err := decodeMIMEContent(part.Part.Encoding, reader)
		if err != nil {
			logger.Warn("Failed to decode preview calendar part %s: %v", previewPartPath(part.Path), err)
			continue
		}
		invitation := calendarInvitationPartFromMIME(part.Part, data, previewPartPath(part.Path), "")
		if invitation.Data == "" {
			continue
		}
		found := false
		for idx := range result.CalendarInvitations {
			if result.CalendarInvitations[idx].PartPath == invitation.PartPath {
				result.CalendarInvitations[idx] = invitation
				found = true
				break
			}
		}
		if !found {
			result.CalendarInvitations = append(result.CalendarInvitations, invitation)
		}
	}
	if result.TextPlain == "" && result.TextHTML != "" {
		result.TextPlain = emailrender.HTMLToMarkdown(result.TextHTML)
		result.IsFromHTML = true
	}
	return result, nil
}

// fetchEmailBodyLocked performs the actual IMAP fetch. Must be called with c.mu held.
func (c *Client) fetchEmailBodyLocked(uid uint32, folder string, validity uint32) (*models.EmailBody, error) {
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}

	// Select folder read-only; subsequent write ops will re-select read-write.
	box, selectErr := retryAfterReconnect(func() (*imap.MailboxStatus, error) {
		return c.client.Select(folder, true)
	}, c.Reconnect)
	if selectErr != nil {
		return nil, selectErr
	}
	if validity != 0 && box.UidValidity != validity {
		return nil, fmt.Errorf("stale mailbox generation")
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(uid)

	section := &imap.BodySectionName{} // BODY[] — entire RFC 2822 message
	items := []imap.FetchItem{section.FetchItem()}

	var msg *imap.Message
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "uid fetch body",
		Folder:        folder,
		Phase:         "body",
		RangeLabel:    fmt.Sprintf("uid=%d", uid),
		MessageBuffer: 1,
	}, func(messages chan *imap.Message) error {
		return c.client.UidFetch(seqset, items, messages)
	}, func(fetched *imap.Message) error {
		if msg == nil {
			msg = fetched
		}
		return nil
	}); err != nil {
		return nil, fmt.Errorf("uid fetch: %w", err)
	}
	if msg == nil {
		return nil, fmt.Errorf("%w: uid %d in %s", ErrMessageNotFound, uid, folder)
	}

	bodyReader := msg.GetBody(section)
	if bodyReader == nil {
		return nil, fmt.Errorf("empty body for uid %d", uid)
	}

	raw, err := io.ReadAll(bodyReader)
	if err != nil {
		return nil, fmt.Errorf("read body: %w", err)
	}

	return ParseMIMEBody(raw)
}

func ParseMIMEBody(raw []byte) (*models.EmailBody, error) {
	mailMsg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		// Fallback: treat the whole thing as plain text
		return &models.EmailBody{TextPlain: string(raw), HasComplexMIME: true}, nil
	}
	result := &models.EmailBody{}
	contentType := mailMsg.Header.Get("Content-Type")
	if contentType != "" {
		mediaType, _, err := mime.ParseMediaType(contentType)
		result.HasComplexMIME = err != nil || !strings.EqualFold(mediaType, "text/plain")
	}
	if extractAttachmentFilename(textproto.MIMEHeader(mailMsg.Header)) != "" ||
		mailMsg.Header.Get("Reply-To") != "" || mailMsg.Header.Get("Sender") != "" {
		result.HasComplexMIME = true
	}
	switch strings.ToLower(strings.TrimSpace(mailMsg.Header.Get("Content-Transfer-Encoding"))) {
	case "", "7bit", "8bit", "binary", "base64", "quoted-printable":
	default:
		result.HasComplexMIME = true
	}
	applyMessageHeaders(mailMsg.Header, result)
	parseMIMEPart(textproto.MIMEHeader(mailMsg.Header), mailMsg.Body, result, "")
	// If there is no plain-text part, convert HTML to markdown
	if result.TextPlain == "" && result.TextHTML != "" {
		result.TextPlain = emailrender.HTMLToMarkdown(result.TextHTML)
		result.IsFromHTML = true
	}
	return result, nil
}

func parseMIMEBody(raw []byte) (*models.EmailBody, error) {
	return ParseMIMEBody(raw)
}

func decodeHeaderValue(value string) string {
	if value == "" {
		return ""
	}
	decoded, err := (&mime.WordDecoder{}).DecodeHeader(value)
	if err != nil {
		return value
	}
	return decoded
}

func applyPreviewHeaders(raw []byte, result *models.EmailBody) {
	if result == nil || len(raw) == 0 {
		return
	}
	msg, err := mail.ReadMessage(bytes.NewReader(append(raw, []byte("\r\n")...)))
	if err != nil {
		return
	}
	applyMessageHeaders(msg.Header, result)
}

func applyMessageHeaders(header mail.Header, result *models.EmailBody) {
	result.From = decodeHeaderValue(header.Get("From"))
	result.To = decodeHeaderValue(header.Get("To"))
	result.CC = decodeHeaderValue(header.Get("Cc"))
	result.BCC = decodeHeaderValue(header.Get("Bcc"))
	result.Subject = decodeHeaderValue(header.Get("Subject"))
	result.MessageID = header.Get("Message-Id")
	result.InReplyTo = header.Get("In-Reply-To")
	result.References = header.Get("References")
	result.ListID = header.Get("List-ID")
	result.ListUnsubscribe = header.Get("List-Unsubscribe")
	result.ListUnsubscribePost = header.Get("List-Unsubscribe-Post")
}

func previewTextParts(bs *imap.BodyStructure) (plainPath []int, plain *imap.BodyStructure, htmlPath []int, html *imap.BodyStructure) {
	if bs == nil {
		return nil, nil, nil, nil
	}
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if part == nil || len(part.Parts) > 0 || isAttachmentPart(part) {
			return true
		}
		mimeType := strings.ToLower(part.MIMEType)
		mimeSubType := strings.ToLower(part.MIMESubType)
		switch {
		case mimeType == "text" && mimeSubType == "plain" && plain == nil:
			plainPath = append([]int(nil), path...)
			plain = part
		case mimeType == "text" && mimeSubType == "html" && html == nil:
			htmlPath = append([]int(nil), path...)
			html = part
		}
		return true
	})
	return plainPath, plain, htmlPath, html
}

func previewAttachmentMetadata(bs *imap.BodyStructure) []models.Attachment {
	if bs == nil {
		return nil
	}
	var attachments []models.Attachment
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if part == nil || len(part.Parts) > 0 {
			return true
		}
		if !isAttachmentPart(part) {
			return true
		}
		filename := bodyStructureFilename(part)
		if filename == "" {
			filename = "attachment_" + previewPartPath(path)
		}
		attachments = append(attachments, models.Attachment{
			Filename: filename,
			MIMEType: strings.ToLower(part.MIMEType + "/" + part.MIMESubType),
			Size:     int(part.Size),
			PartPath: previewPartPath(path),
		})
		return true
	})
	return attachments
}

type previewCalendarPart struct {
	Path []int
	Part *imap.BodyStructure
}

func previewInlineCalendarParts(bs *imap.BodyStructure) []previewCalendarPart {
	if bs == nil {
		return nil
	}
	var parts []previewCalendarPart
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if part == nil || len(part.Parts) > 0 || isAttachmentPart(part) {
			return true
		}
		mimeType := strings.ToLower(part.MIMEType + "/" + part.MIMESubType)
		filename := bodyStructureFilename(part)
		if calendarPartLooksLikeInvitation(mimeType, filename) {
			parts = append(parts, previewCalendarPart{Path: append([]int(nil), path...), Part: part})
		}
		return true
	})
	return parts
}

func previewCalendarInvitationMetadata(bs *imap.BodyStructure) []models.CalendarInvitationPart {
	if bs == nil {
		return nil
	}
	var invitations []models.CalendarInvitationPart
	bs.Walk(func(path []int, part *imap.BodyStructure) bool {
		if part == nil || len(part.Parts) > 0 {
			return true
		}
		mimeType := strings.ToLower(part.MIMEType + "/" + part.MIMESubType)
		filename := bodyStructureFilename(part)
		if !calendarPartLooksLikeInvitation(mimeType, filename) {
			return true
		}
		invitations = append(invitations, models.CalendarInvitationPart{
			Filename: filename,
			MIMEType: mimeType,
			Method:   strings.ToUpper(strings.TrimSpace(part.Params["method"])),
			PartPath: previewPartPath(path),
		})
		return true
	})
	return invitations
}

func isAttachmentPart(part *imap.BodyStructure) bool {
	disp := strings.ToLower(strings.TrimSpace(part.Disposition))
	if strings.HasPrefix(disp, "attachment") {
		return true
	}
	mimeType := strings.ToLower(part.MIMEType)
	return mimeType != "" && mimeType != "text" && mimeType != "multipart" && mimeType != "image"
}

func bodyStructureFilename(part *imap.BodyStructure) string {
	for _, params := range []map[string]string{part.DispositionParams, part.Params} {
		for _, key := range []string{"filename", "name"} {
			if params != nil {
				if value := strings.TrimSpace(params[key]); value != "" {
					return decodeHeaderValue(value)
				}
			}
		}
	}
	return ""
}

func previewPartPath(path []int) string {
	if len(path) == 0 {
		return ""
	}
	parts := make([]string, len(path))
	for i, n := range path {
		parts[i] = fmt.Sprintf("%d", n)
	}
	return strings.Join(parts, ".")
}

func decodePreviewTextPart(part *imap.BodyStructure, body io.Reader) string {
	if part == nil || body == nil {
		return ""
	}
	data, err := decodeMIMEContent(part.Encoding, body)
	if err != nil {
		logger.Warn("Failed to decode preview MIME part %s/%s: %v", part.MIMEType, part.MIMESubType, err)
		return ""
	}
	return decodeTextPart(data, part.Params)
}

// htmlToMarkdown is retained for package-local tests and delegates to the
// shared preview converter used by the TUI.
func htmlToMarkdown(htmlStr string) string {
	return emailrender.HTMLToMarkdown(htmlStr)
}

func parseMIMEPart(header textproto.MIMEHeader, body io.Reader, result *models.EmailBody, partPath string) {
	ct := header.Get("Content-Type")
	if ct == "" {
		ct = "text/plain"
	}
	mediaType, params, err := mime.ParseMediaType(ct)
	if err != nil {
		return
	}
	mediaType = strings.ToLower(mediaType)

	if strings.HasPrefix(mediaType, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		partIdx := 1
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			childPath := fmt.Sprintf("%d", partIdx)
			if partPath != "" {
				childPath = partPath + "." + childPath
			}
			parseMIMEPart(textproto.MIMEHeader(part.Header), part, result, childPath)
			partIdx++
		}
		return
	}

	data, err := decodeMIMEContent(header.Get("Content-Transfer-Encoding"), body)
	if err != nil {
		logger.Warn("Failed to decode MIME part %s: %v", mediaType, err)
		result.HasComplexMIME = true
		return
	}

	disp := strings.ToLower(header.Get("Content-Disposition"))
	filename := extractAttachmentFilename(header)
	if calendarPartLooksLikeInvitation(mediaType, filename) {
		invitation := calendarInvitationPartFromHeader(mediaType, params, data, partPath, filename)
		if strings.HasPrefix(disp, "attachment") {
			if filename == "" {
				filename = fmt.Sprintf("attachment_%s", partPath)
			}
			result.Attachments = append(result.Attachments, models.Attachment{
				Filename: filename,
				MIMEType: mediaType,
				Size:     len(data),
				PartPath: partPath,
				Data:     data,
			})
		}
		result.CalendarInvitations = append(result.CalendarInvitations, invitation)
		if strings.HasPrefix(disp, "attachment") {
			return
		}
	}
	if strings.HasPrefix(disp, "attachment") {
		if filename == "" {
			filename = fmt.Sprintf("attachment_%s", partPath)
		}
		result.Attachments = append(result.Attachments, models.Attachment{
			Filename: filename,
			MIMEType: mediaType,
			Size:     len(data),
			PartPath: partPath,
			Data:     data,
		})
		return
	}

	switch mediaType {
	case "text/plain":
		if result.TextPlain == "" {
			result.TextPlain = decodeTextPart(data, params)
		}
	case "text/html":
		if result.TextHTML == "" {
			result.TextHTML = decodeTextPart(data, params)
		}
	default:
		if strings.HasPrefix(mediaType, "image/") {
			// Inline images (no disposition or explicitly inline) go to InlineImages
			if disp == "" || strings.HasPrefix(disp, "inline") {
				cid := strings.Trim(header.Get("Content-ID"), "<>")
				result.InlineImages = append(result.InlineImages, models.InlineImage{
					ContentID: cid,
					MIMEType:  mediaType,
					Data:      data,
				})
				return
			}
		}
		// Everything else with an explicit attachment disposition (or unknown
		// non-text/non-image types) is treated as a downloadable attachment.
		if strings.HasPrefix(disp, "attachment") || (!strings.HasPrefix(mediaType, "text/") && !strings.HasPrefix(mediaType, "multipart/")) {
			filename := extractAttachmentFilename(header)
			if filename == "" {
				filename = fmt.Sprintf("attachment_%s", partPath)
			}
			result.Attachments = append(result.Attachments, models.Attachment{
				Filename: filename,
				MIMEType: mediaType,
				Size:     len(data),
				PartPath: partPath,
				Data:     data,
			})
		}
	}
}

func calendarPartLooksLikeInvitation(mediaType, filename string) bool {
	mediaType = strings.ToLower(strings.TrimSpace(mediaType))
	filename = strings.ToLower(strings.TrimSpace(filename))
	return mediaType == "text/calendar" ||
		mediaType == "application/ics" ||
		mediaType == "application/calendar" ||
		strings.HasSuffix(filename, ".ics")
}

func calendarInvitationPartFromHeader(mediaType string, params map[string]string, data []byte, partPath, filename string) models.CalendarInvitationPart {
	method := strings.ToUpper(strings.TrimSpace(params["method"]))
	text := decodeCalendarTextPart(data, params)
	if method == "" {
		method = calendarMethodFromICS(text)
	}
	return models.CalendarInvitationPart{
		Filename: filename,
		MIMEType: mediaType,
		Method:   method,
		PartPath: partPath,
		Data:     text,
	}
}

func calendarInvitationPartFromMIME(part *imap.BodyStructure, data []byte, partPath, filename string) models.CalendarInvitationPart {
	if part == nil {
		return models.CalendarInvitationPart{}
	}
	params := part.Params
	if filename == "" {
		filename = bodyStructureFilename(part)
	}
	mimeType := strings.ToLower(part.MIMEType + "/" + part.MIMESubType)
	text := decodeCalendarTextPart(data, params)
	method := ""
	if params != nil {
		method = strings.ToUpper(strings.TrimSpace(params["method"]))
	}
	if method == "" {
		method = calendarMethodFromICS(text)
	}
	return models.CalendarInvitationPart{
		Filename: filename,
		MIMEType: mimeType,
		Method:   method,
		PartPath: partPath,
		Data:     text,
	}
}

func decodeCalendarTextPart(data []byte, params map[string]string) string {
	charsetName := strings.TrimSpace(params["charset"])
	if charsetName != "" {
		reader, err := htmlcharset.NewReaderLabel(charsetName, bytes.NewReader(data))
		if err != nil {
			logger.Warn("Failed to create calendar charset reader for %s: %v", charsetName, err)
		} else if decoded, err := io.ReadAll(reader); err != nil {
			logger.Warn("Failed to decode calendar part charset %s: %v", charsetName, err)
		} else {
			data = decoded
		}
	}
	return strings.TrimSpace(string(data))
}

func calendarMethodFromICS(data string) string {
	for _, line := range strings.Split(strings.ReplaceAll(data, "\r\n", "\n"), "\n") {
		key, value, ok := strings.Cut(line, ":")
		if !ok || !strings.EqualFold(strings.TrimSpace(key), "METHOD") {
			continue
		}
		return strings.ToUpper(strings.TrimSpace(value))
	}
	return ""
}

func decodeTextPart(data []byte, params map[string]string) string {
	charsetName := strings.TrimSpace(params["charset"])
	if charsetName != "" {
		reader, err := htmlcharset.NewReaderLabel(charsetName, bytes.NewReader(data))
		if err != nil {
			logger.Warn("Failed to create charset reader for %s: %v", charsetName, err)
		} else if decoded, err := io.ReadAll(reader); err != nil {
			logger.Warn("Failed to decode text part charset %s: %v", charsetName, err)
		} else {
			data = decoded
		}
	}
	return emailrender.NormalizeEmailTextArtifacts(string(data))
}

// extractAttachmentFilename parses the filename from Content-Disposition or
// Content-Type parameters.
func extractAttachmentFilename(header textproto.MIMEHeader) string {
	dec := mime.WordDecoder{}
	if disp := header.Get("Content-Disposition"); disp != "" {
		if _, params, err := mime.ParseMediaType(disp); err == nil {
			if fn := params["filename"]; fn != "" {
				if decoded, err := dec.DecodeHeader(fn); err == nil {
					return decoded
				}
				return fn
			}
		}
	}
	if ct := header.Get("Content-Type"); ct != "" {
		if _, params, err := mime.ParseMediaType(ct); err == nil {
			if fn := params["name"]; fn != "" {
				if decoded, err := dec.DecodeHeader(fn); err == nil {
					return decoded
				}
				return fn
			}
		}
	}
	return ""
}

// base64LineStripper wraps a reader and drops CR and LF bytes.
// RFC 2045 requires base64 body parts to have CRLF line breaks every 76
// characters; base64.StdEncoding does not tolerate whitespace, so we must
// strip it before decoding.
type base64LineStripper struct{ r io.Reader }

func (s base64LineStripper) Read(p []byte) (int, error) {
	n, err := s.r.Read(p)
	// Remove \r and \n in-place
	out := p[:0]
	for _, b := range p[:n] {
		if b != '\r' && b != '\n' {
			out = append(out, b)
		}
	}
	return len(out), err
}

func decodeMIMEContent(encoding string, r io.Reader) ([]byte, error) {
	switch strings.ToLower(strings.TrimSpace(encoding)) {
	case "base64":
		return io.ReadAll(base64.NewDecoder(base64.StdEncoding, base64LineStripper{r}))
	case "quoted-printable":
		return io.ReadAll(quotedprintable.NewReader(r))
	default:
		return io.ReadAll(r)
	}
}
