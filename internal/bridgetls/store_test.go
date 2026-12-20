package bridgetls

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func certificate(t *testing.T, host string, expiry time.Time) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-2 * time.Hour), NotAfter: expiry}
	if ip := net.ParseIP(host); ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	} else {
		tmpl.DNSNames = []string{host}
	}
	raw, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: raw})
}

func fixture(t *testing.T, data []byte) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "bridge.pem")
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	return file
}

func testHome(t *testing.T) string {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	return filepath.Join(home, ".herald", fileName)
}

func TestInvalidBridgeImportPreservesTrust(t *testing.T) {
	dest := testHome(t)
	valid := certificate(t, "127.0.0.1", time.Now().Add(time.Hour))
	if _, err := Import(fixture(t, valid), false); err != nil {
		t.Fatal(err)
	}
	key := []byte("-----BEGIN PRIVATE KEY-----\nprivate-data\n-----END PRIVATE KEY-----\n")
	for _, bad := range [][]byte{
		nil, []byte("broken"), bytes.Repeat([]byte{'x'}, maxCertBytes+1),
		certificate(t, "127.0.0.1", time.Now().Add(-time.Hour)),
		certificate(t, "example.test", time.Now().Add(time.Hour)),
		bytes.Join([][]byte{valid, valid}, nil), bytes.Join([][]byte{key, valid}, nil), bytes.Join([][]byte{valid, key}, nil),
	} {
		if _, err := Import(fixture(t, bad), true); err == nil || strings.Contains(err.Error(), "private-data") {
			t.Fatal("invalid input accepted or exposed")
		}
		data, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(data, valid) {
			t.Fatal("failed rotation lost the prior certificate")
		}
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(dest)
		if err != nil || fi.Mode().Perm() != 0600 {
			t.Fatal("certificate file should be owner-only")
		}
	}
	// A stale staged write from an interrupted import must not become trusted.
	if err := os.WriteFile(filepath.Join(filepath.Dir(dest), ".bridge-interrupted"), key, 0600); err != nil {
		t.Fatal(err)
	}
	if status, err := Status(); err != nil || !strings.HasPrefix(status, "SHA-256") {
		t.Fatal("interrupted import affected active trust")
	}
}

func TestBridgeTrustScopeAndPin(t *testing.T) {
	testHome(t)
	file := fixture(t, certificate(t, "127.0.0.1", time.Now().Add(time.Hour)))
	leaf, err := readCertificate(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		vendor, host string
		pin          bool
	}{
		{"ProtonMail", "localhost", true}, {"protonmail", "::1", true}, {"protonmail", "127.0.0.1", true},
		{"imap", "127.0.0.1", false}, {"protonmail", "localhost.example.test", false}, {"protonmail", "imap.example.test", false},
	} {
		cfg, err := Config(tc.vendor, tc.host, file)
		if err != nil || cfg.InsecureSkipVerify || (cfg.RootCAs != nil) != tc.pin || (cfg.VerifyConnection != nil) != tc.pin {
			t.Fatalf("unexpected policy for %v: %v", tc, err)
		}
		if !tc.pin {
			if cfg.ServerName != tc.host {
				t.Fatal("changed remote hostname")
			}
			continue
		}
		if cfg.ServerName != "127.0.0.1" || cfg.VerifyConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{leaf}}) != nil {
			t.Fatal("configured loopback certificate rejected")
		}
		if cfg.VerifyConnection(tls.ConnectionState{PeerCertificates: []*x509.Certificate{{Raw: []byte("different")}}}) == nil {
			t.Fatal("different leaf matched pin")
		}
	}
	for _, path := range []string{"relative.pem", file + ".missing", fixture(t, []byte("malformed"))} {
		if _, err := Config("protonmail", "localhost", path); err == nil {
			t.Fatal("explicit invalid file fell back to system trust")
		}
	}
}

func TestUnsafeBridgeFileFailsClosed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permissions and symlinks")
	}
	dest := testHome(t)
	if err := os.Mkdir(filepath.Dir(dest), 0700); err != nil {
		t.Fatal(err)
	}
	file := fixture(t, certificate(t, "localhost", time.Now().Add(time.Hour)))
	if err := os.Symlink(file, dest); err != nil {
		t.Fatal(err)
	}
	if _, err := Config("protonmail", "localhost", ""); err == nil {
		t.Fatal("accepted symlinked default")
	}
	if _, err := Import(file, true); err == nil {
		t.Fatal("replaced symlink")
	}
	if err := os.Chmod(file, 0666); err != nil {
		t.Fatal(err)
	}
	if _, err := Config("protonmail", "localhost", file); err == nil {
		t.Fatal("accepted writable certificate")
	}
}
