package smtp

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestCheckUsesPlainAuthForPasswordConfig(t *testing.T) {
	server := startAuthCaptureSMTPServer(t, plainSMTP)
	cfg := smtpCheckConfig(server.addr)
	cfg.Credentials.Username = "user@example.test"
	cfg.Credentials.Password = "app-password"

	if err := New(cfg).Check(context.Background()); err != nil {
		t.Fatalf("Check returned error: %v", err)
	}

	server.wait(t)
	if server.authLine == "" || !strings.HasPrefix(server.authLine, "AUTH PLAIN ") {
		t.Fatalf("expected AUTH PLAIN, got %q", server.authLine)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(server.authLine, "AUTH PLAIN "))
	if err != nil {
		t.Fatalf("decode AUTH PLAIN: %v", err)
	}
	if got, want := string(decoded), "\x00user@example.test\x00app-password"; got != want {
		t.Fatalf("AUTH PLAIN payload = %q, want %q", got, want)
	}
}

func TestCheckUsesXOAUTH2ForGmailOAuthConfig(t *testing.T) {
	server := startAuthCaptureSMTPServer(t, plainSMTP)
	cfg := smtpCheckConfig(server.addr)
	cfg.Gmail.Email = "oauth@example.test"
	cfg.Gmail.AccessToken = "access-token"
	cfg.Gmail.RefreshToken = "refresh-token"
	cfg.Gmail.TokenExpiry = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)

	if err := New(cfg).Check(context.Background()); err != nil {
		t.Fatalf("Check returned error: %v", err)
	}

	server.wait(t)
	if server.authLine == "" || !strings.HasPrefix(server.authLine, "AUTH XOAUTH2 ") {
		t.Fatalf("expected AUTH XOAUTH2, got %q", server.authLine)
	}
	decoded, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(server.authLine, "AUTH XOAUTH2 "))
	if err != nil {
		t.Fatalf("decode AUTH XOAUTH2: %v", err)
	}
	payload := string(decoded)
	if !strings.Contains(payload, "user=oauth@example.test\x01") {
		t.Fatalf("XOAUTH2 payload missing user: %q", payload)
	}
	if !strings.Contains(payload, "auth=Bearer access-token\x01") {
		t.Fatalf("XOAUTH2 payload missing bearer token: %q", payload)
	}
}

func TestCheckSupportsImplicitTLSOnLocalBridgePort(t *testing.T) {
	server := startAuthCaptureSMTPServer(t, implicitTLS)
	cfg := smtpCheckConfig(server.addr)
	cfg.Vendor = "protonmail"
	cfg.BridgeCertificate = server.certPath
	cfg.Credentials.Username = "bridge@example.test"
	cfg.Credentials.Password = "bridge-password"

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if err := New(cfg).Check(ctx); err != nil {
		t.Fatalf("Check returned error: %v", err)
	}

	server.wait(t)
	if server.authLine == "" || !strings.HasPrefix(server.authLine, "AUTH PLAIN ") {
		t.Fatalf("expected AUTH PLAIN over implicit TLS, got %q", server.authLine)
	}
}

func TestSendUsesXOAUTH2ForGmailOAuthConfig(t *testing.T) {
	server := startAuthCaptureSMTPServer(t, plainAfterProbe)
	cfg := smtpCheckConfig(server.addr)
	cfg.Gmail.Email = "oauth@example.test"
	cfg.Gmail.AccessToken = "access-token"
	cfg.Gmail.RefreshToken = "refresh-token"
	cfg.Gmail.TokenExpiry = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)

	err := New(cfg).Send("oauth@example.test", "friend@example.test", "hello", "Body", "")
	if err != nil {
		t.Fatalf("Send returned error: %v", err)
	}
	server.wait(t)
	if server.authLine == "" || !strings.HasPrefix(server.authLine, "AUTH XOAUTH2 ") {
		t.Fatalf("expected compose send path to use AUTH XOAUTH2, got %q", server.authLine)
	}
}

func smtpCheckConfig(addr string) *config.Config {
	host, portText, _ := strings.Cut(addr, ":")
	port := 0
	for _, ch := range portText {
		port = port*10 + int(ch-'0')
	}
	cfg := &config.Config{}
	cfg.SMTP.Host = host
	cfg.SMTP.Port = port
	return cfg
}

type smtpMode int

const (
	plainSMTP smtpMode = iota
	plainAfterProbe
	implicitTLS
	startTLS
)

type authCaptureSMTPServer struct {
	addr, certPath string
	authLine       string
	done           chan struct{}
}

func (s *authCaptureSMTPServer) wait(t *testing.T) {
	t.Helper()
	select {
	case <-s.done:
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP test server did not finish")
	}
}

func startAuthCaptureSMTPServer(t *testing.T, mode smtpMode) *authCaptureSMTPServer {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	server := &authCaptureSMTPServer{addr: ln.Addr().String(), done: make(chan struct{})}
	t.Cleanup(func() { _ = ln.Close(); server.wait(t) })

	var tlsCfg *tls.Config
	if mode == implicitTLS || mode == startTLS {
		cert := newTestCertificate(t)
		server.certPath = filepath.Join(t.TempDir(), "public.pem")
		if err := os.WriteFile(server.certPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate[0]}), 0600); err != nil {
			t.Fatal(err)
		}
		tlsCfg = &tls.Config{Certificates: []tls.Certificate{cert}}
		if mode == implicitTLS {
			ln = tls.NewListener(ln, tlsCfg)
		}
	}
	go func() {
		defer close(server.done)
		if mode == startTLS || mode == plainAfterProbe {
			// Mirror a server-first SMTP endpoint during the implicit TLS probe.
			probe, err := ln.Accept()
			if err != nil {
				return
			}
			_ = probe.SetDeadline(time.Now().Add(3 * time.Second))
			writeLine(probe, "220 test.smtp ESMTP")
			_, _ = io.Copy(io.Discard, probe)
			_ = probe.Close()
		}
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		_ = ln.Close() // A retry after failed TLS must not block the test.
		defer conn.Close()
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		if mode == startTLS {
			writeLine(conn, "220 test.smtp ESMTP")
			if line, _ := readLine(conn); !strings.HasPrefix(line, "EHLO ") {
				return
			}
			writeLine(conn, "250-test.smtp")
			writeLine(conn, "250 STARTTLS")
			if line, _ := readLine(conn); line != "STARTTLS" {
				return
			}
			writeLine(conn, "220 Ready for TLS")
			conn = tls.Server(conn, tlsCfg)
		} else {
			writeLine(conn, "220 test.smtp ESMTP")
		}
		serveAuthCaptureSMTP(conn, server)
	}()
	return server
}

func serveAuthCaptureSMTP(conn net.Conn, server *authCaptureSMTPServer) {
	for {
		line, ok := readLine(conn)
		if !ok {
			return
		}
		switch {
		case strings.HasPrefix(line, "EHLO"):
			writeLine(conn, "250-test.smtp")
			writeLine(conn, "250 AUTH PLAIN XOAUTH2")
		case strings.HasPrefix(line, "AUTH "):
			server.authLine = line
			writeLine(conn, "235 2.7.0 Authentication successful")
		case strings.HasPrefix(line, "DATA"):
			writeLine(conn, "354 End data with <CR><LF>.<CR><LF>")
			for {
				dataLine, ok := readLine(conn)
				if !ok {
					return
				}
				if dataLine == "." {
					break
				}
			}
			writeLine(conn, "250 2.0.0 queued")
		case strings.HasPrefix(line, "QUIT"):
			writeLine(conn, "221 2.0.0 Bye")
			return
		default:
			writeLine(conn, "250 OK")
		}
	}
}

func newTestCertificate(t *testing.T) tls.Certificate {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	template := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "127.0.0.1"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	certDER, err := x509.CreateCertificate(rand.Reader, &template, &template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create cert: %v", err)
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: certDER})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(key)})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("parse cert: %v", err)
	}
	return cert
}

func writeLine(conn net.Conn, line string) {
	_, _ = conn.Write([]byte(line + "\r\n"))
}

func readLine(conn net.Conn) (string, bool) {
	var b strings.Builder
	buf := make([]byte, 1)
	for {
		n, err := conn.Read(buf)
		if err != nil || n == 0 {
			return "", false
		}
		if buf[0] == '\n' {
			return strings.TrimRight(b.String(), "\r"), true
		}
		b.WriteByte(buf[0])
	}
}
