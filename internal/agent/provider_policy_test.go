package agent

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestBuildModelRejectsUnsafeDestinationsAndAmbientSecrets(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "private-key-canary")
	t.Setenv("ANTHROPIC_API_KEY", "private-key-canary")
	for _, provider := range []string{ProviderOllama, ProviderOpenAI, ProviderAnthropic, ProviderKimi, ProviderFireworks} {
		if _, err := BuildModel(ProviderConfig{Provider: provider, BaseURL: "http://example.test", APIKey: "explicit"}); err == nil {
			t.Errorf("%s accepts unsafe destination", provider)
		}
		if provider != ProviderOllama {
			if _, err := BuildModel(ProviderConfig{Provider: provider, BaseURL: "https://example.test"}); err == nil {
				t.Errorf("%s accepts ambient credentials", provider)
			}
		}
	}
}

func TestAgentDoesNotFollowProviderRedirectOrExposePayload(t *testing.T) {
	var hits atomic.Int32
	dest := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hits.Add(1) }))
	defer dest.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", dest.URL)
		http.Error(w, "payload-canary", 307)
	}))
	defer srv.Close()
	for _, provider := range []string{ProviderOllama, ProviderOpenAI, ProviderAnthropic, ProviderKimi, ProviderFireworks} {
		m, err := BuildModel(ProviderConfig{Provider: provider, BaseURL: srv.URL, APIKey: "explicit"})
		if err != nil {
			t.Fatal(err)
		}
		_, err = NewGollemRunner(m).Run(t.Context(), ChatInput{UserMessage: "hello"})
		if err == nil || strings.Contains(err.Error(), "payload-canary") {
			t.Errorf("%s failed to sanitize provider error", provider)
		}
	}
	if hits.Load() != 0 {
		t.Errorf("agent followed %d redirects", hits.Load())
	}
}
