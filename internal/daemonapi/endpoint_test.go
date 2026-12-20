//go:build unix

package daemonapi

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
)

func shortDir(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "hd")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func TestPrivateSocketDefaultAndProfileIsolation(t *testing.T) {
	t.Setenv("HOME", shortDir(t))
	cfg := &config.Config{}
	cfg.Daemon.BindAddr = "0.0.0.0" // A legacy bind or port never enables TCP.
	cfg.Daemon.Port = 7272
	cfg.Credentials.Username = "alice@example.test"
	e, err := Resolve(cfg, "one.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, other := range []string{"two.yaml", "one.yaml"} {
		if other == "one.yaml" {
			cfg.Credentials.Username = "bob@example.test"
		}
		d, err := Resolve(cfg, other)
		if err != nil || e.socket == d.socket || e.tokenFile == d.tokenFile {
			t.Fatalf("profile isolation failed for %q: %v", other, err)
		}
	}

	ln, _, err := e.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if ln.Addr().Network() != "unix" {
		t.Fatal("unexpected TCP exposure")
	}
	for file, mode := range map[string]os.FileMode{filepath.Dir(e.socket): 0o700, e.socket: 0o600, e.tokenFile: 0o600} {
		info, err := os.Lstat(file)
		if err != nil || info.Mode().Perm() != mode {
			t.Fatalf("%s: want %o, got %v %v", file, mode, info, err)
		}
	}
	if token, err := readToken(e.tokenFile); err != nil || len(token) != 64 {
		t.Fatalf("token: %v", err)
	}
	if another, _, err := e.Listen(); err == nil {
		another.Close()
		t.Fatal("a second listener displaced a live socket")
	}
}

func TestRefuseUnsafeSocketPathsAndCredentials(t *testing.T) {
	dir := shortDir(t)
	cfg := &config.Config{}
	cfg.Daemon.SocketPath = filepath.Join(dir, "d.sock")
	e, err := Resolve(cfg, "profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reject := func() {
		t.Helper()
		if ln, _, err := e.Listen(); err == nil {
			ln.Close()
			t.Fatal("accepted unsafe endpoint")
		}
	}
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.tokenFile, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.WriteFile(e.tokenFile, []byte(strings.Repeat("ab", 32)), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.tokenFile, 0o644); err != nil {
		t.Fatal(err)
	}
	reject()
	if err := os.Chmod(e.tokenFile, 0o600); err != nil {
		t.Fatal(err)
	}
	saved := e.tokenFile + ".saved"
	if err := os.Rename(e.tokenFile, saved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(saved, e.tokenFile); err != nil {
		t.Fatal(err)
	}
	reject()
	e.tokenFile = saved
	if err := os.WriteFile(e.socket, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	reject()
	if data, err := os.ReadFile(e.socket); err != nil || string(data) != "keep" {
		t.Fatal("overwrote unrelated file")
	}
}

func TestGuardRejectsBrowserAndMalformedAuthorization(t *testing.T) {
	auth := Access{host: "127.0.0.1:7272", bearer: "Bearer test", tls: true}
	handler := auth.Protect(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) }))
	for _, tc := range []struct {
		name string
		edit func(*http.Request)
		want int
	}{
		{"valid", func(*http.Request) {}, 204},
		{"missing", func(r *http.Request) { r.Header.Del("Authorization"); r.URL.RawQuery = "access_token=test" }, 401},
		{"duplicate", func(r *http.Request) { r.Header.Add("Authorization", auth.bearer) }, 401},
		{"invalid", func(r *http.Request) { r.Header.Set("Authorization", "Bearer expired") }, 401},
		{"wrong host", func(r *http.Request) { r.Host = "unrelated.test" }, 403},
		{"origin", func(r *http.Request) { r.Header.Set("Origin", "https://unrelated.test") }, 403},
		{"null origin", func(r *http.Request) { r.Header.Set("Origin", "null") }, 403},
		{"empty origin", func(r *http.Request) { r.Header.Set("Origin", "") }, 403},
		{"plaintext", func(r *http.Request) { r.TLS = nil }, 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "https://"+auth.host+"/v1/events", nil)
			req.Header.Set("Authorization", auth.bearer)
			tc.edit(req)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want || strings.Contains(w.Body.String(), auth.bearer) {
				t.Fatalf("got %d, want %d", w.Code, tc.want)
			}
		})
	}
}

func TestTCPRequiresExplicitBindAuthAndTLS(t *testing.T) {
	cfg := &config.Config{}
	cfg.Daemon.TCP = true
	cfg.Daemon.Port = 7272
	cfg.Daemon.BindAddr = "127.0.0.1"
	if _, err := Resolve(cfg, "profile.yaml"); err == nil {
		t.Fatal("accepted missing authentication")
	}
	dir := t.TempDir()
	cfg.Daemon.TokenFile = filepath.Join(dir, "token")
	cfg.Daemon.TLSCert = filepath.Join(dir, "cert.pem")
	for _, bind := range []string{"", "localhost", "0.0.0.0", "::", "invalid.test"} {
		cfg.Daemon.BindAddr = bind
		if _, err := Resolve(cfg, "profile.yaml"); err == nil {
			t.Fatalf("accepted %q", bind)
		}
	}

	// Reuse Go's synthetic loopback test certificate.
	fixture := httptest.NewTLSServer(http.NotFoundHandler())
	pair := fixture.TLS.Certificates[0]
	addr := fixture.Listener.Addr().(*net.TCPAddr)
	fixture.Close()
	cfg.Daemon.BindAddr = addr.IP.String()
	cfg.Daemon.Port = addr.Port
	if err := createToken(cfg.Daemon.TokenFile); err != nil {
		t.Fatal(err)
	}
	e, err := Resolve(cfg, "profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if ln, _, err := e.Listen(); err == nil {
		ln.Close()
		t.Fatal("accepted missing TLS key")
	}
	key, err := x509.MarshalPKCS8PrivateKey(pair.PrivateKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Daemon.TLSKey = filepath.Join(dir, "key.pem")
	if err := os.WriteFile(cfg.Daemon.TLSCert, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: pair.Certificate[0]}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg.Daemon.TLSKey, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: key}), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err = Resolve(cfg, "profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ln, access, err := e.Listen()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/redirect", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/v1/status", http.StatusTemporaryRedirect)
	})
	srv := &http.Server{Handler: access.Protect(mux)}
	go srv.Serve(ln)
	defer srv.Close()
	client, err := e.Client(3 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()
	resp, err := client.Get(e.BaseURL() + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 || len(resp.TLS.VerifiedChains) == 0 {
		t.Fatal("authenticated TLS request failed")
	}
	for _, dest := range []string{e.BaseURL() + "/redirect", "http://" + e.host + "/v1/status", "https://unrelated.test/v1/status"} {
		if resp, err := client.Get(dest); err == nil {
			resp.Body.Close()
			t.Errorf("accepted %q", dest)
		}
	}
	other := e
	other.tokenFile = filepath.Join(dir, "other")
	if err := createToken(other.tokenFile); err != nil {
		t.Fatal(err)
	}
	second, err := other.Client(3 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer second.CloseIdleConnections()
	denied, err := second.Get(e.BaseURL() + "/v1/status")
	if err != nil {
		t.Fatal(err)
	}
	denied.Body.Close()
	if denied.StatusCode != http.StatusUnauthorized {
		t.Fatalf("other profile token returned %d", denied.StatusCode)
	}
}

func TestLongHomeFallsBackToShortPrivateSocket(t *testing.T) {
	longHome := filepath.Join(t.TempDir(), strings.Repeat("home", 40))
	t.Setenv("HOME", longHome)
	e, err := Resolve(&config.Config{}, filepath.Join(longHome, "alice.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(e.socket) > 103 {
		t.Fatalf("socket path too long for Darwin (%d bytes)", len(e.socket))
	}
	ln, _, err := e.Listen()
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	defer os.Remove(e.tokenFile)
	if err := checkPrivate(filepath.Dir(e.socket), os.ModeDir); err != nil {
		t.Fatal(err)
	}
}

func TestDaemonTokenRejectsHardLinksAndAcceptsRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "token")
	if err := createToken(path); err != nil {
		t.Fatal(err)
	}
	if _, err := readToken(path); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(dir, "other")
	if err := os.Link(path, other); err != nil {
		t.Fatal(err)
	}
	if _, err := readToken(path); err == nil {
		t.Error("accepted a multiply linked token")
	}
	replacement := filepath.Join(dir, "new")
	next := strings.Repeat("a0", 32)
	if err := os.WriteFile(replacement, []byte(next+"\r\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(replacement, path); err != nil {
		t.Fatal(err)
	}
	if got, err := readToken(path); err != nil || got != next {
		t.Fatalf("rotated token rejected: %v", err)
	}
}
