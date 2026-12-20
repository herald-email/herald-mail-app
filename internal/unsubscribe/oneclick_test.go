package unsubscribe

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"sync/atomic"
	"testing"
)

func TestOneClickPolicy(t *testing.T) {
	for _, raw := range []string{"127.0.0.1", "::1", "::ffff:127.0.0.1", "0.0.0.0", "192.168.2.4", "100.64.0.1", "fe80::1", "fd00::123"} {
		if publicIP(netip.MustParseAddr(raw)) {
			t.Error("non-public address allowed", raw)
		}
	}
	if !publicIP(netip.MustParseAddr("1.1.1.1")) {
		t.Error("public address denied")
	}
	var hits atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/ok":
			w.WriteHeader(204)
		case "/redirect":
			http.Redirect(w, r, "/ok", 307)
		default:
			w.WriteHeader(403)
		}
	}))
	defer srv.Close()
	s := NewSender(srv.Client().Transport)
	if s.client.Timeout == 0 {
		t.Fatal("unbounded request")
	}
	for _, to := range []string{srv.URL + "/redirect", srv.URL + "/denied", "http://example.test/", "https://user@example.test/"} {
		if s.Post(t.Context(), to) == nil {
			t.Error("request reported success", to)
		}
	}
	if hits.Load() != 2 {
		t.Fatal("unexpected request count", hits.Load())
	}
	if err := s.Post(t.Context(), srv.URL+"/ok"); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if !errors.Is(s.Post(ctx, srv.URL+"/ok"), context.Canceled) {
		t.Error("cancellation lost")
	}
}
