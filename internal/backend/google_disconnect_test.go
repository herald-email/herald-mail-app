package backend

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestGmailDisconnectCancelsPendingRequest(t *testing.T) {
	started := make(chan struct{}, 2)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started <- struct{}{}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer server.Close()
	defer close(release)
	s := NewGmailAPIMailSource(config.SourceConfig{Google: config.GoogleConfig{AccessToken: "synthetic", APIBaseURL: server.URL}}, newMemoryCache(t), nil)
	done := make(chan error, 1)
	go func() { _, err := s.ListFolders(context.Background()); done <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("request did not start")
	}
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("request completed after close")
		}
	case <-time.After(time.Second):
		t.Fatal("pending request not canceled")
	}
	if _, err := s.newRequest(context.Background(), http.MethodGet, server.URL, nil); err == nil {
		t.Error("request accepted after disconnect")
	}
}

func TestDisconnectPurgesStandaloneAndPairedCalendarFromMailCaches(t *testing.T) {
	base := filepath.Join(t.TempDir(), "test.db")
	cfg := &config.Config{Sources: []config.SourceConfig{
		{ID: "one-mail", Kind: "mail", AccountID: "one"},
		{ID: "two-mail", Kind: "mail", AccountID: "two"},
		{ID: "calendar", Kind: "calendar", AccountID: "three"},
		{ID: "paired", Kind: "calendar", AccountID: "one"},
	}}
	cfg.Cache.DatabasePath = base
	for _, path := range []string{base, derivedSourceCachePath(base, "", "one-mail")} {
		c, err := cache.New(path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		for _, s := range cfg.Sources[2:] {
			if err := c.PutCalendarCollection(models.CalendarCollection{Ref: models.CollectionRef{SourceID: models.SourceID(s.ID), AccountID: models.AccountID(s.AccountID), Kind: models.SourceKindCalendar, CollectionID: "primary"}}); err != nil {
				t.Fatal(err)
			}
		}
		if err := c.CacheEmail(&models.EmailData{AccountID: "one", SourceID: "one-mail", MessageID: "keep", Sender: "sender@example.test", Date: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if err := PurgeDisconnectedCaches(cfg, "", "three", []models.SourceID{"calendar"}); err != nil {
		t.Fatal(err)
	}
	if err := PurgeDisconnectedCaches(cfg, "", "", []models.SourceID{"paired"}); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{base, derivedSourceCachePath(base, "", "one-mail")} {
		c, err := cache.New(path)
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
		for _, s := range cfg.Sources[2:] {
			if _, err := c.GetCalendarCollection(models.CollectionRef{Kind: models.SourceKindCalendar, SourceID: models.SourceID(s.ID), AccountID: models.AccountID(s.AccountID), CollectionID: "primary"}); !errors.Is(err, sql.ErrNoRows) {
				t.Fatalf("calendar remained: %v", err)
			}
		}
		if _, err := c.GetEmailByID("keep"); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDisconnectPurgesOnlyOwnedGeneratedMemories(t *testing.T) {
	ctx := t.Context()
	cfg := &config.Config{}
	cfg.Memories = memory.DefaultSettings()
	cfg.Memories.Directory = t.TempDir()
	store, err := memory.NewFileStore(cfg.Memories.Directory)
	if err != nil {
		t.Fatal(err)
	}
	events := []models.CalendarEvent{}
	for _, name := range []string{"work", "home", "pinned", "mixed", "manual"} {
		account := "work"
		if name == "home" {
			account = "home"
		}
		events = append(events, models.CalendarEvent{Title: name, Start: time.Now().UTC(), Ref: models.EventRef{AccountID: models.AccountID(account), SourceID: models.SourceID(account + "-calendar"), CalendarID: "primary", EventID: name}})
	}
	records := (memory.Extractor{}).ExtractCalendarEvents(events)
	if len(records) != 5 {
		t.Fatal("bad test data")
	}
	for _, record := range records {
		switch record.Topic {
		case "pinned":
			if _, err := store.AppendControlEvent(ctx, memory.NewPinEvent(record.ID, "keep", time.Now())); err != nil {
				t.Fatal(err)
			}
		case "mixed":
			record.Evidence = append(record.Evidence, memory.Evidence{SourceType: memory.SourceCalendar, SourceID: "home-calendar", AccountID: "home", ID: "mixed"})
			record.ID = memory.DeterministicID(record)
		case "manual":
			record.Details = memory.MemoryDetails{}
		}
		if _, _, err := store.Append(ctx, record); err != nil {
			t.Fatal(err)
		}
	}
	if err := PurgeDisconnectedCaches(cfg, "", "work", []models.SourceID{"work-calendar"}); err != nil {
		t.Fatal(err)
	}
	remaining, err := store.List(ctx)
	if err != nil || len(remaining) != 4 {
		t.Fatalf("got %d memories, want 4: %v", len(remaining), err)
	}
	for _, record := range remaining {
		if record.Topic == "work" {
			t.Error("removed account's generated memory remains")
		}
	}
}

type disconnectListener struct {
	*DemoBackend
	progress chan models.ProgressInfo
}

func (s *disconnectListener) Progress() <-chan models.ProgressInfo { return s.progress }

func TestDisconnectStopsMultiAccountListeners(t *testing.T) {
	src := &disconnectListener{NewDemoBackend(), make(chan models.ProgressInfo)}
	m, err := NewMultiBackend([]AccountBackend{{Info: AccountInfo{SourceID: "work"}, Backend: src}})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case src.progress <- models.ProgressInfo{}:
		t.Error("old listener still reading after shutdown")
	case <-time.After(50 * time.Millisecond):
	}
}
