// Package bridgetls defines the shared IMAP and SMTP trust policy for Proton Mail Bridge.
package bridgetls

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"strings"
)

func IsBridge(vendor, host string) bool {
	return strings.EqualFold(strings.TrimSpace(vendor), "protonmail") &&
		(strings.EqualFold(host, "localhost") || net.ParseIP(host).IsLoopback())
}

func importHint(certPath string) string {
	if certPath != "" {
		return "verify the public certificate at the configured bridge_certificate path"
	}
	return "export the public certificate from Proton Mail Bridge and run herald bridge-trust -cert <file>"
}

var errPinMismatch = errors.New("Bridge certificate changed")

// Config uses normal system verification unless a local Bridge has an explicit
// certificate. A configured file is mandatory and never falls back to the OS.
func Config(vendor, host, certPath string) (*tls.Config, error) {
	cfg := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if !IsBridge(vendor, host) {
		return cfg, nil
	}
	var cert *x509.Certificate
	var err error
	if certPath == "" {
		cert, err = current()
	} else if !filepath.IsAbs(certPath) {
		return nil, errors.New("bridge_certificate requires an absolute file path")
	} else {
		cert, err = readCertificate(certPath)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot load Bridge certificate (%w), %s", err, importHint(certPath))
	}
	if cert == nil {
		return cfg, nil
	}

	roots := x509.NewCertPool()
	roots.AddCert(cert)
	cfg.RootCAs = roots
	// Bridge can advertise 127.0.0.1 while the profile uses localhost or ::1.
	// Only the imported, exact loopback leaf qualifies for this alias.
	if cert.VerifyHostname(host) != nil {
		cfg.ServerName = loopbackName(cert)
	}
	cfg.VerifyConnection = func(cs tls.ConnectionState) error {
		if len(cs.PeerCertificates) == 0 || !cert.Equal(cs.PeerCertificates[0]) {
			return errPinMismatch
		}
		return nil
	}
	return cfg, nil
}

func loopbackName(cert *x509.Certificate) string {
	for _, name := range []string{"127.0.0.1", "localhost", "::1"} {
		if cert.VerifyHostname(name) == nil {
			return name
		}
	}
	return ""
}

func WrapError(vendor, host, certPath string, err error) error {
	var verification *tls.CertificateVerificationError
	if IsBridge(vendor, host) && (errors.As(err, &verification) || errors.Is(err, errPinMismatch)) {
		return fmt.Errorf("Bridge TLS verification failed, %s: %w", importHint(certPath), err)
	}
	return err
}
