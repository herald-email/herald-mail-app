package app

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type disconnectBackend struct {
	stubBackend
	closed bool
}

func (b *disconnectBackend) Close() error { b.closed = true; return nil }

func TestSettingsDisconnectStopsOldBackendAndResetsState(t *testing.T) {
	old := &disconnectBackend{}
	replacement := &stubBackend{}
	factory := newValidatedLocalBackend
	defer func() { newValidatedLocalBackend = factory }()
	newValidatedLocalBackend = func(*config.Config, string, ai.AIClient) (backend.Backend, error) { return replacement, nil }
	m := New(old, nil, "", nil, false)
	cfg := &config.Config{Sources: []config.SourceConfig{
		{ID: "a-mail", AccountID: "a", Kind: "mail", Provider: "gmail"},
		{ID: "b-mail", AccountID: "b", Kind: "mail", Provider: "gmail"},
	}}
	cfg.Cache.DatabasePath = filepath.Join(t.TempDir(), "fixture.db")
	m.SetConfig(cfg)
	m.timeline.emails = []*models.EmailData{{SourceID: "a-mail", AccountID: "a"}}
	next, err := cfg.RemoveAccountSources("a")
	if err != nil {
		t.Fatal(err)
	}
	m.applySettingsSaved(SettingsSavedMsg{Config: &next, RemovedAccountID: "a", RemovedSourceIDs: []models.SourceID{"a-mail"}})
	if m.backend != replacement || !old.closed || len(m.timeline.emails) != 0 || !strings.Contains(m.statusMessage, "disconnected") {
		t.Fatalf("old closed=%v remaining messages=%d status=%q", old.closed, len(m.timeline.emails), m.statusMessage)
	}
}
