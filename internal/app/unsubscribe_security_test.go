package app

import (
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/unsubscribe"
	"net/http"
	"net/http/httptest"
	"sync/atomic"

	"testing"
)

func TestUnsubscribeOneClickRejectsLocalDestination(t *testing.T) {
	msg := unsubscribeCmd(&models.EmailBody{ListUnsubscribe: "<https://127.0.0.1/forbidden>", ListUnsubscribePost: "List-Unsubscribe=One-Click"})().(UnsubscribeResultMsg)
	if msg.Err == nil || msg.Method != "" {
		t.Fatal("unsafe destination reported as success")
	}
}

func TestUnsubscribeCancelledOnDisconnect(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.WriteHeader(204) }))
	defer srv.Close()
	old := unsubscribe.Default
	unsubscribe.Default = unsubscribe.NewSender(srv.Client().Transport)
	defer func() { unsubscribe.Default = old }()
	m := makeSizedModel(t, 80, 24)
	m.timeline.selectedEmail = &models.EmailData{MessageID: "synthetic", Sender: "news@herald.test"}
	m.timeline.body = &models.EmailBody{ListUnsubscribe: "<" + srv.URL + ">", ListUnsubscribePost: "List-Unsubscribe=One-Click"}
	cmd, ok := m.unsubscribeCurrentTimelineImmediately()
	if !ok || cmd == nil {
		t.Fatal("missing action")
	}
	m.clearDisconnectedState()
	if msg := cmd().(UnsubscribeResultMsg); msg.Err == nil || hits.Load() != 0 {
		t.Fatal("disconnected account still dispatched one-click action")
	}
}

func TestUnsubscribeOneClickHTTPDoesNotLaunchBrowser(t *testing.T) {
	old := openBrowserFn
	defer func() { openBrowserFn = old }()
	opened := false
	openBrowserFn = func(string) error { opened = true; return nil }
	result := unsubscribeCmd(&models.EmailBody{ListUnsubscribe: "<http://example.test/>", ListUnsubscribePost: "List-Unsubscribe=One-Click"})().(UnsubscribeResultMsg)
	if opened || result.Err == nil {
		t.Fatal("one-click without HTTPS opened a browser")
	}
}

func TestUnsubscribeControlledResponses(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/approved":
			w.WriteHeader(204)
		case "/redirect":
			http.Redirect(w, r, "/approved", 307)
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	old := unsubscribe.Default
	unsubscribe.Default = unsubscribe.NewSender(srv.Client().Transport)
	defer func() { unsubscribe.Default = old }()
	for _, path := range []string{"/approved", "/redirect", "/rejected"} {
		msg := unsubscribeCmd(&models.EmailBody{ListUnsubscribe: "<" + srv.URL + path + ">", ListUnsubscribePost: "List-Unsubscribe=One-Click"})().(UnsubscribeResultMsg)
		if (msg.Err == nil) != (path == "/approved") || (msg.Method == "one-click") != (path == "/approved") {
			t.Errorf("wrong outcome for %s", path)
		}
	}
}
