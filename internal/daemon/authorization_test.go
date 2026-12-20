package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestDaemonRoutesFailClosedWithoutAuthorization(t *testing.T) {
	s := &Server{backend: backend.NewDemoBackend(), broadcaster: NewBroadcaster()}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	for _, path := range []string{"/v1/status", "/v1/emails", "/v1/events", "/v1/emails?account_id=personal"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://herald.local"+path, nil)
			ctx := t.Context()
			if path == "/v1/events" {
				// Cancel before calling so an accidentally authorized stream returns.
				var cancel func()
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req.WithContext(ctx))
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("uncredentialed request returned %d, want 401", rec.Code)
			}
		})
	}
}

// Use the production listener and client on a private Unix socket, keeping
// the path short enough for the Darwin socket limit.
func serveAuthenticatedTestDaemon(t *testing.T, s *Server) (daemonapi.Endpoint, *http.Client) {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "herald")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	cfg := &config.Config{}
	cfg.Daemon.SocketPath = filepath.Join(dir, "d.sock")
	endpoint, err := daemonapi.Resolve(cfg, "profile.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ln, access, err := endpoint.Listen()
	if err != nil {
		t.Fatal(err)
	}
	s.access = access
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	client, err := endpoint.Client(3 * time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	return endpoint, client
}

func TestDaemonRejectsUnauthenticatedSensitiveOperations(t *testing.T) {
	s := &Server{cfg: &config.Config{}, backend: backend.NewDemoBackend(), broadcaster: NewBroadcaster()}
	endpoint, client := serveAuthenticatedTestDaemon(t, s)
	raw := &http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", endpoint.Address())
		},
	}}
	defer raw.CloseIdleConnections()
	for _, op := range []string{
		"GET /v1/status", "GET /v1/events", "GET /v1/emails?account_id=personal",
		"GET /v1/emails/id/body", "GET /v1/emails/id/attachments/file?dest_path=test",
		"POST /v1/sync", "POST /v1/emails/send", "POST /v1/emails/id/reply",
		"DELETE /v1/emails/id", "POST /v1/emails/bulk-delete", "POST /v1/drafts/1/send",
		"PATCH /v1/calendar/events/id", "DELETE /v1/calendar/events/id",
		"POST /v1/rules", "POST /v1/cleanup-rules/run",
	} {
		method, path, _ := strings.Cut(op, " ")
		for _, credentials := range []string{"", "Bearer " + strings.Repeat("b", 64)} {
			req, err := http.NewRequest(method, endpoint.BaseURL()+path, nil)
			if err != nil {
				t.Fatal(err)
			}
			if credentials != "" {
				req.Header.Set("Authorization", credentials)
			}
			resp, err := raw.Do(req)
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != http.StatusUnauthorized {
				t.Errorf("%s: status %d", op, resp.StatusCode)
			}
		}
	}

	resp, err := client.Get(endpoint.BaseURL() + "/v1/events")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	line, err := bufio.NewReader(resp.Body).ReadString('\n')
	if err != nil || resp.StatusCode != http.StatusOK || line != ": connected\n" {
		t.Fatalf("authorized SSE: %d %q %v", resp.StatusCode, line, err)
	}
}

func TestDaemonRejectsOtherAccountScopes(t *testing.T) {
	s := &Server{cfg: &config.Config{}, backend: backend.NewDemoBackend(), broadcaster: NewBroadcaster()}
	endpoint, client := serveAuthenticatedTestDaemon(t, s)
	for _, tc := range []struct{ method, path, body string }{
		{"GET", "/v1/emails?account_id=other", ""},
		{"GET", "/v1/events?source_id=other", ""},
		{"GET", "/v1/emails?account_id=default&account_id=other", ""},
		{"GET", "/v1/emails/id/body?local_id=mail:default-mail:other:INBOX:id", ""},
		{"DELETE", "/v1/emails/id?source_id=default-mail&account_id=other", ""},
		{"POST", "/v1/threads/archive", `{"source_id":"default-mail","account_id":"other","folder":"INBOX","subject":"x"}`},
		{"POST", "/v1/emails/bulk-delete", `{"message_ids":["id"],"local_ids":["mail:default-mail:other:INBOX:id"]}`},
		{"POST", "/v1/emails/bulk-move", `{"message_ids":["id"],"source_id":"other","to_folder":"Trash"}`},
		{"PATCH", "/v1/calendar/events/id", `{"local_id":"calendar:default-calendar:other:primary:id:"}`},
	} {
		req, err := http.NewRequest(tc.method, endpoint.BaseURL()+tc.path, strings.NewReader(tc.body))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusForbidden {
			t.Errorf("%s %s: status %d, want 403", tc.method, tc.path, resp.StatusCode)
		}
	}
}

func TestDaemonProfileFiltersUnscopedMailAndStream(t *testing.T) {
	s, mb := newScopedReadTestServer(t)
	work, personal := duplicateMessageRefs(t, mb)
	s.cfg = &config.Config{Sources: []config.SourceConfig{{ID: string(work.SourceID), AccountID: string(work.AccountID)}}}
	s.broadcaster = NewBroadcaster()
	endpoint, client := serveAuthenticatedTestDaemon(t, s)
	resp, err := client.Get(endpoint.BaseURL() + "/v1/emails")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var emails []models.EmailData
	if err := json.NewDecoder(resp.Body).Decode(&emails); err != nil {
		t.Fatal(err)
	}
	if len(emails) == 0 {
		t.Error("no mail returned for authorized profile")
	}
	for _, email := range emails {
		if email.AccountID != work.AccountID || email.SourceID != work.SourceID {
			t.Error("unscoped timeline returned another account")
			break
		}
	}

	sub := subscribeTestBroadcaster(s.broadcaster)
	s.broadcastNewEmails(models.NewEmailsNotification{
		SourceID: work.SourceID, AccountID: work.AccountID,
		Emails: []*models.EmailData{{SourceID: personal.SourceID, AccountID: personal.AccountID, Subject: "foreign"}},
	})
	select {
	case line := <-sub:
		if strings.Contains(line, "foreign") {
			t.Error("stream included another account")
		}
	default:
	}
}

func TestDaemonPIDDoesNotFollowSymlink(t *testing.T) {
	dir := t.TempDir()
	pid, file := filepath.Join(dir, "daemon.pid"), filepath.Join(dir, "untouched")
	if err := os.WriteFile(file, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, pid); err != nil {
		t.Fatal(err)
	}
	_ = WritePID(pid)
	if data, err := os.ReadFile(file); err != nil || string(data) != "keep" {
		t.Error("pid write followed a symlink")
	}
}
