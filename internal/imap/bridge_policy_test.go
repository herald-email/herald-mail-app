package imap

import (
	"github.com/herald-email/herald-mail-app/internal/config"
	"testing"
)

func TestBridgeNeedsExplicitLocalAddress(t *testing.T) {
	cfg := &config.Config{Vendor: "protonmail"}
	c := &Client{cfg: cfg}
	for _, host := range []string{"imap.example.test", "localhost.example.test"} {
		cfg.Server.Host = host
		if c.isLocalServer() {
			t.Error("remote vendor counted as bridge")
		}
	}
	for _, host := range []string{"127.0.0.1", "localhost", "::1"} {
		cfg.Server.Host = host
		if !c.isLocalServer() {
			t.Errorf("local host %s rejected", host)
		}
	}
}
