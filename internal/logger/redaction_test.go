package logger

import (
	"strings"
	"testing"
)

func TestRedactProviderFailures(t *testing.T) {
	for _, msg := range []string{
		"Authorization: Bearer synthetic-canary",
		"authorization=Basic synthetic-canary",
		"X-Api-Key: synthetic-canary",
		"api_key=synthetic-canary",
		"provider returned 400: arbitrary synthetic-canary",
		"openai returned 429: {\"error\":{\"message\":\"synthetic-canary\"}}",
		"claude error: synthetic-canary",
		"body=private synthetic-canary",
		"https://u:synthetic-canary@host.test/v1?token=synthetic-canary",
		`{"access_token":"synthetic-canary","subject":"private synthetic-canary"}`,
		"Subject: private synthetic-canary",
	} {
		if strings.Contains(Redact(msg), "synthetic-canary") {
			t.Errorf("leaked synthetic data for %q", msg)
		}
	}
}
