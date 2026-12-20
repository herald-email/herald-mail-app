package mcpserver

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
)

// Keep socket paths short enough for Darwin even with long test names.
func testDaemonSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "herald")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	return filepath.Join(dir, "d.sock")
}

func TestDaemonPostReprobesAfterInitialMiss(t *testing.T) {
	cfg := &config.Config{}
	cfg.Daemon.SocketPath = testDaemonSocket(t)
	client, err := newDaemonConnection(cfg, "alice.yaml")
	if err != nil {
		t.Fatal(err)
	}
	defer client.client.CloseIdleConnections()
	if client.probe() {
		t.Fatal("daemon visible before it started")
	}
	e, err := daemonapi.Resolve(cfg, "alice.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ln, access, err := e.Listen()
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/status", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	mux.HandleFunc("/v1/ping", func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]string
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode daemon post payload: %v", err)
		}
		_, _ = w.Write([]byte("pong:" + payload["hello"]))
	})
	srv := &http.Server{Handler: access.Protect(mux)}
	go srv.Serve(ln)
	defer srv.Close()

	body, status, err := client.post("/v1/ping", map[string]string{"hello": "world"})
	if err != nil || status != http.StatusOK || string(body) != "pong:world" {
		t.Fatalf("failed to re-probe: %d %q %v", status, body, err)
	}

	// An independent MCP instance must not inherit the first client's grant.
	cfg.Daemon.SocketPath = testDaemonSocket(t)
	other, err := newDaemonConnection(cfg, "bob.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := other.post("/v1/ping", nil); err == nil {
		t.Error("second profile reused the first daemon")
	}
}
