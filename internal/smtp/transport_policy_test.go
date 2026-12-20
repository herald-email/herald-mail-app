package smtp

import (
	"github.com/herald-email/herald-mail-app/internal/config"
	"net/smtp"
	"testing"
)

func TestRemoteAuthRequiresTLS(t *testing.T) {
	requested := false
	a := &deferredAuth{resolve: func() (smtp.Auth, error) {
		requested = true
		return smtp.PlainAuth("", "synthetic", "synthetic", "mail.example.test"), nil
	}}
	if _, _, err := a.Start(&smtp.ServerInfo{Name: "mail.example.test"}); err == nil || requested {
		t.Error("remote plaintext transport reached credential resolution")
	}
}

func TestTLSVerificationExceptConfiguredLoopbackBridge(t *testing.T) {
	for _, tc := range []struct {
		vendor, host string
		bridge       bool
	}{
		{"protonmail", "127.0.0.1", true}, {"protonmail", "::1", true}, {"protonmail", "mail.example.test", false}, {"imap", "localhost", false},
	} {
		client := New(&config.Config{Vendor: tc.vendor})
		tls := client.tlsConfig(tc.host)
		if tls.ServerName != tc.host || tls.InsecureSkipVerify != tc.bridge {
			t.Errorf("wrong policy for %s/%s", tc.vendor, tc.host)
		}
	}
}
