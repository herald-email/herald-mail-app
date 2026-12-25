package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/aicheck"
)

func TestProbeModel(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/chat":
			fmt.Fprint(w, `{"message":{"content":"OK"}}`)
		case "/api/embeddings":
			http.NotFound(w, r)
		case "/api/embed":
			fmt.Fprint(w, `{"embeddings":[[0.1,0.4]]}`)
		case "/v1/embeddings":
			fmt.Fprint(w, `{"data":[{"embedding":[0.2,0.5]}]}`)
		case "/v1/messages":
			if r.Header.Get("x-api-key") != "example-key" {
				t.Error("wrong Claude key")
			}
			fmt.Fprint(w, `{"content":[{"type":"text","text":"OK"}]}`)
		case "/v1/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":" "}}]}`)
		case "/bad/embeddings":
			fmt.Fprint(w, `{"data":[{"embedding":[]}]}`)
		case "/redirect/chat/completions":
			http.Redirect(w, r, "/leak", 307)
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct {
		provider, path string
		embed          bool
		failure        string
	}{
		{"ollama", "", false, ""}, {"ollama", "", true, ""}, {"claude", "/v1", false, ""}, {"openai", "/v1", true, ""},
		{"openai", "/v1", false, "empty"}, {"openai", "/bad", true, "empty"}, {"openai", "/redirect", false, "307"},
	} {
		elapsed, err := ProbeModel(t.Context(), aicheck.ModelSource{Provider: tc.provider, Endpoint: srv.URL + tc.path, APIKey: "example-key"}, "test", tc.embed)
		if elapsed <= 0 {
			t.Error("missing request duration")
		}
		if tc.failure == "" && err != nil || tc.failure != "" && (err == nil || !strings.Contains(err.Error(), tc.failure)) {
			t.Errorf("%v got %v", tc, err)
		}
	}
}

func TestProbeModelCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cancel()
	}))
	defer srv.Close()
	if _, err := ProbeModel(ctx, aicheck.ModelSource{Provider: "ollama", Endpoint: srv.URL}, "test", false); err != context.Canceled {
		t.Fatalf("got %v", err)
	}
}

func TestProbeModelNoRequestHasNoDuration(t *testing.T) {
	elapsed, err := ProbeModel(t.Context(), aicheck.ModelSource{Provider: "openai"}, "example", false)
	if err == nil || elapsed != 0 {
		t.Fatal("invalid settings should have no timing")
	}
}
