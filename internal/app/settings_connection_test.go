package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsConnectionDraft(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model, Input string
			Messages     []struct{ Content string }
		}
		if r.Method != "POST" || json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("bad test request")
		}
		switch r.URL.Path {
		case "/chat/chat/completions":
			if r.Header.Get("Authorization") != "Bearer fresh-chat" || body.Model != "chat-new" || len(body.Messages) != 1 || body.Messages[0].Content != "Reply with OK." {
				t.Error("wrong chat request")
			}
			fmt.Fprint(w, `{"choices":[{"message":{"content":"OK"}}]}`)
		case "/vectors/embeddings":
			if r.Header.Get("Authorization") != "Bearer fresh-embed" || body.Model != "embed-new" || body.Input != "Connection test" {
				t.Error("wrong embedding request")
			}
			http.Error(w, "sensitive-response fresh-embed", 401)
		default:
			t.Error("wrong endpoint")
		}
	}))
	defer srv.Close()
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "old-key"
	c.OpenAI.Model = "old-chat"
	c.Semantic.Provider = "openai"
	c.Semantic.Model = "old-embed"
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	for _, tc := range [][2]string{{"Chat model", "chat-new"}, {"Endpoint", srv.URL + "/chat"}, {"API key", "fresh-chat"}, {"Embeddings", "embed-new"}, {"Embed endpoint", srv.URL + "/vectors"}, {"Embed API key", "fresh-embed"}} {
		focusAIValue(t, s, tc[0])
		replaceInlineText(t, s, tc[1])
		batchKey(t, s, tea.KeyEnter)
	}
	focusAIValue(t, s, "Test connection")
	if !strings.Contains(stripANSI(s.renderPanel()), "charges") {
		t.Fatal("no usage notice")
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || s.done || !strings.Contains(stripANSI(s.renderPanel()), "Testing") {
		t.Fatal("expected a test, not a save")
	}
	pumpSettingsCommandForTest(t, s, cmd, 0)
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "ms") || !strings.Contains(v, "Chat") || !strings.Contains(v, "OK") || !strings.Contains(v, "401") || strings.Contains(v, "fresh-") || strings.Contains(v, "sensitive-response") {
		t.Fatal(v)
	}
	if s.done || c.OpenAI.Model != "old-chat" || c.OpenAI.APIKey != "old-key" || c.Semantic.Model != "old-embed" || c.Sharing != (config.Config{}).Sharing || len(s.menu.pending.edits) != 6 {
		t.Fatal("test mutated draft or config")
	}
	saved := providerSave(t, s)
	if saved.OpenAI.Model != "chat-new" || saved.Semantic.Model != "embed-new" {
		t.Fatal("save after test lost edits")
	}
}

func TestSettingsConnectionCancelRetryAndStale(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/chat":
			fmt.Fprint(w, `{"message":{"content":"OK"}}`)
		case "/api/embeddings":
			fmt.Fprint(w, `{"embedding":[1,2,3]}`)
		default:
			t.Error("wrong path")
		}
	}))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "local-chat", "local-embed")
	s := inlineRow(t, c, settingsPanelSectionAI, "Test connection")
	run := func() tea.BatchMsg {
		t.Helper()
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("missing command")
		}
		return cmd().(tea.BatchMsg)
	}
	old := run()
	late := old[0]()
	batchKey(t, s, tea.KeyEnter, tea.KeyEscape)
	if s.menu.checks.running() || !s.menu.details {
		t.Fatal("cancel left the row or kept running")
	}
	retry := run()
	s.Update(late)
	s.Update(old[1]())
	if !s.menu.checks.running() || s.menu.checks[0].cancel == nil {
		t.Fatal("stale results won")
	}
	s.Update(retry[1]())
	if !s.menu.checks.running() || !strings.Contains(stripANSI(s.renderPanel()), "OK · local-embed") {
		t.Fatal("did not show independent result")
	}
	s.Update(retry[0]())
	if !strings.Contains(stripANSI(s.renderPanel()), "Both passed") {
		t.Fatal("missing results")
	}
	focusAIValue(t, s, "Chat model")
	replaceInlineText(t, s, "other-chat")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Test connection")
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "Not tested") || !strings.Contains(v, "OK · local-embed") || strings.Contains(v, "Both passed") {
		t.Fatal(v)
	}
	fresh := run()
	batchKey(t, s, tea.KeyTab)
	s.Update(fresh[0]())
	if s.menu.checks.running() || s.menu.checks[0] != nil {
		t.Fatal("leaving panel did not cancel checks")
	}
}

func TestSettingsConnectionDoesNotForwardSavedKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("request to new host before key replacement")
	}))
	defer srv.Close()
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "private-key"
	c.Semantic.Provider = "openai"
	s := inlineRow(t, c, settingsPanelSectionAI, "Endpoint")
	replaceInlineText(t, s, srv.URL)
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Test connection")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pumpSettingsCommandForTest(t, s, cmd, 0)
	if v := stripANSI(s.renderPanel()); strings.Count(v, "API key required") != 2 || strings.Contains(v, "private-key") {
		t.Fatal(v)
	}
}

func TestSettingsConnectionSingleModelTiming(t *testing.T) {
	var chat, embed int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/chat":
			chat++
			fmt.Fprint(w, `{"message":{"content":"OK"}}`)
		case "/api/embeddings":
			embed++
			fmt.Fprint(w, `{"embedding":[1,2]}`)
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"llama-a"},{"name":"llama-b"},{"name":"team-embed"}]}`)
		default:
			t.Error("unexpected path")
		}
	}))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "llama-a", "team-embed")
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	line := func(label string) string {
		t.Helper()
		for _, v := range strings.Split(stripANSI(s.renderPanel()), "\n") {
			if strings.Contains(v, label) {
				return v
			}
		}
		t.Fatal("missing " + label)
		return ""
	}
	run := func() tea.Cmd {
		t.Helper()
		_, cmd := s.Update(keyRunes("t"))
		if cmd == nil || !strings.Contains(stripANSI(s.renderPanel()), "Testing") {
			t.Fatal("t should start only the selected model test")
		}
		return cmd
	}
	pumpSettingsCommandForTest(t, s, run(), 0)
	if chat != 1 || embed != 0 || !strings.Contains(line("Chat model"), "ms") || strings.Contains(line("Embeddings"), "ms") {
		t.Fatal(stripANSI(s.renderPanel()))
	}
	chatLine := line("Chat model")
	focusAIValue(t, s, "Embeddings")
	pumpSettingsCommandForTest(t, s, run(), 0)
	if chat != 1 || embed != 1 || !strings.Contains(line("Embeddings"), "ms") || !strings.Contains(line("Chat model"), "ms") {
		t.Fatal(stripANSI(s.renderPanel()))
	}
	late := run()()
	batchKey(t, s, tea.KeyEscape)
	s.Update(late)
	focusAIValue(t, s, "Chat model")
	if line("Chat model") != chatLine || strings.Contains(line("Embeddings"), "ms") || s.menu.pending != nil {
		t.Fatal("cancellation changed the other role")
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	pumpSettingsCommandForTest(t, s, cmd, 0)
	if strings.Contains(line("Chat model"), "ms") || !strings.Contains(line("Chat model"), "llama-b") {
		t.Fatal("catalog change left stale timing")
	}
}

func TestSettingsConnectionOverlappingModelChecks(t *testing.T) {
	c := ollamaAppConfig("http://localhost:11434", "some-very-long-chat-model-name", "team-embed")
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")

	for _, label := range []string{"Chat model", "Embeddings"} {
		focusAIValue(t, s, label)
		_, cmd := s.Update(keyRunes("t"))
		if cmd == nil {
			t.Fatal("previous check blocked " + label)
		}
		batchKey(t, s, 't')
	}
	checks := s.menu.checks
	defer checks[0].cancel()
	defer checks[1].cancel()
	s.Update(connectionCheckedMsg{role: 1, token: checks[1].token, elapsed: 1520 * time.Millisecond})
	s.Update(connectionCheckedMsg{role: 0, token: checks[0].token, elapsed: 130 * time.Millisecond})
	v := stripANSI(s.renderPanel())
	for _, txt := range []string{"team-embed  ✓ 1520 ms", "✓ 130 ms", "Both passed", "t test"} {
		if !strings.Contains(v, txt) {
			t.Fatalf("missing %q in %s", txt, v)
		}
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	s.Update(keyRunes("t"))
	if !strings.HasSuffix(s.menu.input.Value(), "t") || s.menu.checks.running() {
		t.Fatal("editor intercepted t")
	}
}

func TestSettingsConnectionCompareTimingAfterFailure(t *testing.T) {
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "fake"
	c.OpenAI.Model = "team-chat"
	c.Semantic.Provider = "ollama"
	s := inlineRow(t, c, settingsPanelSectionAI, "Embeddings")
	replaceInlineText(t, s, "team-embed")
	batchKey(t, s, tea.KeyEnter)
	targets := s.connectionTargets()
	s.menu.checks = connectionChecks{
		{target: targets[0], elapsed: 152 * time.Millisecond},
		{target: targets[1], err: fmt.Errorf("Check model or endpoint (404)"), elapsed: 1511 * time.Millisecond},
	}
	v := stripANSI(s.renderPanel())
	for _, want := range []string{"team-chat  ✓ 152 ms", "team-embed  ✗ 1511 ms", "404", "cached embeddings", "charges"} {
		if !strings.Contains(v, want) {
			t.Errorf("80×24 missing %s", want)
		}
	}
}
