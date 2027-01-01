package aipolicy

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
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

func TestCatalogClientAllowsOnlyModelPagination(t *testing.T) {
	var calls atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	defer s.Close()
	client := NewCatalogClient(s.URL+"/v1", time.Second)
	defer client.CloseIdleConnections()
	for _, request := range []struct{ method, path string }{
		{"GET", "/v1/models?after_id=model-1"},
		{"GET", "/v1/models?after=model-2"},
	} {
		req, _ := http.NewRequest(request.method, s.URL+request.path, nil)
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	for _, request := range []struct{ method, path string }{
		{"POST", "/v1/models?after=model"},
		{"GET", "/v1/chat?after=model"},
		{"GET", "/v1/models?secret=token"},
		{"GET", "/v1/models?after=model&after=other"},
		{"GET", "/outside/models?after=model"},
	} {
		req, _ := http.NewRequest(request.method, s.URL+request.path, nil)
		if resp, err := client.Do(req); err == nil {
			resp.Body.Close()
			t.Fatalf("unexpected catalog query sent: %s", request.path)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("unexpected number of catalog requests: %d", calls.Load())
	}
}

func TestClientForcesStoreFalseOnCompletionsAndResponses(t *testing.T) {
	var bodies []map[string]any
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var payload map[string]any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Errorf("decode rewritten body: %v", err)
		}
		bodies = append(bodies, payload)
		w.WriteHeader(http.StatusOK)
	}))
	defer s.Close()
	client := NewClient(s.URL+"/v1", time.Second, nil)
	defer client.CloseIdleConnections()
	for _, path := range []string{"/v1/chat/completions", "/v1/responses"} {
		req, err := http.NewRequest(http.MethodPost, s.URL+path, strings.NewReader(`{"model":"synthetic","store":true}`))
		if err != nil {
			t.Fatal(err)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
	}
	embed, err := http.NewRequest(http.MethodPost, s.URL+"/v1/embeddings", strings.NewReader(`{"model":"synthetic","input":"hello"}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := client.Do(embed)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if len(bodies) != 3 {
		t.Fatalf("got %d requests", len(bodies))
	}
	for i, payload := range bodies[:2] {
		if payload["store"] != false {
			t.Errorf("request %d store = %#v, want false", i, payload["store"])
		}
	}
	if _, ok := bodies[2]["store"]; ok {
		t.Fatal("embeddings request gained a store field")
	}
}
