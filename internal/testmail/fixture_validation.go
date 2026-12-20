package testmail

import (
	"bytes"
	"encoding/base64"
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
	privateQuery     = regexp.MustCompile("(?i)(?:[?&]|^)(?:auth|authorization|access_token|refresh_token|token|api_key|apikey|signature|password)\\s*=\\s*[^\\s&]+")
	errUnsafeFixture = errors.New("credential-like fixture content")
	errInvalidMIME   = errors.New("invalid or unsupported fixture encoding")
)

func checkFixtureText(raw []byte) error {
	if secretTokenPattern.Match(raw) || bytes.Contains(bytes.ToUpper(raw), []byte("BEGIN PRIVATE KEY")) {
		return errUnsafeFixture
	}
	text := html.UnescapeString(string(foldedField.ReplaceAll(softBreak.ReplaceAll(raw, nil), nil)))
	if decoded, err := url.PathUnescape(text); err == nil {
		text = decoded
	}
	if privateQuery.MatchString(text) || secretTokenPattern.MatchString(text) || strings.Contains(strings.ToUpper(text), "BEGIN PRIVATE KEY") {
		return errUnsafeFixture
	}
	return validateFixtureIdentifiers(raw)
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
