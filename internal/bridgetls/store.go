package bridgetls

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

const (
	fileName     = "bridge-cert.pem"
	maxCertBytes = 64 << 10
)

func storeDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil || !filepath.IsAbs(home) {
		return "", errors.New("cannot locate Herald home directory")
	}
	return filepath.Join(home, ".herald"), nil
}

// Only an absent default pin selects system trust. Broken files, links and
// permission errors must fail closed, including after a failed rotation.
func current() (*x509.Certificate, error) {
	dir, err := storeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(dir, fileName)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err := checkDirectory(dir); err != nil {
		return nil, err
	}
	return readCertificate(path)
}

func checkDirectory(dir string) error {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || writableByOthers(info) {
		return errors.New("use a real, user-controlled Herald directory without group or public write access")
	}
	return nil
}

func writableByOthers(info os.FileInfo) bool {
	return runtime.GOOS != "windows" && info.Mode().Perm()&0022 != 0
}

func readCertificate(path string) (*x509.Certificate, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || writableByOthers(info) {
		return nil, errors.New("expected a regular certificate file without group or public write access")
	}
	f, err := os.OpenInRoot(filepath.Dir(path), filepath.Base(path))
	if err != nil {
		return nil, errors.New("cannot open certificate")
	}
	defer f.Close()
	actual, err := f.Stat()
	if err != nil || !os.SameFile(info, actual) {
		return nil, errors.New("certificate file changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCertBytes+1))
	if err != nil || len(data) > maxCertBytes {
		return nil, errors.New("cannot read certificate or file exceeds 64 KiB")
	}
	data = bytes.TrimSpace(data)
	block, rest := pem.Decode(data)
	if block == nil || block.Type != "CERTIFICATE" || len(block.Headers) != 0 || len(bytes.TrimSpace(rest)) != 0 ||
		!bytes.HasPrefix(data, []byte("-----BEGIN CERTIFICATE-----")) || bytes.Count(data, []byte("-----BEGIN ")) != 1 {
		return nil, errors.New("supply exactly one public PEM certificate without private keys")
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil || loopbackName(cert) == "" {
		return nil, errors.New("invalid certificate or missing localhost or loopback address")
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, DNSName: loopbackName(cert)}); err != nil {
		return nil, fmt.Errorf("unusable Bridge server certificate: %w", err)
	}
	return cert, nil
}

func fingerprint(cert *x509.Certificate) string {
	return fmt.Sprintf("SHA-256 %X", sha256.Sum256(cert.Raw))
}

// Status reports Herald's default trust choice without contacting the server.
func Status() (string, error) {
	cert, err := current()
	if err != nil {
		return "", err
	}
	if cert == nil {
		return "System trust (no imported certificate)", nil
	}
	return fingerprint(cert), nil
}

// Import publishes a validated public certificate. Link provides atomic
// create-if-absent even for simultaneous first launches. Only an operator
// explicitly rotating the pin may replace an existing directory entry.
func Import(path string, replace bool) (string, error) {
	cert, err := readCertificate(path)
	if err != nil {
		return "", err
	}
	dir, err := storeDir()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("cannot create Herald directory")
	}
	if err := checkDirectory(dir); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", errors.New("cannot open Herald directory")
	}
	defer root.Close()
	if existing, err := root.Lstat(fileName); err == nil {
		if !existing.Mode().IsRegular() {
			return "", errors.New("refusing to replace an unsafe certificate path")
		}
		if !replace {
			if old, err := current(); err == nil && old != nil && cert.Equal(old) {
				return fingerprint(cert), nil
			}
			return "", errors.New("a Bridge certificate is already installed, verify the new export and use -replace to rotate")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", errors.New("cannot inspect existing Bridge certificate")
	}

	tmp := ".bridge-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return "", errors.New("cannot create temporary certificate")
	}
	defer func() { _ = root.Remove(tmp) }()
	err = pem.Encode(f, &pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw})
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return "", errors.New("cannot write Bridge certificate")
	}
	if replace {
		err = root.Rename(tmp, fileName)
	} else {
		err = root.Link(tmp, fileName)
	}
	if err != nil {
		return "", errors.New("cannot install Bridge certificate, check permissions and existing trust")
	}
	return fingerprint(cert), nil
}
