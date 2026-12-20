package calendar

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCalDAVRedirectOrigin(t *testing.T) {
	for _, tc := range []struct {
		to string
		ok bool
	}{
		{"/home/", true}, {"https://caldav.icloud.com:443/home/", true}, {"https://p123-caldav.icloud.com/", true},
		{"http://caldav.icloud.com/", false}, {"https://caldav.icloud.com:9443/", false}, {"https://other.icloud.com/", false}, {"https://x@caldav.icloud.com/", false}, {"https://unrelated.example.test/", false},
	} {
		req, _ := http.NewRequest("REPORT", "https://caldav.icloud.com/", nil)
		req.SetBasicAuth("synthetic", "synthetic")
		next, err := redirectedCalDAVRequest(req, tc.to)
		if (err == nil) != tc.ok {
			t.Errorf("allowed(%s)=%v", tc.to, err == nil)
		}
		if tc.ok && err == nil && next.Header.Get("Authorization") == "" {
			t.Error("lost trusted authentication")
		}
	}
}
func TestCalDAVDiscoveryRequiresApprovedOrigin(t *testing.T) {
	s := &CalDAVSource{baseURL: "https://calendar.example.test/", username: "synthetic"}
	for _, to := range []string{"http://calendar.example.test/", "https://other.example.test/", "https://calendar.example.test:8443/"} {
		if _, err := s.newRequest(context.Background(), "PROPFIND", to, nil); err == nil {
			t.Errorf("accepted %s", to)
		}
	}
}

func TestCalDAVRedirectLoopHasLimit(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Location", "/again"); w.WriteHeader(307) }))
	defer srv.Close()
	s := &CalDAVSource{client: srv.Client(), baseURL: srv.URL}
	req, _ := http.NewRequestWithContext(t.Context(), "PROPFIND", srv.URL, nil)
	if _, _, err := s.doDAVXMLRequest(req); err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("redirect limit: %v", err)
	}
}
