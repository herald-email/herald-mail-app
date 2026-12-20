package smtp

import (
	"context"
	"net/smtp"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestRemoteAuthRequiresTLS(t *testing.T) {
	// The zero-value client has neither a TLS session nor a usable connection.
	// Credential resolution or an SMTP exchange must not occur.
	c := New(&config.Config{})
	err := c.authenticate(context.Background(), &smtp.Client{}, "mail.example.test")
	if err == nil || !strings.Contains(err.Error(), "requires TLS") {
		t.Fatalf("remote plaintext transport reached authentication: %v", err)
	}
}

func TestLocalNonBridgeDoesNotInheritBridgeTrust(t *testing.T) {
	server := startAuthCaptureSMTPServer(t, implicitTLS)
	cfg := smtpCheckConfig(server.addr)
	cfg.Vendor = "imap"
	cfg.BridgeCertificate = server.certPath
	err := New(cfg).Send("user@example.test", "friend@example.test", "hello", "Body", "")
	if err == nil || !strings.Contains(err.Error(), "certificate") || strings.Contains(err.Error(), "bridge-trust") {
		t.Fatalf("expected normal TLS verification failure, got %v", err)
	}
	server.wait(t)
	if server.authLine != "" {
		t.Error("untrusted non-Bridge received AUTH")
	}
}
