package smtp

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// Use a marker to distinguish rejection before password resolution from
// a failed AUTH response after handing credentials to an untrusted server.
func TestUntrustedBridgeBlocksSMTPAuth(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX password helper")
	}
	t.Setenv("HOME", t.TempDir())
	for _, tc := range []struct {
		name    string
		mode    smtpMode
		wantErr string
	}{
		{"implicit TLS", implicitTLS, "bridge-trust"},
		{"STARTTLS", startTLS, "bridge-trust"},
		{"no STARTTLS", plainAfterProbe, "requires TLS"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := startAuthCaptureSMTPServer(t, tc.mode)
			cfg := smtpCheckConfig(server.addr)
			cfg.Vendor = "protonmail"
			cfg.Credentials.Username = "bridge@example.test"
			marker := filepath.Join(t.TempDir(), "called")
			cfg.Credentials.PasswordCommand = &config.PasswordCommand{Args: []string{"sh", "-c", `printf called > "$1"; printf password`, "helper", marker}}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			err := New(cfg).Check(ctx)
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("expected %q, got %v", tc.wantErr, err)
			}
			server.wait(t)
			if server.authLine != "" {
				t.Error("untrusted Bridge received AUTH")
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Fatal("resolved a password for an untrusted Bridge")
			}
		})
	}
}

func TestBridgeSMTPSubmissionsRequireVerifiedTLS(t *testing.T) {
	const from, to = "user@example.test", "friend@example.test"
	for _, tc := range []struct {
		name   string
		submit func(*Client) error
	}{
		{"compose", func(c *Client) error { return c.Send(from, to, "hello", "Body", "") }},
		{"reply", func(c *Client) error { return c.SendReply(from, to, "hello", "Body", "", "<prior@example.test>", "") }},
		{"attachments", func(c *Client) error {
			return c.SendWithAttachments(from, to, "hello", "Body", "", []models.ComposeAttachment{{Filename: "file.txt", Data: []byte("content")}})
		}},
		{"inline", func(c *Client) error {
			return c.SendWithInlineImages(from, to, "hello", "Body", "<b>Body</b>", "", "", nil, []InlineImage{{ContentID: "image", MIMEType: "image/png", Data: []byte("image")}})
		}},
		{"preserved", func(c *Client) error {
			return c.SendPreserved(PreservedMessageRequest{From: from, To: to, Subject: "hello", TopNoteMarkdown: "Body"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, mode := range []smtpMode{plainAfterProbe, startTLS} {
				server := startAuthCaptureSMTPServer(t, mode)
				cfg := smtpCheckConfig(server.addr)
				cfg.Vendor = "protonmail"
				cfg.BridgeCertificate = server.certPath
				cfg.Credentials.Username = from
				cfg.Credentials.Password = "synthetic"
				err := tc.submit(New(cfg))
				server.wait(t)
				if mode == plainAfterProbe {
					if err == nil || !strings.Contains(err.Error(), "requires TLS") || server.authLine != "" {
						t.Fatalf("submission did not stop before plaintext AUTH: %v", err)
					}
				} else if err != nil || !strings.HasPrefix(server.authLine, "AUTH PLAIN ") {
					t.Fatalf("verified STARTTLS submission failed: %v", err)
				}
			}
		})
	}
}
