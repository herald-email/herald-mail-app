package aicheck

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestListModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("expected GET")
		}
		switch r.URL.Path {
		case "/ollama/api/tags":
			if r.Header.Get("Authorization") != "" || r.Header.Get("x-api-key") != "" {
				t.Error("Ollama leaked a credential")
			}
			fmt.Fprint(w, `{"models":[{"name":"llama3:latest"},{"model":"nomic-embed-text"},{"name":"opaque","capabilities":["embedding"]},{"name":"llama3:latest"},{"name":"bad\u001B[0m"}]}`)
		case "/claude/v1/models":
			if r.Header.Get("x-api-key") != "secret" || r.Header.Get("anthropic-version") != "2023-06-01" || r.Header.Get("Authorization") != "" {
				t.Error("incorrect Claude headers")
			}
			if r.URL.Query().Get("after_id") == "claude-z" {
				fmt.Fprint(w, `{"data":[{"id":"claude-a","capabilities":{"vision":{"supported":true}}}]}`)
			} else {
				fmt.Fprint(w, `{"data":[{"id":"claude-z"}],"has_more":true,"last_id":"claude-z"}`)
			}
		case "/openai/v1/models":
			if r.Header.Get("Authorization") != "Bearer secret" || r.Header.Get("x-api-key") != "" {
				t.Error("incorrect OpenAI headers")
			}
			fmt.Fprint(w, `{"data":[{"id":"gpt-4"},{"id":"custom"},{"id":"text-embedding-3-large"},{"id":"whisper-1"},{"id":"secret"}]}`)
		default:
			t.Error("unknown endpoint")
		}
	}))
	defer srv.Close()
	for _, tc := range []struct {
		provider, path string
		chat, embed    []string
	}{
		{"ollama", "/ollama/", []string{"llama3:latest"}, []string{"nomic-embed-text", "opaque"}},
		{"claude", "/claude/v1", []string{"claude-a", "claude-z"}, nil},
		{"openai", "/openai/v1/", []string{"custom", "gpt-4"}, []string{"custom", "text-embedding-3-large"}},
	} {
		src := ModelSource{tc.provider, srv.URL + tc.path, "secret"}
		got, err := src.ListModels(t.Context())
		if err != nil || !slices.Equal(got.Chat, tc.chat) || !slices.Equal(got.Embeddings, tc.embed) {
			t.Errorf("%s got %v, %v", tc.provider, got, err)
		}
	}
}

func TestCatalogFailuresArePrivate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/redirect/models":
			http.Redirect(w, r, "/leak", 302)
		case "/leak":
			t.Error("followed redirect")
		case "/malformed/models":
			fmt.Fprint(w, "secret")
		default:
			http.Error(w, "secret", 403)
		}
	}))
	defer srv.Close()
	for _, path := range []string{"redirect", "malformed", "secret"} {
		_, err := (ModelSource{"claude", srv.URL + "/" + path, "secret"}).ListModels(t.Context())
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Error("expected sanitized error")
		}
	}
}
