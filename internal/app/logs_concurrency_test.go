package app

import (
	"strings"
	"sync"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestLogViewerWorkersQueueUntilUIRefresh(t *testing.T) {
	viewer := NewLogViewer(80, 10)
	var wg sync.WaitGroup
	wg.Go(func() { viewer.AddLog("WARN", "queued event") })
	wg.Wait()
	if strings.Contains(viewer.viewport.View(), "queued event") {
		t.Fatal("worker rendered log viewport directly")
	}
	if viewer.GetLogCount() != 1 || viewer.LastEntries(1)[0].Message != "queued event" {
		t.Fatal("unrendered messages unavailable to support reports")
	}
	if !strings.Contains(viewer.View().Content, "queued event") {
		t.Fatal("TUI failed to display queued message")
	}
	wg.Go(func() {
		for range 25 {
			viewer.AddLog("INFO", "event")
		}
	})
	for range 10 {
		viewer.ApplyTheme(defaultTheme)
		viewer.SetSize(70, 9)
		viewer.Update(tea.KeyPressMsg{Code: tea.KeyUp})
		_ = viewer.View()
	}
	wg.Wait()
	if viewer.GetLogCount() != 26 {
		t.Fatal("missing concurrent messages")
	}
}
