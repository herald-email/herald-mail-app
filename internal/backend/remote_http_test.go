package backend

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/iotest"

	"github.com/herald-email/herald-mail-app/internal/models"
)

type responseRoundTrip func(*http.Request) (*http.Response, error)

func (f responseRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		defer r.Body.Close()
	}
	return f(r)
}

func remoteWithTransport(f responseRoundTrip) *RemoteBackend {
	return &RemoteBackend{
		baseURL:      "http://daemon.invalid",
		httpClient:   &http.Client{Transport: f},
		progressCh:   make(chan models.ProgressInfo, 1),
		syncEventsCh: make(chan models.FolderSyncEvent, 1),
		newEmailsCh:  make(chan models.NewEmailsNotification),
		validIDsCh:   make(chan map[string]bool),
		sseCancel:    func() {},
	}
}

func TestRemotePostEncodingFailureDoesNotSend(t *testing.T) {
	calls := 0
	b := remoteWithTransport(func(*http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}"))}, nil
	})
	invalid := map[string]any{"unsupported": make(chan int)}
	if err := b.post("/v1/rules", invalid); err == nil {
		t.Error("post accepted an unencodable request")
	}
	if err := b.postOut("/v1/drafts", invalid, &struct{}{}); err == nil {
		t.Error("postOut accepted an unencodable request")
	}
	if calls != 0 {
		t.Errorf("sent %d unencodable requests", calls)
	}
}

func TestRemoteDaemonErrorResponses(t *testing.T) {
	for _, tc := range []struct{ name, body, want string }{
		{"json", `{"error":"action rejected"}`, "daemon: action rejected"},
		{"empty", "", "daemon: HTTP 503"},
		{"non-JSON", "private text", "daemon: HTTP 503"},
		{"wrong type", `{"error":"private text","error":42}`, "daemon: HTTP 503"},
		{"trailing content", `{"error":"private text"} trailing`, "daemon: HTTP 503"},
		{"blank", `{"error":" "}`, "daemon: HTTP 503"},
		{"oversized", `{"error":"private text"}` + strings.Repeat(" ", 64<<10), "daemon: HTTP 503"},
		{"invalid UTF-8", "{\"error\":\"private text\xff\"}", "daemon: HTTP 503"},
		{"null replacement", `{"error":"private text","error":null}`, "daemon: HTTP 503"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := remoteWithTransport(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			for action, err := range map[string]error{
				"get":     b.get("/v1/folders", &[]string{}),
				"post":    b.post("/v1/sync", nil),
				"postOut": b.postOut("/v1/drafts", nil, &struct{}{}),
				"delete":  b.delete("/v1/drafts/1"),
			} {
				if err == nil || err.Error() != tc.want {
					t.Errorf("%s returned %v, want %q", action, err, tc.want)
				}
			}
		})
	}
}

func TestRemoteDraftUpdateRetainsStatusOnErrorBodyReadFailure(t *testing.T) {
	b := remoteWithTransport(func(*http.Request) (*http.Response, error) {
		body := io.MultiReader(strings.NewReader(`{"error":"private text"}`), iotest.ErrReader(io.ErrUnexpectedEOF))
		return &http.Response{StatusCode: 404, Body: io.NopCloser(body)}, nil
	})
	_, _, err := b.UpdateRawDraftForAccount("personal", 42, "DRAFT", []byte("draft"))
	if !errors.Is(err, ErrDraftUpdateUnsupported) {
		t.Fatalf("expected old daemon compatibility, got %v", err)
	}
}

func TestRemoteAcknowledgedMutationsIgnoreBodyDisposalFailure(t *testing.T) {
	calls := 0
	b := remoteWithTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		status := http.StatusAccepted
		if r.Method == http.MethodDelete {
			status = http.StatusNotFound
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(iotest.ErrReader(io.ErrUnexpectedEOF))}, nil
	})
	if err := b.post("/v1/emails/send", map[string]string{"body": "synthetic"}); err != nil {
		t.Errorf("acknowledged send: %v", err)
	}
	if err := b.delete("/v1/drafts/1"); err != nil {
		t.Errorf("already absent draft: %v", err)
	}
	if calls != 2 {
		t.Fatalf("got %d requests, want 2", calls)
	}
}

func TestRemoteLoadReportsSafeFailure(t *testing.T) {
	b := remoteWithTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 500, Body: io.NopCloser(strings.NewReader(`{"error":"private text"}`))}, nil
	})
	b.Load("INBOX")
	select {
	case event := <-b.SyncEvents():
		if event.Folder != "INBOX" || event.Phase != models.SyncPhaseError || event.Message == "" || event.Error == "" || strings.Contains(event.Message+event.Error, "private text") {
			t.Errorf("unexpected sync failure: %+v", event)
		}
	default:
		t.Error("missing sync failure")
	}
	select {
	case p := <-b.Progress():
		if p.Phase != "error" || p.Message == "" || strings.Contains(p.Message, "private text") {
			t.Errorf("unexpected progress: %+v", p)
		}
	default:
		t.Error("missing progress failure")
	}
}

func TestRemoteLoadFailureAfterClose(t *testing.T) {
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	b := remoteWithTransport(func(*http.Request) (*http.Response, error) {
		close(started)
		<-release
		return nil, errors.New("transport unavailable")
	})
	go func() {
		defer close(done)
		b.Load("INBOX")
	}()
	<-started
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	close(release)
	<-done
}
