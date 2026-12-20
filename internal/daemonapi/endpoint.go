// Package daemonapi shares the daemon transport and credential policy between
// the listener and all Herald clients, including long-lived event streams.
package daemonapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/storageguard"
)

// Endpoint contains paths, never secret contents. A profile's local endpoint
// must not be discovered via another profile's default host and port.
type Endpoint struct {
	socket, host, tokenFile, cert, key string
	autoToken                          bool
}

func Resolve(cfg *config.Config, configPath string) (Endpoint, error) {
	d := cfg.Daemon
	var e Endpoint
	if d.TCP {
		ip := net.ParseIP(d.BindAddr)
		if ip == nil || ip.IsUnspecified() || ip.IsMulticast() || d.Port < 1 || d.Port > 65535 {
			return e, errors.New("daemon TCP requires a specific IP address and port")
		}
		if d.SocketPath != "" || d.TokenFile == "" || d.TLSCert == "" {
			return e, errors.New("daemon TCP requires token_file and tls_cert, and cannot use socket_path")
		}
		e.host = net.JoinHostPort(ip.String(), strconv.Itoa(d.Port))
		e.cert, e.key = d.TLSCert, d.TLSKey
	} else {
		e.host = "herald.local"
		e.socket = d.SocketPath
		if e.socket == "" {
			path, err := filepath.Abs(configPath)
			if err != nil {
				return Endpoint{}, err
			}
			h := sha256.New()
			fmt.Fprintln(h, path)
			for _, src := range cfg.NormalizedSources() {
				fmt.Fprintf(h, "%q\n", []string{src.Kind, src.ID, src.AccountID, src.Provider, src.Credentials.Username, src.IMAP.Host, src.Google.Email, src.CalDAV.URL, src.CalDAV.Username})
			}
			name := fmt.Sprintf("%x.sock", h.Sum(nil)[:12])
			home, err := os.UserHomeDir()
			if err != nil {
				return Endpoint{}, err
			}
			e.socket = filepath.Join(home, ".herald", "run", name)
			// Darwin allows only 103 bytes before the terminating NUL. Keep
			// the same strict ownership checks in a sticky system temp dir.
			if len(e.socket) > 103 {
				e.socket = filepath.Join("/tmp", fmt.Sprintf("herald-%d", os.Geteuid()), name)
			}
		}
	}
	e.tokenFile = d.TokenFile
	if e.tokenFile == "" {
		e.autoToken = true
		e.tokenFile = e.socket + ".token"
	}
	for _, path := range []*string{&e.socket, &e.tokenFile, &e.cert, &e.key} {
		if *path == "" {
			continue
		}
		expanded, err := config.ExpandPath(*path)
		if err != nil || !filepath.IsAbs(expanded) {
			return Endpoint{}, errors.New("daemon paths must be absolute or start with ~/")
		}
		*path = filepath.Clean(expanded)
	}
	if len(e.socket) > 103 {
		return Endpoint{}, errors.New("daemon socket_path must fit in 103 bytes")
	}
	return e, nil
}

// TokenPath returns the resolved path without creating or reading a token.
func (e Endpoint) TokenPath() string { return e.tokenFile }

func (e Endpoint) BaseURL() string {
	if e.socket != "" {
		return "http://" + e.host
	}
	return "https://" + e.host
}

func (e Endpoint) Address() string {
	if e.socket != "" {
		return e.socket
	}
	return e.BaseURL()
}

// Access is populated only after a successful bind. The zero value denies
// every request, including probes and streaming subscriptions.
type Access struct {
	host, bearer string
	tls          bool
}

func (a Access) Protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		auth := r.Header.Values("Authorization")
		if a.bearer == "" || len(auth) != 1 || subtle.ConstantTimeCompare([]byte(auth[0]), []byte(a.bearer)) != 1 {
			w.Header().Set("WWW-Authenticate", `Bearer realm="herald"`)
			http.Error(w, "daemon authorization required", http.StatusUnauthorized)
			return
		}
		if (a.tls && r.TLS == nil) || r.Host != a.host || len(r.Header.Values("Origin")) != 0 {
			http.Error(w, "request not permitted", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (e Endpoint) Listen() (net.Listener, Access, error) {
	if e.socket != "" {
		dir := filepath.Dir(e.socket)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, Access{}, err
		}
		if err := checkPrivate(dir, os.ModeDir); err != nil {
			return nil, Access{}, err
		}
		if e.autoToken {
			if err := createToken(e.tokenFile); err != nil {
				return nil, Access{}, err
			}
		}
	}
	token, err := readToken(e.tokenFile)
	if err != nil {
		return nil, Access{}, err
	}
	access := Access{host: e.host, bearer: "Bearer " + token, tls: e.socket == ""}
	if e.socket == "" {
		if e.key == "" {
			return nil, Access{}, errors.New("daemon TCP requires tls_key on the server")
		}
		if err := storageguard.Check(e.key); err != nil {
			return nil, Access{}, err
		}
		if err := checkPrivate(e.key, 0); err != nil {
			return nil, Access{}, err
		}
		pair, err := tls.LoadX509KeyPair(e.cert, e.key)
		if err != nil {
			return nil, Access{}, fmt.Errorf("load daemon TLS certificate: %w", err)
		}
		host, _, _ := net.SplitHostPort(e.host)
		leaf, err := x509.ParseCertificate(pair.Certificate[0])
		if err != nil {
			return nil, Access{}, err
		}
		if err := leaf.VerifyHostname(host); err != nil {
			return nil, Access{}, fmt.Errorf("daemon certificate does not match bind address: %w", err)
		}
		ln, err := tls.Listen("tcp", e.host, &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{pair}})
		if err != nil {
			return nil, Access{}, err
		}
		return ln, access, nil
	}
	// Only clear a stale socket in our own private directory. Never unlink a
	// live service, symlink or unrelated file.
	if info, err := os.Lstat(e.socket); err == nil && info.Mode().Type() == os.ModeSocket {
		conn, err := net.DialTimeout("unix", e.socket, time.Second)
		if err == nil {
			conn.Close()
		} else if errors.Is(err, syscall.ECONNREFUSED) {
			if err := os.Remove(e.socket); err != nil {
				return nil, Access{}, err
			}
		}
	}
	ln, err := net.Listen("unix", e.socket)
	if err != nil {
		return nil, Access{}, err
	}
	if err := os.Chmod(e.socket, 0o600); err != nil {
		ln.Close()
		return nil, Access{}, err
	}
	return ln, access, nil
}

func createToken(path string) error {
	if err := storageguard.Check(path); err != nil {
		return err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer root.Close()
	f, err := root.OpenFile(filepath.Base(path), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var secret [32]byte
	rand.Read(secret[:])
	if _, err := fmt.Fprintf(f, "%x\n", secret); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

// OpenPrivateRecord checks both the directory entry and the opened handle
// before any PID or token bytes are read. Reject links and substitution, but
// allow a new private file to be installed atomically between requests.
func OpenPrivateRecord(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !privateRecord(info) {
		return nil, errors.New("daemon record must be an owner-only regular file with exactly one link")
	}
	f, err := root.OpenFile(name, privateReadFlags, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) || !privateRecord(opened) {
		_ = f.Close()
		return nil, errors.New("daemon record changed during open")
	}
	return f, nil
}

func readToken(path string) (string, error) {
	if err := storageguard.Check(path); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return "", err
	}
	defer root.Close()
	f, err := OpenPrivateRecord(root, filepath.Base(path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 67))
	if err != nil {
		return "", err
	}
	token := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if _, err := hex.DecodeString(token); len(token) != 64 || err != nil {
		return "", errors.New("daemon token_file must contain 32 random bytes encoded as 64 hexadecimal digits")
	}
	return token, nil
}

// Client uses neither environment proxies nor redirects. Each request loads
// its own token so a previously started MCP process can discover a new daemon.
func (e Endpoint) Client(timeout time.Duration) (*http.Client, error) {
	base := &http.Transport{IdleConnTimeout: 90 * time.Second, TLSHandshakeTimeout: 10 * time.Second}
	if e.socket != "" {
		base.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			if err := checkPrivate(filepath.Dir(e.socket), os.ModeDir); err != nil {
				return nil, err
			}
			if err := checkPrivate(e.socket, os.ModeSocket); err != nil {
				return nil, err
			}
			return (&net.Dialer{}).DialContext(ctx, "unix", e.socket)
		}
	} else {
		pem, err := os.ReadFile(e.cert)
		if err != nil {
			return nil, err
		}
		roots := x509.NewCertPool()
		if !roots.AppendCertsFromPEM(pem) {
			return nil, errors.New("invalid daemon tls_cert")
		}
		base.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: &credentialTransport{Transport: base, endpoint: e},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("daemon redirects are not permitted")
		},
	}, nil
}

type credentialTransport struct {
	*http.Transport
	endpoint Endpoint
}

func (t *credentialTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	e := t.endpoint
	if req.URL.Scheme+"://"+req.URL.Host != e.BaseURL() || req.URL.User != nil || req.Host != e.host {
		return nil, errors.New("invalid daemon request destination")
	}
	token, err := readToken(e.tokenFile)
	if err != nil {
		return nil, err
	}
	r := req.Clone(req.Context())
	r.Header.Set("Authorization", "Bearer "+token)
	return t.Transport.RoundTrip(r)
}
