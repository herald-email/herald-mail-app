package calendar

import (
	"context"
	"io"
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
		{"https://caldav.icloud.com:/", false}, {"https://p-caldav.icloud.com/", false},
		{"https://p12a-caldav.icloud.com/", false}, {"https://p123-caldav.icloud.com:8443/", false},
		{"http://caldav.icloud.com/", false}, {"https://caldav.icloud.com:9443/", false}, {"https://other.icloud.com/", false}, {"https://x@caldav.icloud.com/", false}, {"https://unrelated.example.test/", false},
	} {
		req, _ := http.NewRequest("REPORT", "https://caldav.icloud.com/", nil)
		req.SetBasicAuth("synthetic", "synthetic")
		next, err := redirectedCalDAVRequest(req.URL, req, tc.to)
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

func TestCalDAVXMLChecksConfiguredOriginBeforeTransport(t *testing.T) {
	s := &CalDAVSource{baseURL: "https://calendar.example.test/", username: "synthetic"}
	s.client = &http.Client{Transport: roundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Fatal("request outside the configured origin reached transport")
		return nil, nil
	})}
	req, err := s.newRequest(t.Context(), "PROPFIND", s.baseURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Host = "other.example.test"
	req.Host = req.URL.Host
	if _, _, err := s.doDAVXMLRequest(req); err == nil {
		t.Fatal("approved a request for a different origin")
	}
}

func TestCalDAVRedirectReplayOnlyForApprovedDestinations(t *testing.T) {
	const report = "<d:sync-collection/>"
	s := &CalDAVSource{baseURL: "https://caldav.icloud.com/", username: "synthetic"}
	req, err := s.newRequest(t.Context(), "REPORT", s.baseURL, strings.NewReader(report))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Depth", "1")
	req.Header.Set("Cookie", "fixture=private")
	req.Header.Set("X-Private", "fixture")
	locations := []string{
		"https://p123-caldav.icloud.com/home/",
		"./work/",
		"https://p123-caldav.icloud.com:8443/",
	}
	calls := 0
	s.client = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if calls >= len(locations) {
			t.Fatal("unapproved redirect reached transport")
		}
		if r.Host != r.URL.Host || r.Method != "REPORT" || r.Header.Get("Depth") != "1" ||
			r.Header.Get("Authorization") == "" || r.Header.Get("Content-Type") != "application/xml; charset=utf-8" {
			t.Fatalf("request %d lost CalDAV metadata", calls)
		}
		if calls > 0 && (r.Header.Get("Cookie") != "" || r.Header.Get("X-Private") != "") {
			t.Error("forwarded headers unrelated to CalDAV")
		}
		if calls == 2 && r.URL.String() != "https://p123-caldav.icloud.com/home/work/" {
			t.Errorf("relative redirect did not resolve against the current destination")
		}
		body, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || string(body) != report || r.ContentLength != int64(len(report)) {
			t.Fatalf("request %d failed to replay XML: %v", calls, err)
		}
		location := locations[calls]
		calls++
		return &http.Response{
			StatusCode: http.StatusTemporaryRedirect,
			Header:     http.Header{"Location": {location}},
			Body:       http.NoBody,
		}, nil
	})}
	if _, _, err := s.doDAVXMLRequest(req); err == nil || calls != len(locations) {
		t.Fatalf("expected rejection after %d approved requests, got %d, err=%v", len(locations), calls, err)
	}
}

func TestCalDAVRedirectRequiresReplayableBody(t *testing.T) {
	req, err := http.NewRequestWithContext(t.Context(), "REPORT", "https://calendar.example.test/", io.NopCloser(strings.NewReader("<report/>")))
	if err != nil {
		t.Fatal(err)
	}
	defer req.Body.Close()
	if _, err := redirectedCalDAVRequest(req.URL, req, "./next/"); err == nil {
		t.Fatal("accepted redirect that would silently discard the request body")
	}
}

func TestCalDAVRedirectLocalAndCustomOrigins(t *testing.T) {
	for _, tc := range []struct {
		base, location string
		want           bool
	}{
		{"http://127.0.0.1:7777/", "/home/", true},
		{"http://[::1]:7777/", "/home/", true},
		{"http://localhost:7777/", "http://127.0.0.1:7777/", false},
		{"http://localhost:7777/", "http://localhost:8888/", false},
		{"https://calendar.example.test:8443/", "https://calendar.example.test:8443/new", true},
		{"https://calendar.example.test:8443/", "https://calendar.example.test/new", false},
		{"https://calendar.example.test/", "https://p123-caldav.icloud.com/", false},
	} {
		req, err := http.NewRequestWithContext(t.Context(), "PROPFIND", tc.base, nil)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := redirectedCalDAVRequest(req.URL, req, tc.location); (err == nil) != tc.want {
			t.Errorf("redirect %s to %s: want allowed=%t, got err=%v", tc.base, tc.location, tc.want, err)
		}
	}
}
