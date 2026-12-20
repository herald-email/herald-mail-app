package app

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type diagnosticMailbox struct{ stubBackend }

func (*diagnosticMailbox) GetUnclassifiedIDs(string) ([]string, error) {
	return []string{"private-id-canary"}, nil
}
func (*diagnosticMailbox) GetEmailByID(id string) (*models.EmailData, error) {
	return &models.EmailData{MessageID: id, Sender: "private-sender-canary", Subject: "private-subject-canary"}, nil
}

func TestClassificationFailureKeepsDiagnosticsPrivate(t *testing.T) {
	t.Setenv("HERALD_LOG_DIR", t.TempDir())
	if err := logger.Init(false); err != nil {
		t.Fatal(err)
	}
	defer logger.Close()
	viewer := NewLogViewer(120, 10)
	logger.SetLogCallback(viewer.AddLog)
	defer logger.SetLogCallback(nil)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private-payload-canary\nAuthorization: Bearer private-key-canary", http.StatusBadRequest)
	}))
	defer server.Close()
	m := &Model{backend: &diagnosticMailbox{}, classifier: ai.NewOpenAICompatClient("private-key-canary", server.URL, "test"), classifyCh: make(chan ClassifyProgressMsg, 1)}
	m.startClassification()()
	data, err := os.ReadFile(logger.Path())
	if err != nil {
		t.Fatal(err)
	}
	for dest, output := range map[string]string{"file": string(data), "warning": viewer.View().Content} {
		if strings.Contains(output, "-canary") || !strings.Contains(output, "Classification failed") || !strings.Contains(output, "400") {
			t.Errorf("%s contains restricted content or lacks operation and status", dest)
		}
	}
}

func TestAgentOverrideCannotInheritProviderSecret(t *testing.T) {
	for _, provider := range []string{"openai", "claude"} {
		cfg := &config.Config{}
		cfg.AI.Provider = provider
		cfg.OpenAI.APIKey = "global"
		cfg.Claude.APIKey = "global"
		cfg.AI.Agent.BaseURL = "https://separate.example.test/v1"
		if got := chatAgentProviderConfig(cfg); got.APIKey != "" {
			t.Errorf("%s provider key crossed destinations", provider)
		}
		cfg.AI.Agent.APIKey = "custom"
		if got := chatAgentProviderConfig(cfg); got.APIKey != "custom" {
			t.Errorf("%s custom key was ignored", provider)
		}
	}
}

func TestSettingsCannotReuseKeyOrConsentForChangedProvider(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.OpenAI.APIKey = "old"
	cfg.OpenAI.BaseURL = "https://old.example.test/v1"
	cfg.GrantSharing(true, true, false)
	s := NewSettings(SettingsModePanel, cfg)
	s.panelSection = settingsPanelSectionAI
	s.openAIBaseURL = "https://new.example.test/v1"
	next := s.buildConfig()
	if next.OpenAI.APIKey != "" || next.CheckSharing("ai") == nil {
		t.Fatalf("new destination inherited credentials or consent")
	}
}

func TestAISettingsBindSecretToPastedDestination(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.Semantic.Provider = "openai"
	cfg.OpenAI.APIKey = "private-key-canary"
	cfg.OpenAI.BaseURL = defaultOpenAIBaseURL
	s := NewSettingsWithPath(SettingsModePanel, cfg, "/tmp/herald.yaml")
	s.panelSection = settingsPanelSectionAI
	s.buildForm()
	s.consumeFormNavigationCmd(s.form.NextGroup(), 0)
	if view := stripANSI(renderSettingsViewForTest(t, s, 100, 32)); strings.Contains(view, "private-key-canary") {
		t.Fatal("secret visible in settings")
	}
	s.allowAISharing = true
	s.allowBackgroundSharing = true
	s = updateSettingsForTest(t, s, tea.PasteMsg{Content: "/new"})
	if s.openAIAPIKey != "" || s.allowAISharing || s.allowBackgroundSharing {
		t.Fatal("paste reused prior key or consent")
	}
	s.consumeFormNavigationCmd(s.form.NextField(), 0)
	s = updateSettingsForTest(t, s, tea.PasteMsg{Content: "fresh-key"})
	if s.openAIAPIKey != "fresh-key" {
		t.Fatal("stale input buffer preserved a key prefix")
	}
}

func TestProviderReportPreservesFollowingEvents(t *testing.T) {
	out := formatProblemReport(problemReportSnapshot{
		StatusMessage: "status 400: private-status-canary",
		Logs:          []LogEntry{{Level: "WARN", Message: "openai returned 429: private-provider-canary"}, {Level: "INFO", Message: "subsequent event"}},
	})
	if strings.Contains(out, "-canary") || !strings.Contains(out, "429") || !strings.Contains(out, "subsequent event") {
		t.Error("report leaked payload or lost subsequent event")
	}
}

func TestChatAccountSwitchClearsOldContext(t *testing.T) {
	b := newAccountAwareStubBackend([]backend.AccountInfo{
		{SourceID: "work-mail", AccountID: "work", DisplayName: "Work Mail"},
		{SourceID: "personal-mail", AccountID: "personal", DisplayName: "Personal"},
	})
	m := accountSwitcherTestModel(b)
	m.chatMessages = []ai.ChatMessage{{Role: "assistant", Content: "private context"}}
	m.chatWaiting = true
	m.timeline.chatFilterMode = true
	m.timeline.chatFilteredEmails = []*models.EmailData{{MessageID: "private"}}
	generation := m.chatGeneration
	m.switchActiveAccount("personal-mail")
	if len(m.chatMessages) != 0 || m.chatWaiting || m.chatGeneration == generation || m.timeline.chatFilterMode || len(m.timeline.chatFilteredEmails) != 0 {
		t.Fatal("account switch retained chat context")
	}
}

func TestChangingInheritedProviderClearsAgentKey(t *testing.T) {
	cfg := &config.Config{}
	cfg.AI.Provider = "openai"
	cfg.AI.Agent.APIKey = "synthetic"
	s := NewSettings(SettingsModePanel, cfg)
	s.panelSection = settingsPanelSectionAI
	s.aiProvider = aiProviderOllamaDefault
	if next := s.buildConfig(); next.AI.Agent.APIKey != "" {
		t.Fatal("inherited agent credential followed provider change")
	}
}
