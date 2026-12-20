package aipolicy

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoopbackAndTLSRecipientPolicy(t *testing.T) {
	for _, url := range []string{Ollama, "http://127.0.0.1:11434", "http://127.0.0.2/v1/", "http://[::1]:11434", "https://custom.example.test/llm/v1", OpenAI, Anthropic, Kimi, Fireworks} {
		if err := Validate(url); err != nil {
			t.Errorf("rejected %s: %v", url, err)
		}
	}
	for _, url := range []string{"http://localhost.dev", "http://10.0.0.1", "https://user@host.test", "http://[::1%25eth0]", "https://example.test:0", "https://example.test/v1/%2e%2e", "https://example.test//v1", "https://example.test/?", "https://example.test/#"} {
		if err := Validate(url); err == nil {
			t.Errorf("accepted %s", url)
		}
	}
}

func TestClientPinsRequestHostAndPath(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1) }))
	defer s.Close()
	client := NewClient(s.URL+"/allowed", time.Second, nil)
	defer client.CloseIdleConnections()
	for _, u := range []string{s.URL + "/allowed-other/chat", s.URL + "/allowed/../other", s.URL + "/allowed/chat?secret=test"} {
		if resp, err := client.Get(u); err == nil {
			resp.Body.Close()
			t.Error("accepted changed path")
		}
	}
	req, _ := http.NewRequest("GET", s.URL+"/allowed/chat", nil)
	req.Host = "other.example.test"
	if resp, err := client.Do(req); err == nil {
		resp.Body.Close()
		t.Error("accepted host change")
	}
	if calls.Load() != 0 {
		t.Error("invalid request sent")
	}
	resp, err := client.Get(s.URL + "/allowed/chat")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if calls.Load() != 1 {
		t.Error("valid request was not sent")
	}
}
