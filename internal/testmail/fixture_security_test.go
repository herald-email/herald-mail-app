package testmail

import (
	"encoding/base64"
	"mime"
	"strings"
	"testing"
)

func TestFixturePrivacyRulesApplyToDecodedContent(t *testing.T) {
	b64 := base64.StdEncoding.EncodeToString
	for _, tc := range []struct {
		name, value string
		safe        bool
	}{
		{"address", "synthetic@private.invalid", false},
		{"outside domain", "https://private.invalid/notice", false},
		{"tracking", "https://example.test/?utm_source=synthetic", false},
		{"identifier", "cbe822d1-6123-49b8-8f01-2bcda8b25a8f", false},
		{"fixture", "reader@herald.test https://example.test/notice", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := "Content-Type: text/plain\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64([]byte(tc.value))
			for kind, raw := range map[string]string{
				"plain":   tc.value,
				"word":    "Subject: " + mime.BEncoding.Encode("utf-8", "Résumé "+tc.value) + "\r\n\r\nHello",
				"body":    body,
				"message": "Content-Type: message/rfc822\r\n\r\n" + body,
			} {
				err := ValidateSanitizedBytes("synthetic.eml", []byte(raw))
				if (err == nil) != tc.safe {
					t.Errorf("unexpected validation result for %s", kind)
				}
				if err != nil && strings.Contains(err.Error(), tc.value) {
					t.Error("diagnostic includes fixture content")
				}
			}
		})
	}
}

func TestFixtureSecretValidationAfterDecoding(t *testing.T) {
	const marker = "syntheticCanaryForTest"
	for _, raw := range []string{
		"Content-Type: text/html\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\nhttps://example.test/path?au=\r\nth=3D" + marker,
		"Content-Type: text/plain\nContent-Transfer-Encoding: base64\n\n" + base64.StdEncoding.EncodeToString([]byte("https://example.test/path?token="+marker)),
		"List-Unsubscribe: <https://example.test/path?\r\n access_token=" + marker + ">\r\n\r\nMessage",
		"Content-Type: multipart/alternative; boundary=part\r\n\r\n--part\r\nContent-Type: text/html\r\nContent-Transfer-Encoding: quoted-printable\r\n\r\n<a href=\"https://example.test/path?auth=3D" + marker + "\">link</a>\r\n--part--\r\n",
	} {
		err := ValidateSanitizedBytes("synthetic.eml", []byte(raw))
		if err == nil {
			t.Error("missed synthetic credential in encoded mail")
		} else if strings.Contains(err.Error(), marker) {
			t.Error("finding exposed the candidate")
		}
	}
	if err := ValidateSanitizedBytes("safe", []byte("https://example.test/link?author=sample")); err != nil {
		t.Fatal(err)
	}
}
