package cli

import (
	"bytes"
	"context"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/imap"
	"github.com/herald-email/herald-mail-app/internal/smtp"
	"github.com/herald-email/herald-mail-app/internal/testmail"
)

func TestBridgeTrustRoutingAndHelp(t *testing.T) {
	args := []string{"herald", "bridge-trust", "-cert", "bridge.pem"}
	cmd, rest := rootCommandFromArgs(args)
	if cmd != rootCommandBridgeTrust || !slices.Equal(rest, args[2:]) {
		t.Fatal("bridge-trust must run before profile access")
	}
	var buf bytes.Buffer
	printRootHelp(&buf, "herald", flag.NewFlagSet("herald", flag.ContinueOnError))
	if !strings.Contains(buf.String(), "herald bridge-trust") {
		t.Fatal("bridge-trust missing from root help")
	}
	for _, args := range [][]string{nil, {"-replace"}, {"-cert", "x", "-check"}, {"-check", "-replace"}, {"-check", "unexpected"}, {"-cert", "-replace"}} {
		if got := runBridgeTrust(args, &buf, &buf); got != 2 {
			t.Fatalf("%v got exit %d", args, got)
		}
	}
}

func TestBridgeUpgradeAndExplicitRotation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".herald")
	call := func(want int, args ...string) string {
		t.Helper()
		var buf bytes.Buffer
		if code := runBridgeTrust(args, &buf, &buf); code != want {
			t.Fatalf("exit %d, want %d: %s", code, want, buf.String())
		}
		return buf.String()
	}
	if !strings.Contains(call(0, "-check"), "System trust") {
		t.Fatal("expected system trust on first launch")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("status wrote to the profile")
	}
	cfg := testmail.Start(t).Account(testmail.DefaultAliceAddress).Config("")
	first := cfg.BridgeCertificate
	cfg.BridgeCertificate = "" // Old profiles have only the vendor, endpoints and credentials.
	check := func(trusted bool) {
		t.Helper()
		c := imap.New(cfg, "", nil, nil)
		defer c.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		for proto, err := range map[string]error{"IMAP": c.Connect(), "SMTP": smtp.New(cfg).Check(ctx)} {
			if (err == nil) != trusted || (!trusted && !strings.Contains(err.Error(), "bridge-trust")) {
				t.Fatalf("%s trusted=%t: %v", proto, trusted, err)
			}
		}
	}
	check(false)
	status := call(0, "-cert", first)
	if !strings.Contains(status, "SHA-256") || call(0, "-check") != status || call(0, "-cert", first) != status {
		t.Fatal("import not stable")
	}
	check(true)
	second := testmail.Start(t).Account(testmail.DefaultAliceAddress).Config("")
	next := second.BridgeCertificate
	second.BridgeCertificate = ""
	cfg = second
	check(false)
	if !strings.Contains(call(1, "-cert", next), "-replace") || call(0, "-check") != status {
		t.Fatal("replacement requires approval")
	}
	if call(0, "-cert", next, "-replace") == status {
		t.Fatal("rotation did not change certificate")
	}
	check(true)
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 1 || files[0].Name() != "bridge-cert.pem" {
		t.Fatal("unexpected profile side effects")
	}
}
