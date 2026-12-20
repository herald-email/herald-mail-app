package app

import (
	"net"
	"testing"
	"time"
)

func TestImagePreviewListenerLimits(t *testing.T) {
	s := newImagePreviewServer()
	if err := s.ensureStartedLocked(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if s.server.ReadHeaderTimeout <= 0 || s.server.IdleTimeout <= 0 {
		t.Error("unbounded preview listener")
	}
	conn, err := net.Dial("tcp", s.listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_, _ = conn.Write([]byte("GET /image/ HTTP/1.1\r\nHost: localhost\r\n"))
	time.Sleep(20 * time.Millisecond)
	s.Close()
	conn.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("unexpected data")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("connection remains open")
	}
}

func TestImagePreviewIncompleteHeadersExpire(t *testing.T) {
	s := newImagePreviewServer()
	if err := s.ensureStartedLocked(); err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	conn, err := net.DialTimeout("tcp", s.listener.Addr().String(), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	if _, err := conn.Write([]byte("GET /image/ HTTP/1.1\r\nHost: localhost\r\n")); err != nil {
		t.Fatal(err)
	}
	conn.SetReadDeadline(time.Now().Add(8 * time.Second))
	if _, err := conn.Read(make([]byte, 1)); err == nil {
		t.Fatal("partial request served")
	} else if e, ok := err.(net.Error); ok && e.Timeout() {
		t.Fatal("header read did not expire")
	}
}
