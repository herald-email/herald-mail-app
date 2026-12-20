package testmail

import (
	"encoding/base64"
	"strings"
	"testing"
)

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
