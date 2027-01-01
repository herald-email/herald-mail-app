package testmail

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"html"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"net/mail"
	"net/textproto"
	"net/url"
	"regexp"
	"strings"
)

var (
	softBreak        = regexp.MustCompile("=\\r?\\n")
	foldedField      = regexp.MustCompile("\\r?\\n[ \\t]+")
	qpHex            = regexp.MustCompile(`=([0-9A-Fa-f]{2})`)
	continuedURL     = regexp.MustCompile(`(https?://[^\s"'<>)]*)\r?\n[ \t]*([^\s"'<>)]+)`)
	splitIdentifier  = regexp.MustCompile(`(?i)([0-9a-f]{4,8}-)\r?\n[ \t]*([0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	privateQuery     = regexp.MustCompile("(?i)(?:[?&]|^)(?:auth|authorization|access_token|refresh_token|token|api_key|apikey|signature|password)\\s*=\\s*[^\\s&]+")
	errUnsafeFixture = errors.New("credential-like fixture content")
	errInvalidMIME   = errors.New("invalid or unsupported fixture encoding")
)

func normalizeFixtureText(raw []byte) string {
	text := string(foldedField.ReplaceAll(softBreak.ReplaceAll(raw, nil), nil))
	text = html.UnescapeString(text)
	text = qpHex.ReplaceAllStringFunc(text, func(match string) string {
		decoded, err := hex.DecodeString(match[1:])
		if err != nil || len(decoded) != 1 {
			return match
		}
		return string(decoded)
	})
	for {
		joined := continuedURL.ReplaceAllString(text, "$1$2")
		joined = splitIdentifier.ReplaceAllString(joined, "$1$2")
		if joined == text {
			break
		}
		text = joined
	}
	if decoded, err := url.PathUnescape(text); err == nil {
		text = decoded
	}
	return text
}

func checkFixtureText(raw []byte) error {
	if secretTokenPattern.Match(raw) || bytes.Contains(bytes.ToUpper(raw), []byte("BEGIN PRIVATE KEY")) {
		return errUnsafeFixture
	}
	text := normalizeFixtureText(raw)
	if privateQuery.MatchString(text) || secretTokenPattern.MatchString(text) || strings.Contains(strings.ToUpper(text), "BEGIN PRIVATE KEY") {
		return errUnsafeFixture
	}
	if err := validateFixtureIdentifiers(raw); err != nil {
		return err
	}
	return validateFixtureIdentifiers([]byte(text))
}

func validateMailFixture(data []byte) error {
	if err := checkFixtureText(data); err != nil {
		return err
	}
	msg, err := mail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		return nil
	} // Plain fixture fragments and standalone calendar files.
	return checkFixturePart(textproto.MIMEHeader(msg.Header), msg.Body, 0)
}

func checkFixturePart(h textproto.MIMEHeader, body io.Reader, depth int) error {
	if depth > 16 {
		return errInvalidMIME
	}
	for _, vals := range h {
		for _, value := range vals {
			if decoded, err := new(mime.WordDecoder).DecodeHeader(value); err == nil {
				value = decoded
			}
			if err := checkFixtureText([]byte(value)); err != nil {
				return err
			}
		}
	}
	switch strings.ToLower(strings.TrimSpace(h.Get("Content-Transfer-Encoding"))) {
	case "", "7bit", "8bit", "binary":
	case "base64":
		body = base64.NewDecoder(base64.StdEncoding, body)
	case "quoted-printable":
		body = quotedprintable.NewReader(body)
	default:
		return errInvalidMIME
	}
	kind, params, err := mime.ParseMediaType(h.Get("Content-Type"))
	if err != nil && h.Get("Content-Type") != "" {
		return errInvalidMIME
	}
	if strings.HasPrefix(kind, "multipart/") {
		parts := multipart.NewReader(body, params["boundary"])
		for {
			part, err := parts.NextRawPart()
			if err == io.EOF {
				return nil
			}
			if err != nil {
				return errInvalidMIME
			}
			if err := checkFixturePart(part.Header, part, depth+1); err != nil {
				return err
			}
		}
	}
	if kind == "message/rfc822" {
		nested, err := mail.ReadMessage(body)
		if err != nil {
			return errInvalidMIME
		}
		return checkFixturePart(textproto.MIMEHeader(nested.Header), nested.Body, depth+1)
	}
	data, err := io.ReadAll(body)
	if err != nil {
		return errInvalidMIME
	}
	return checkFixtureText(data)
}
