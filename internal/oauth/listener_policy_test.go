package oauth

import (
	"context"
	"net"
	"net/url"
	"testing"
	"time"
)

func TestCallbackShutdownWithIncompleteHeaders(t *testing.T) {
	t.Setenv("HERALD_GOOGLE_CLIENT_ID", "synthetic")
	t.Setenv("HERALD_GOOGLE_CLIENT_SECRET", "synthetic")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	target, result, err := StartFlow(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(target)
	callback, _ := url.Parse(u.Query().Get("redirect_uri"))
	conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", callback.Port()))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /callback HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case r := <-result:
		if r.Err == nil {
			t.Fatal("cancellation lost")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("callback shutdown stalled")
	}
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("unexpected data")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("connection remains open")
	}
}

func TestCallbackIncompleteHeadersExpireWithoutEndingSignIn(t *testing.T) {
	t.Setenv("HERALD_GOOGLE_CLIENT_ID", "synthetic")
	t.Setenv("HERALD_GOOGLE_CLIENT_SECRET", "synthetic")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	target, result, err := StartFlow(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(target)
	callback, _ := url.Parse(u.Query().Get("redirect_uri"))
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", callback.Port()), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /callback HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("partial request served")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("header read did not expire")
	}
	select {
	case <-result:
		t.Fatal("slow connection ended sign-in")
	default:
	}
	cancel()
	select {
	case <-result:
	case <-time.After(2 * time.Second):
		t.Fatal("listener not cancelled")
	}
}
