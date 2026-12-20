package imap

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/testmail"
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

func TestBridgeRequiresTrustBeforeResolvingPassword(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX helper")
	}
	t.Setenv("HOME", t.TempDir())
	lab := testmail.Start(t)
	fixture := lab.Account(testmail.DefaultAliceAddress).Config("")
	// An upgraded profile has no explicit trust material.
	cfg := &config.Config{Vendor: fixture.Vendor, Server: fixture.Server, Credentials: fixture.Credentials}
	marker := filepath.Join(t.TempDir(), "calls")
	cfg.Credentials.Password = ""
	cfg.Credentials.PasswordCommand = &config.PasswordCommand{Args: []string{"sh", "-c", `touch "$1"; printf 'password\r\n'`, "helper", marker}}
	c := New(cfg, "", nil, nil)
	defer c.Close()
	err := c.Connect()
	if _, statErr := os.Stat(marker); !os.IsNotExist(statErr) {
		t.Error("password command ran before Bridge trust was established")
	}
	if err == nil || !strings.Contains(err.Error(), "bridge-trust") || c.client != nil {
		t.Errorf("expected failed handshake with migration instructions and a closed connection, got %v", err)
	}
}
