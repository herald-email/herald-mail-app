package app

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func TestSettingsSignaturePreview(t *testing.T) {
	c := &config.Config{}
	c.Compose.Signature.Text = "-- \nRowan\nExample team"
	c.Sources = []config.SourceConfig{{ID: "work"}, {Kind: "calendar"}}
	s := NewSettings(SettingsModePanel, c)
	s.setSize(80, 24)
	s.menu.selectCategory(settingsPanelSectionSign)
	v := stripANSI(s.renderPanel())
	if !strings.Contains(v, "Rowan") || !strings.Contains(v, "Example team") {
		t.Errorf("missing saved signature in panel:\n%s", v)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "Rowan") || !strings.Contains(v, "Example team") {
		t.Errorf("incorrect editor value:\n%s", v)
	}
	c.Sources[0].Compose.Signature.Text = "Other signature"
	s = NewSettings(SettingsModePanel, c)
	s.setSize(80, 24)
	s.menu.selectCategory(settingsPanelSectionSign)
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "Other signature") || !strings.Contains(v, "work") {
		t.Error("missing account override")
	}
}

func TestSettingsModelListBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected method")
		}
		switch r.URL.Path {
		case "/chat/models":
			if r.Header.Get("Authorization") != "Bearer chat-key" {
				t.Error("chat auth")
			}
			fmt.Fprint(w, `{"data":[{"id":"next"},{"id":"current"},{"id":"embedding-only"}]}`)
		case "/embed/models":
			if r.Header.Get("Authorization") != "Bearer embed-key" {
				t.Error("embed auth")
			}
			fmt.Fprint(w, `{"data":[{"id":"embed-a"},{"id":"embed-b"},{"id":"gpt-4"}]}`)
		default:
			t.Error("wrong path")
		}
	}))
	defer srv.Close()
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.BaseURL = srv.URL + "/chat"
	c.OpenAI.APIKey = "chat-key"
	c.OpenAI.Model = "current"
	c.Semantic.Provider = "openai"
	c.Semantic.Model = "embed-a"
	c.Semantic.OpenAIBaseURL = srv.URL + "/embed"
	c.Semantic.OpenAIAPIKey = "embed-key"
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	for _, tc := range []struct{ label, kind, want string }{{"Chat model", "chat", "next"}, {"Embeddings", "embeddings", "embed-b"}} {
		focusAIValue(t, s, tc.label)
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
		if cmd == nil || s.menu.input != nil {
			t.Fatal("arrow should fetch models without entering text mode")
		}
		s.Update(cmd())
		if d := s.menu.changeFor(tc.kind); d == nil || d.choice != tc.want {
			t.Fatalf("wrong selection %s: %s", tc.label, stripANSI(s.renderPanel()))
		}
		batchKey(t, s, tea.KeyLeft)
		if s.menu.changeFor(tc.kind) != nil {
			t.Fatal("left did not restore original")
		}
		batchKey(t, s, tea.KeyRight)
	}
	saved := providerSave(t, s)
	if saved.OpenAI.Model != "next" || saved.Semantic.Model != "embed-b" || c.OpenAI.Model != "current" || c.Semantic.Model != "embed-a" {
		t.Fatal("incorrect batch save")
	}
}

func TestSettingsModelLookupCancellationAndStagedConnection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fresh-key" {
			t.Error("wrong credential sent to new host")
		}
		fmt.Fprint(w, `{"data":[{"id":"new-chat"}]}`)
	}))
	defer srv.Close()
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "original-key"
	c.OpenAI.Model = "saved"
	c.Semantic.Provider = "openai"
	s := inlineRow(t, c, settingsPanelSectionAI, "Endpoint")
	replaceInlineText(t, s, srv.URL)
	batchKey(t, s, tea.KeyEnter)
	for _, name := range []string{"Chat model", "Embeddings"} {
		focusAIValue(t, s, name)
		batchKey(t, s, tea.KeyLeft)
		if !strings.Contains(s.panelStatus, "API key") {
			t.Fatal("missing key warning")
		}
	}
	focusAIValue(t, s, "API key")
	replaceInlineText(t, s, "fresh-key")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if cmd == nil {
		t.Fatal("no lookup")
	}
	late := cmd()
	batchKey(t, s, tea.KeyEscape)
	_, cmd = s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if cmd == nil {
		t.Fatal("no second lookup")
	}
	s.Update(late)
	if s.menu.changeFor("chat") != nil {
		t.Fatal("stale response changed draft")
	}
	s.Update(cmd())
	if d := s.menu.changeFor("chat"); d == nil || d.choice != "new-chat" {
		t.Fatal("new selection missing")
	}
	if strings.Contains(stripANSI(s.renderPanel()), "fresh-key") {
		t.Fatal("key exposed")
	}
}

func TestSettingsSignatureOverrideScope(t *testing.T) {
	c := &config.Config{}
	c.Compose.Signature.Text = "Default"
	c.Sources = []config.SourceConfig{{Kind: "calendar"}, {ID: "work-mail"}, {ID: "personal-mail"}}
	c.Sources[1].Compose.Signature.Text = "Work"
	s := inlineRow(t, c, settingsPanelSectionSign, "work-mail")
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.signatureText != "Work" {
		t.Fatal("wrong scope")
	}
	s.signatureText = "Updated"
	saved := s.buildConfig()
	if c.Sources[1].Compose.Signature.Text != "Work" || saved.Compose.Signature.Text != "Default" || saved.Sources[1].Compose.Signature.Text != "Updated" {
		t.Fatal("wrong signature saved")
	}
	m, _ := newComposeAccountTestModel("work-mail")
	m.cfg = saved
	if m.configuredSignature() != "Updated" {
		t.Fatal("stale signature after save")
	}
	s.signatureText = ""
	m.cfg = s.buildConfig()
	if m.configuredSignature() != "Default" {
		t.Fatal("cleared override did not inherit default")
	}
}

func TestSettingsModelLookupRequiresKeyForNewDestination(t *testing.T) {
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "saved-key"
	s := inlineRow(t, c, settingsPanelSectionAI, "API key")
	replaceInlineText(t, s, "draft-key")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Endpoint")
	replaceInlineText(t, s, "https://new.example.test/v1")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Chat model")
	if _, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyRight}); cmd != nil {
		t.Fatal("would send a draft key to a different host")
	}
}

func TestSettingsModelLookupFailureKeepsManualEditing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Error(w, "sensitive-response", 403) }))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "local", "embed")
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	if cmd == nil {
		t.Fatal("no request")
	}
	s.Update(cmd())
	if !strings.Contains(s.panelStatus, "manually") || strings.Contains(s.panelStatus, "sensitive-response") || s.menu.pending != nil {
		t.Fatal("failure did not preserve draft or show safe fallback")
	}
	replaceInlineText(t, s, "manual")
	batchKey(t, s, tea.KeyEnter)
	if d := s.menu.changeFor("chat"); d == nil || d.choice != "manual" {
		t.Fatal("manual entry failed")
	}
}

func TestSettingsModelPicker(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"data":[{"id":"gpt-one"},{"id":"gpt-two"},{"id":"gpt-three"},{"id":"embed-a"},{"id":"embed-b"},{"id":"whisper-1"}]}`)
	}))
	defer srv.Close()
	c := &config.Config{}
	c.AI.Provider = "openai"
	c.OpenAI.APIKey = "fake-key"
	c.OpenAI.BaseURL = srv.URL
	c.OpenAI.Model = "gpt-one"
	c.Semantic.Provider = "openai"
	c.Semantic.Model = "embed-a"
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || !strings.Contains(stripANSI(s.renderPanel()), "Search models") {
		t.Fatal("Enter should open the search field while loading")
	}
	s.Update(tea.PasteMsg{Content: "GPT-"})
	s.Update(cmd())
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "gpt-three") || strings.Contains(v, "whisper-1") {
		t.Fatal(v)
	}
	batchKey(t, s, tea.KeyDown, tea.KeyEnter)
	if d := s.menu.changeFor("chat"); d == nil || d.choice != "gpt-three" {
		t.Fatal("keyboard choice did not stage")
	}
	batchKey(t, s, tea.KeyEnter)
	if !strings.Contains(stripANSI(s.renderPanel()), "whisper-1") {
		t.Fatal("missing provider ID outside inferred role")
	}
	s.Update(keyRunes("r"))
	s.Update(tea.PasteMsg{Content: "xyz"})
	if !strings.Contains(stripANSI(s.renderPanel()), "No matches") {
		t.Fatal("menu shortcuts intercepted search")
	}
	batchKey(t, s, tea.KeyEnter, tea.KeyEscape)
	focusAIValue(t, s, "Embeddings")
	batchKey(t, s, tea.KeyEnter)
	s.Update(tea.PasteMsg{Content: "EMBED-B"})
	batchKey(t, s, tea.KeyEnter)
	saved := providerSave(t, s)
	if saved.OpenAI.Model != "gpt-three" || saved.Semantic.Model != "embed-b" || c.OpenAI.Model != "gpt-one" {
		t.Fatal("wrong batch")
	}
}

func TestSettingsModelPickerKeepsSearchInPlace(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"models":[{"name":"embed-1"},{"name":"embed-2"},{"name":"embed-3"},{"name":"embed-4"},{"name":"embed-5"},{"name":"embed-6"}]}`)
	}))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "local", "embed-1")
	s := inlineRow(t, c, settingsPanelSectionAI, "Embeddings")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if cmd == nil {
		t.Fatal("no lookup")
	}
	batchKey(t, s, tea.KeyEnter)
	loading := stripANSI(s.renderPanel())
	s.Update(cmd())
	searchLine := func() int {
		for i, line := range strings.Split(stripANSI(s.renderPanel()), "\n") {
			if strings.Contains(line, "/ ") {
				return i
			}
		}
		t.Fatal("missing search")
		return -1
	}
	before := searchLine()
	s.Update(tea.PasteMsg{Content: "custom-id"})
	if searchLine() != before {
		t.Error("filtering moved the search field")
	}
	if !strings.Contains(loading, "Loading models") {
		t.Error("lost lookup state on Enter")
	}
	s.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if s.menu.input == nil || s.menu.input.Value() != "custom-id" {
		t.Fatal("manual input lost query")
	}
	batchKey(t, s, tea.KeyEscape)
	if s.menu.pending != nil {
		t.Fatal("switching to search should not stage a model")
	}
}

func TestSettingsModelPickerCancelAndRetry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private response", 403)
	}))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "local", "embed")
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("missing lookup")
	}
	batchKey(t, s, tea.KeyEscape)
	s.Update(cmd())
	if s.menu.picker != nil || s.menu.lookup != nil || s.menu.pending != nil || s.panelStatus != "" {
		t.Fatal("cancelled response changed menu")
	}
	_, cmd = s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("missing retry")
	}
	s.Update(cmd())
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "denied") || strings.Contains(v, "private response") {
		t.Fatal("unsafe or absent error")
	}
	s.Update(tea.KeyPressMsg{Code: 'e', Mod: tea.ModCtrl})
	if s.menu.input == nil || s.menu.input.Value() != "local" {
		t.Fatal("manual fallback failed")
	}
}

func TestSettingsModelPickerCompare(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"current"},{"name":"team-a"},{"name":"team-b"}]}`)
		case "/api/chat":
			fmt.Fprint(w, `{"message":{"content":"OK"}}`)
		case "/api/embeddings":
			fmt.Fprint(w, `{"embedding":[1,2]}`)
		default:
			t.Error("unexpected service")
		}
	}))
	defer srv.Close()
	c := ollamaAppConfig(srv.URL, "current", "current")
	s := inlineRow(t, c, settingsPanelSectionAI, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pumpSettingsCommandForTest(t, s, cmd, 0)
	s.Update(keyRunes("t"))
	s.Update(tea.PasteMsg{Content: "eam"})
	probe := func() tea.Cmd {
		t.Helper()
		_, cmd := s.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
		if cmd == nil || s.menu.picker == nil || s.menu.picker.search.Value() != "team" {
			t.Fatal("Ctrl+T should test without editing search or selecting")
		}
		return cmd
	}
	a := probe()
	batchKey(t, s, tea.KeyDown)
	b := probe()
	if s.menu.pending != nil || s.menu.picker.cursor != 1 || !strings.Contains(stripANSI(s.renderPanel()), "Testing") {
		t.Fatal("lost comparison state")
	}
	s.Update(tea.PasteMsg{Content: "-b"})
	s.Update(b())
	s.Update(a())
	if v := stripANSI(s.renderPanel()); strings.Count(v, " ms") != 1 || !strings.Contains(v, "› team-b") {
		t.Fatal(v)
	}
	batchKey(t, s, tea.KeyBackspace, tea.KeyBackspace, tea.KeyDown)
	v := stripANSI(s.renderPanel())
	if strings.Count(v, " ms") != 2 || !strings.Contains(v, "› team-b") || s.menu.pending != nil || !strings.Contains(v, "ctrl+t test") {
		t.Fatal(v)
	}
	batchKey(t, s, tea.KeyEscape)
	if s.menu.pending != nil || c.Ollama.Model != "current" {
		t.Fatal("testing staged a model")
	}
	batchKey(t, s, tea.KeyEnter)
	if strings.Count(stripANSI(s.renderPanel()), " ms") != 2 {
		t.Fatal("lost results on reopen")
	}
	s.Update(tea.PasteMsg{Content: "team-b"})
	batchKey(t, s, tea.KeyEnter)
	if d := s.menu.changeFor("chat"); d == nil || d.choice != "team-b" || !strings.Contains(stripANSI(s.renderPanel()), " ms") {
		t.Fatal("did not keep selected timing")
	}
	focusAIValue(t, s, "Embeddings")
	batchKey(t, s, tea.KeyEnter)
	s.Update(tea.PasteMsg{Content: "team"})
	if s.menu.pickerCheck("team-a") != nil || s.menu.pickerCheck("team-b") != nil {
		t.Fatal("chat timings appeared in the embedding list")
	}
	pumpSettingsCommandForTest(t, s, probe(), 0)
	batchKey(t, s, tea.KeyEnter)
	saved := providerSave(t, s)
	if saved.Ollama.Model != "team-b" || saved.Semantic.Model != "team-a" {
		t.Fatal("incorrect draft selection")
	}
}

func TestSettingsModelPickerComparisonLifetime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags", "/second/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"option"}]}`)
		case "/api/chat":
			fmt.Fprint(w, `{"message":{"content":"OK"}}`)
		default:
			t.Errorf("unexpected request to %q", r.URL.Path)
		}
	}))
	defer srv.Close()
	s := inlineRow(t, ollamaAppConfig(srv.URL, "current", "embed"), settingsPanelSectionAI, "Chat model")
	open := func() {
		t.Helper()
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		pumpSettingsCommandForTest(t, s, cmd, 0)
		if s.menu.picker == nil || len(s.menu.picker.matches) != 1 {
			t.Fatal(stripANSI(s.renderPanel()))
		}
	}
	probe := tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl}
	open()
	s.Update(tea.PasteMsg{Content: "no-match"})
	if _, cmd := s.Update(probe); cmd != nil {
		t.Fatal("probe with no matches")
	}
	batchKey(t, s, tea.KeyEscape)
	open()
	_, cmd := s.Update(probe)
	if cmd == nil {
		t.Fatal("expected candidate test")
	}
	if _, duplicate := s.Update(probe); duplicate != nil {
		t.Fatal("issued duplicate request")
	}
	late := cmd()
	batchKey(t, s, tea.KeyEscape)
	open()
	_, cmd = s.Update(probe)
	if cmd == nil {
		t.Fatal("expected new test after cancel")
	}
	s.Update(late)
	if c := s.menu.pickerCheck("option"); c == nil || c.cancel == nil {
		t.Fatal("late reply replaced new request")
	}
	batchKey(t, s, tea.KeyEnter)
	s.Update(cmd())
	if s.menu.picker != nil || !strings.Contains(stripANSI(s.renderPanel()), " ms") {
		t.Fatal("selecting during probe lost its result")
	}
	focusAIValue(t, s, "Endpoint")
	replaceInlineText(t, s, srv.URL+"/second")
	batchKey(t, s, tea.KeyEnter)
	focusAIValue(t, s, "Chat model")
	open()
	if s.menu.pickerCheck("option") != nil {
		t.Fatal("timing leaked into another endpoint")
	}
}

func TestSettingsModelPickerBatchRank(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/tags" {
			t.Error("unexpected request")
		}
		fmt.Fprint(w, `{"models":[{"name":"current"},{"name":"team-a"},{"name":"team-b"},{"name":"team-c"},{"name":"team-d"},{"name":"team-e"}]}`)
	}))
	defer srv.Close()
	s := inlineRow(t, ollamaAppConfig(srv.URL, "current", "embed"), settingsPanelSectionAI, "Chat model")
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	pumpSettingsCommandForTest(t, s, cmd, 0)
	s.Update(tea.PasteMsg{Content: "team"})
	p := s.menu.picker
	bulk := tea.KeyPressMsg{Code: 'b', Mod: tea.ModCtrl}
	s.Update(bulk)
	if v := stripANSI(s.renderPanel()); !strings.Contains(v, "5 matches") || !strings.Contains(v, "charges") || len(p.running) > 0 {
		t.Fatal("expected charge notice and exact count before running", v)
	}
	batchKey(t, s, tea.KeyEscape)
	if s.menu.picker != p || len(p.running) > 0 {
		t.Fatal("cancel should return to search")
	}
	s.Update(bulk)
	_, cmd = s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || len(p.running) != 3 {
		t.Fatal("expected three concurrent tests")
	}
	s.Update(tea.PasteMsg{Content: "-a"})
	finish := func(id string, ms int, err error) {
		t.Helper()
		c := p.running[id]
		if c == nil || p.running["current"] != nil || len(p.running) > 3 {
			t.Fatalf("incorrect queue at %s", id)
		}
		s.Update(connectionCheckedMsg{role: 0, model: id, token: c.token, elapsed: time.Duration(ms) * time.Millisecond, err: err})
	}
	finish("team-b", 10, nil)
	finish("team-c", 1, fmt.Errorf("denied"))
	batchKey(t, s, tea.KeyBackspace, tea.KeyBackspace)
	finish("team-a", 300, nil)
	finish("team-e", 10, nil)
	finish("team-d", 3, nil)
	if got := strings.Join(p.matches, ","); got != "team-d,team-b,team-e,team-a,team-c" || s.menu.pending != nil || len(p.running) != 0 {
		t.Fatalf("unexpected ranking or draft: %s", got)
	}
	if p.matches[p.cursor] != "team-b" {
		t.Fatal("results moved highlight to a different model")
	}
	batchKey(t, s, tea.KeyEnter)
	if d := s.menu.changeFor("chat"); d == nil || d.choice != "team-b" {
		t.Fatal("selection changed while sorting")
	}
}
