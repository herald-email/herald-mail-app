package smtp

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/smtp"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/bridgetls"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/oauth"
)

// Client sends email via SMTP (ProtonMail Bridge or compatible server)
type Client struct {
	cfg *config.Config
}

// New creates a new SMTP client
func New(cfg *config.Config) *Client {
	return &Client{cfg: cfg}
}

type xoauth2Auth struct {
	username string
	token    string
}

func (a xoauth2Auth) Start(_ *smtp.ServerInfo) (string, []byte, error) {
	payload := fmt.Sprintf("user=%s\x01auth=Bearer %s\x01\x01", a.username, a.token)
	return "XOAUTH2", []byte(payload), nil
}

func (a xoauth2Auth) Next(_ []byte, more bool) ([]byte, error) {
	if more {
		return nil, fmt.Errorf("smtp XOAUTH2 authentication failed")
	}
	return nil, nil
}

func (c *Client) auth(ctx context.Context, host string) (smtp.Auth, error) {
	if c == nil || c.cfg == nil {
		return nil, fmt.Errorf("smtp config not configured")
	}
	if c.cfg != nil && c.cfg.IsGmailOAuth() {
		token, err := oauth.RefreshIfNeeded(ctx, c.cfg)
		if err != nil {
			return nil, fmt.Errorf("failed to refresh OAuth token: %w", err)
		}
		return xoauth2Auth{username: c.cfg.Gmail.Email, token: token}, nil
	}
	password, err := c.cfg.Credentials.ResolvePassword(ctx)
	if err != nil {
		return nil, fmt.Errorf("SMTP password: %w", err)
	}
	return smtp.PlainAuth("", c.cfg.Credentials.Username, password, host), nil
}

func isLoopbackHost(host string) bool {
	return strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback()
}

// Check verifies that the configured SMTP server is reachable and accepts
// authentication. It does not send a message.
func (c *Client) Check(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if c == nil || c.cfg == nil {
		return fmt.Errorf("smtp config not configured")
	}
	implicitFirst := c.cfg.SMTP.Port == 465 || strings.EqualFold(strings.TrimSpace(c.cfg.Vendor), "protonmail")
	client, err := c.connect(ctx, implicitFirst)
	if err != nil {
		return err
	}
	if err := client.Quit(); err != nil {
		_ = client.Close()
	}
	return nil
}

// connect applies one trust policy to implicit TLS and STARTTLS, before any
// password command, token refresh, AUTH or message submission.
func (c *Client) connect(ctx context.Context, implicitFirst bool) (*smtp.Client, error) {
	host, port := c.cfg.SMTP.Host, c.cfg.SMTP.Port
	if host == "" {
		return nil, fmt.Errorf("smtp.host not configured")
	}
	if port == 0 {
		port = 1025
	}
	tlsCfg, err := bridgetls.Config(c.cfg.Vendor, host, c.cfg.BridgeCertificate)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(host, fmt.Sprint(port))
	conn, err := dialSMTP(ctx, addr, tlsCfg, implicitFirst)
	if err != nil {
		return nil, fmt.Errorf("smtp connect: %w", bridgetls.WrapError(c.cfg.Vendor, host, c.cfg.BridgeCertificate, err))
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	client, err := smtp.NewClient(conn, host)
	if err != nil {
		return nil, fmt.Errorf("smtp connect: %w", err)
	}
	if _, secure := client.TLSConnectionState(); !secure {
		if ok, _ := client.Extension("STARTTLS"); ok {
			if err := client.StartTLS(tlsCfg); err != nil {
				_ = client.Close()
				return nil, fmt.Errorf("smtp STARTTLS: %w", bridgetls.WrapError(c.cfg.Vendor, host, c.cfg.BridgeCertificate, err))
			}
		}
	}
	if err := c.authenticate(ctx, client, host); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

// Bridge can use either TLS mode on the same port. Retry with SMTP only
// when the server actually sent a plaintext 220 greeting. A failed TLS
// handshake (including a certificate rejection) must never cause a retry.
func dialSMTP(ctx context.Context, addr string, cfg *tls.Config, implicitFirst bool) (net.Conn, error) {
	var dialer net.Dialer
	if implicitFirst {
		td := tls.Dialer{NetDialer: &dialer, Config: cfg}
		conn, err := td.DialContext(ctx, "tcp", addr)
		if err == nil {
			return conn, nil
		}
		var header tls.RecordHeaderError
		if !errors.As(err, &header) || header.Conn == nil {
			return nil, err
		}
		if greeting := string(header.RecordHeader[:4]); greeting != "220 " && greeting != "220-" {
			return nil, err
		}
	}
	return dialer.DialContext(ctx, "tcp", addr)
}

// Send sends an email. plainText is the fallback plain-text body; htmlBody is
// the HTML part for clients that support it. When htmlBody is non-empty the
// message is sent as multipart/alternative; otherwise plain text only.
func (c *Client) Send(from, to, subject, plainText, htmlBody string) error {
	fromHeader, fromEnvelope, err := normalizeMailbox("From", from)
	if err != nil {
		return err
	}
	rcpts, err := normalizeRecipientFields(to, "", "")
	if err != nil {
		return err
	}

	rawMsg := buildMIMEMessage(fromHeader, rcpts.ToHeader, subject, plainText, htmlBody, "")
	return c.sendRawMessage(fromEnvelope, rcpts.AllEnvelope, rawMsg)
}

// buildMIMEMessage assembles the raw RFC 2822 message. cc is written as a
// Cc: header when non-empty. BCC recipients must be handled by the caller
// via RCPT TO commands — they must NOT appear in message headers per RFC 5321.
func buildMIMEMessage(from, to, subject, plainText, htmlBody, cc string) string {
	var msg strings.Builder
	msg.WriteString(fmt.Sprintf("From: %s\r\n", from))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", to))
	if cc != "" {
		msg.WriteString(fmt.Sprintf("Cc: %s\r\n", cc))
	}
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", EncodeHeaderValue(subject)))
	msg.WriteString("MIME-Version: 1.0\r\n")

	if htmlBody == "" {
		msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		msg.WriteString("\r\n")
		msg.WriteString(plainText)
		return msg.String()
	}

	boundary := fmt.Sprintf("boundary_%d", time.Now().UnixNano())
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%q\r\n", boundary))
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(plainText)
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/html; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(htmlBody)
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	return msg.String()
}

// SendWithAttachments sends an email with optional file attachments.
// It wraps multipart/alternative (plain+HTML) in a multipart/mixed envelope
// when attachments are present; otherwise delegates to Send.
func (c *Client) SendWithAttachments(from, to, subject, plainText, htmlBody string, attachments []models.ComposeAttachment) error {
	if len(attachments) == 0 {
		return c.Send(from, to, subject, plainText, htmlBody)
	}

	outerBoundary := fmt.Sprintf("outer_%d", time.Now().UnixNano())
	innerBoundary := fmt.Sprintf("inner_%d", time.Now().UnixNano()+1)
	fromHeader, fromEnvelope, err := normalizeMailbox("From", from)
	if err != nil {
		return err
	}
	rcpts, err := normalizeRecipientFields(to, "", "")
	if err != nil {
		return err
	}

	var msg strings.Builder
	msg.WriteString(fmt.Sprintf("From: %s\r\n", fromHeader))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", rcpts.ToHeader))
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", EncodeHeaderValue(subject)))
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=%q\r\n", outerBoundary))
	msg.WriteString("\r\n")

	// Inner multipart/alternative (text + HTML)
	msg.WriteString(fmt.Sprintf("--%s\r\n", outerBoundary))
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%q\r\n", innerBoundary))
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", innerBoundary))
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(plainText)
	msg.WriteString("\r\n")

	if htmlBody != "" {
		msg.WriteString(fmt.Sprintf("--%s\r\n", innerBoundary))
		msg.WriteString("Content-Type: text/html; charset=utf-8\r\n")
		msg.WriteString("\r\n")
		msg.WriteString(htmlBody)
		msg.WriteString("\r\n")
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", innerBoundary))

	// Attachment parts
	for _, att := range attachments {
		mimeType := att.Path // fallback
		if att.Data == nil {
			continue
		}
		mimeType = "application/octet-stream"
		msg.WriteString(fmt.Sprintf("--%s\r\n", outerBoundary))
		msg.WriteString(fmt.Sprintf("Content-Type: %s\r\n", mimeType))
		msg.WriteString(fmt.Sprintf("Content-Disposition: attachment; filename=%q\r\n", att.Filename))
		msg.WriteString("Content-Transfer-Encoding: base64\r\n")
		msg.WriteString("\r\n")
		encoded := base64.StdEncoding.EncodeToString(att.Data)
		// RFC 2045: base64 lines must be ≤76 chars
		for len(encoded) > 76 {
			msg.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		if len(encoded) > 0 {
			msg.WriteString(encoded + "\r\n")
		}
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", outerBoundary))

	return c.sendRawMessage(fromEnvelope, rcpts.AllEnvelope, msg.String())
}

// SendWithInlineImages is like SendWithAttachments but also embeds inline
// images via multipart/related. When inlines is empty it behaves exactly like
// SendWithAttachments.
//
// MIME structure with inline images:
//
//	multipart/mixed
//	  └─ multipart/related
//	       ├─ multipart/alternative
//	       │    ├─ text/plain
//	       │    └─ text/html
//	       └─ image/png (Content-ID: <img001@herald>; Content-Disposition: inline)
//	  └─ attachment parts
func (c *Client) SendWithInlineImages(from, to, subject, plainText, htmlBody, cc, bcc string, attachments []models.ComposeAttachment, inlines []InlineImage) error {
	if len(inlines) == 0 && cc == "" && bcc == "" {
		return c.SendWithAttachments(from, to, subject, plainText, htmlBody, attachments)
	}

	outerBoundary := fmt.Sprintf("outer_%d", time.Now().UnixNano())
	relatedBoundary := fmt.Sprintf("related_%d", time.Now().UnixNano()+1)
	innerBoundary := fmt.Sprintf("inner_%d", time.Now().UnixNano()+2)
	fromHeader, fromEnvelope, err := normalizeMailbox("From", from)
	if err != nil {
		return err
	}
	rcpts, err := normalizeRecipientFields(to, cc, bcc)
	if err != nil {
		return err
	}

	var msg strings.Builder
	msg.WriteString(fmt.Sprintf("From: %s\r\n", fromHeader))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", rcpts.ToHeader))
	if rcpts.CCHeader != "" {
		msg.WriteString(fmt.Sprintf("Cc: %s\r\n", rcpts.CCHeader))
	}
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", EncodeHeaderValue(subject)))
	msg.WriteString("MIME-Version: 1.0\r\n")
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/mixed; boundary=%q\r\n", outerBoundary))
	msg.WriteString("\r\n")

	// multipart/related wraps alternative + inline images
	msg.WriteString(fmt.Sprintf("--%s\r\n", outerBoundary))
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/related; boundary=%q\r\n", relatedBoundary))
	msg.WriteString("\r\n")

	// multipart/alternative (plain + HTML)
	msg.WriteString(fmt.Sprintf("--%s\r\n", relatedBoundary))
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%q\r\n", innerBoundary))
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", innerBoundary))
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(plainText)
	msg.WriteString("\r\n")

	if htmlBody != "" {
		msg.WriteString(fmt.Sprintf("--%s\r\n", innerBoundary))
		msg.WriteString("Content-Type: text/html; charset=utf-8\r\n")
		msg.WriteString("\r\n")
		msg.WriteString(htmlBody)
		msg.WriteString("\r\n")
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", innerBoundary))

	// Inline image parts
	for i, img := range inlines {
		msg.WriteString(fmt.Sprintf("--%s\r\n", relatedBoundary))
		msg.WriteString(fmt.Sprintf("Content-Type: %s\r\n", img.MIMEType))
		msg.WriteString("Content-Transfer-Encoding: base64\r\n")
		msg.WriteString(fmt.Sprintf("Content-ID: <%s>\r\n", img.ContentID))
		ext := extFromMIME(img.MIMEType)
		msg.WriteString(fmt.Sprintf("Content-Disposition: inline; filename=%q\r\n", fmt.Sprintf("img%03d%s", i+1, ext)))
		msg.WriteString("\r\n")
		encoded := base64.StdEncoding.EncodeToString(img.Data)
		for len(encoded) > 76 {
			msg.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		if len(encoded) > 0 {
			msg.WriteString(encoded + "\r\n")
		}
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", relatedBoundary))

	// File attachment parts
	for _, att := range attachments {
		if att.Data == nil {
			continue
		}
		msg.WriteString(fmt.Sprintf("--%s\r\n", outerBoundary))
		msg.WriteString("Content-Type: application/octet-stream\r\n")
		msg.WriteString(fmt.Sprintf("Content-Disposition: attachment; filename=%q\r\n", att.Filename))
		msg.WriteString("Content-Transfer-Encoding: base64\r\n")
		msg.WriteString("\r\n")
		encoded := base64.StdEncoding.EncodeToString(att.Data)
		for len(encoded) > 76 {
			msg.WriteString(encoded[:76] + "\r\n")
			encoded = encoded[76:]
		}
		if len(encoded) > 0 {
			msg.WriteString(encoded + "\r\n")
		}
	}
	msg.WriteString(fmt.Sprintf("--%s--\r\n", outerBoundary))

	return c.sendRawMessage(fromEnvelope, rcpts.AllEnvelope, msg.String())
}

// buildReplyMIMEMessage assembles a raw RFC 2822 reply message with In-Reply-To
// and References threading headers. When htmlBody is non-empty the message is
// sent as multipart/alternative; otherwise plain text only.
func buildReplyMIMEMessage(from, to, subject, plainText, htmlBody, inReplyTo, references string) string {
	var msg strings.Builder
	msg.WriteString(fmt.Sprintf("From: %s\r\n", from))
	msg.WriteString(fmt.Sprintf("To: %s\r\n", to))
	msg.WriteString(fmt.Sprintf("Subject: %s\r\n", EncodeHeaderValue(subject)))
	msg.WriteString(fmt.Sprintf("In-Reply-To: %s\r\n", inReplyTo))
	if references != "" {
		msg.WriteString(fmt.Sprintf("References: %s %s\r\n", references, inReplyTo))
	} else {
		msg.WriteString(fmt.Sprintf("References: %s\r\n", inReplyTo))
	}
	msg.WriteString("MIME-Version: 1.0\r\n")

	if htmlBody == "" {
		msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
		msg.WriteString("\r\n")
		msg.WriteString(plainText)
		return msg.String()
	}

	boundary := fmt.Sprintf("boundary_%d", time.Now().UnixNano())
	msg.WriteString(fmt.Sprintf("Content-Type: multipart/alternative; boundary=%q\r\n", boundary))
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/plain; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(plainText)
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s\r\n", boundary))
	msg.WriteString("Content-Type: text/html; charset=utf-8\r\n")
	msg.WriteString("\r\n")
	msg.WriteString(htmlBody)
	msg.WriteString("\r\n")

	msg.WriteString(fmt.Sprintf("--%s--\r\n", boundary))
	return msg.String()
}

// SendReply sends an email that is a reply to an existing message.
// inReplyTo is the Message-ID of the original (e.g. "<abc@domain>").
// references is the full References chain from the original (may be empty string).
func (c *Client) SendReply(from, to, subject, plainText, htmlBody, inReplyTo, references string) error {
	fromHeader, fromEnvelope, err := normalizeMailbox("From", from)
	if err != nil {
		return err
	}
	rcpts, err := normalizeRecipientFields(to, "", "")
	if err != nil {
		return err
	}
	rawMsg := buildReplyMIMEMessage(fromHeader, rcpts.ToHeader, subject, plainText, htmlBody, inReplyTo, references)
	return c.sendRawMessage(fromEnvelope, rcpts.AllEnvelope, rawMsg)
}

// extFromMIME returns a file extension for common image MIME types.
func extFromMIME(mimeType string) string {
	switch mimeType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	default:
		return ".bin"
	}
}

// authenticate is shared by checks and sends so command failures and server
// authentication errors cannot disclose a command-provided secret.
func (c *Client) authenticate(ctx context.Context, client *smtp.Client, host string) error {
	if _, secure := client.TLSConnectionState(); !secure {
		if !isLoopbackHost(host) {
			return fmt.Errorf("remote SMTP authentication requires TLS")
		}
		if bridgetls.IsBridge(c.cfg.Vendor, host) {
			return fmt.Errorf("Proton Mail Bridge SMTP requires TLS or STARTTLS")
		}
	}
	if ok, _ := client.Extension("AUTH"); !ok {
		return fmt.Errorf("smtp: server doesn't support AUTH")
	}
	auth, err := c.auth(ctx, host)
	if err != nil {
		return err
	}
	if err := client.Auth(auth); err != nil {
		if !c.cfg.IsGmailOAuth() && c.cfg.Credentials.PasswordCommand != nil {
			return fmt.Errorf("smtp authentication failed with command-provided password")
		}
		return fmt.Errorf("smtp auth: %w", err)
	}
	return nil
}

func (c *Client) sendRawMessage(from string, rcpts []string, rawMsg string) error {
	client, err := c.connect(context.Background(), true)
	if err != nil {
		return err
	}
	defer client.Close()
	if err := client.Mail(from); err != nil {
		return fmt.Errorf("smtp MAIL FROM: %w", err)
	}
	for _, rcpt := range rcpts {
		if err := client.Rcpt(rcpt); err != nil {
			return fmt.Errorf("smtp RCPT TO %s: %w", rcpt, err)
		}
	}
	w, err := client.Data()
	if err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	if _, err := w.Write([]byte(rawMsg)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("smtp DATA: %w", err)
	}
	_ = client.Quit()
	return nil
}

// parseAddrs returns bare envelope addresses from a comma-separated header
// address list. It is kept for older tests and helpers; send paths use
// normalizeRecipientFields directly so validation errors can be surfaced.
func parseAddrs(s string) []string {
	_, envelope, err := normalizeAddressList("recipient", s, false)
	if err != nil {
		return nil
	}
	return envelope
}
