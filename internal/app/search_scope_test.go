package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type timelineScopeBackend struct {
	stubBackend
	all        []*models.EmailData
	crossQuery string
}

func (b *timelineScopeBackend) SearchEmailsCrossFolder(query string) ([]*models.EmailData, error) {
	b.crossQuery = query
	return b.all, nil
}

func newSearchScopeModel(t *testing.T) (*Model, *timelineScopeBackend) {
	t.Helper()
	items := []*models.EmailData{
		{MessageID: "latest", Sender: "a@test.example", Subject: "Orchid one", Folder: "INBOX", Date: time.Unix(3, 0)},
		{MessageID: "second", Sender: "b@test.example", Subject: "Orchid two", Folder: "INBOX", Date: time.Unix(2, 0)},
		{MessageID: "older", Sender: "c@test.example", Subject: "Orchid three", Folder: "Archive", Date: time.Unix(1, 0)},
	}
	b := &timelineScopeBackend{all: items}
	b.searchResult = items[:2]
	b.imapSearchResult = items[:1]
	m := New(b, nil, "", nil, false)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.loading = false
	m.activeTab = tabTimeline
	m.currentFolder = "INBOX"
	m.timeline.emails = items[:2]
	m.updateTimelineTable()
	m.timelineTable.SetCursor(1)
	m.setFocusedPanel(panelTimeline)
	m.Update(keyRunes("/"))
	return m, b
}

func TestTimelineSearchScopeInput(t *testing.T) {
	m, _ := newSearchScopeModel(t)
	for _, width := range []int{60, 80, 120} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		rows := m.timelineSearchRows(width - 2)
		if len(rows) != 2 {
			t.Fatalf("need two rows, got %q", rows)
		}
		requireHintSegments(t, stripANSI(rows[0]), "INBOX", "F12: help")
		requireHintSegments(t, rows[1], "/*term", "all folders", "Ctrl+I")
		assertFitsWidth(t, width-2, strings.Join(rows, "\n"))
	}
	m.timeline.searchInput.SetValue("*Orchid")
	if strings.Contains(m.timelineSearchStatus(80), "All folders") {
		t.Fatal("bare * must retain folder scope")
	}
	m.timeline.searchInput.SetValue("/*Orchid")
	requireHintSegments(t, stripANSI(m.timelineSearchRows(78)[0]), "All folders", "/*Orchid")
	m.currentFolder = virtualFolderAllMailOnly
	requireHintSegments(t, stripANSI(m.timelineSearchRows(78)[0]), "All Mail only")
	if strings.Contains(m.timelineSearchRows(78)[1], "all folders") {
		t.Fatal("diagnostic folder cannot search all mail")
	}
}

func TestTimelineSearchScopeResults(t *testing.T) {
	m, b := newSearchScopeModel(t)
	m.timeline.searchInput.SetValue("*Orchid")
	m.Update(m.performSearch("*Orchid")())
	if len(m.timeline.searchResults) != 2 || b.crossQuery != "" {
		t.Fatal("bare * must retain keyword scope")
	}
	for _, query := range []string{"/*Orchid", "/* Orchid"} {
		m.timeline.searchInput.SetValue(query)
		m.Update(m.performSearch(query)())
		if b.crossQuery != "Orchid" || len(m.timeline.searchResults) != 3 {
			t.Fatalf("%q got %d hits for %q", query, len(m.timeline.searchResults), b.crossQuery)
		}
		view := stripANSI(m.renderMainView())
		requireHintSegments(t, view, "3 results", "[INBOX] Orchid one", "[INBOX] Orchid two", "[Archive] Orchid three")
		assertFitsWidth(t, 80, view)
	}
	m.Update(keyCode(tea.KeyEnter))
	m.timelineTable.SetCursor(2)
	m.Update(keyCode(tea.KeyEnter))
	if m.timeline.selectedEmail != b.all[2] {
		t.Fatal("failed to open the archived result")
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.timelineTable.Cursor() != 2 || m.timeline.searchInput.Value() != "/* Orchid" {
		t.Fatal("lost result on close")
	}
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if m.timeline.searchMode || m.timelineTable.Cursor() != 1 || strings.Contains(stripANSI(m.renderMainView()), "[INBOX]") {
		t.Fatal("failed to restore the unfiltered view")
	}
}

func TestTimelineSearchScopeStaleAndServerResults(t *testing.T) {
	m, _ := newSearchScopeModel(t)
	m.timeline.searchInput.SetValue("/*Orchid")
	old := m.performSearch("/*Orchid")()
	m.Update(old)
	_, cmd, _ := m.handleOverlayKey(keyCtrl('i'))
	m.Update(cmd())
	m.Update(old)
	status := m.timelineSearchStatus(80)
	if !strings.Contains(status, "INBOX") || !strings.Contains(status, "1 result") || strings.Contains(status, "All folders") || strings.Contains(stripANSI(m.renderMainView()), "[Archive]") {
		t.Fatalf("server results must show current folder, got %q", status)
	}
	m.timeline.searchInput.SetValue("/*")
	_, cmd, _ = m.handleOverlayKey(keyCode(tea.KeyEnter))
	m.Update(cmd())
	if m.timeline.searchFocus != timelineSearchFocusInput || len(m.timeline.searchResults) != 0 || !strings.Contains(m.timelineSearchStatus(80), "term") {
		t.Fatalf("empty cross-folder term must keep typing focus and request a term, got %q", m.timelineSearchStatus(80))
	}
	m.clearTimelineSearch()
	m.Update(old)
	if m.timeline.searchResults != nil {
		t.Fatal("late reply resurrected results after clearing search")
	}
}

func TestTimelineSearchScopeGroupedResults(t *testing.T) {
	m, b := newSearchScopeModel(t)
	b.all[2].Subject = "Re: Orchid one"
	m.timeline.searchInput.SetValue("/*Orchid")
	m.Update(m.performSearch("/*Orchid")())
	rows := m.timelineTable.Rows()
	if len(rows) != 2 || !strings.Contains(stripANSI(rows[0][2]), "Archive") || !strings.Contains(stripANSI(rows[0][2]), "INBOX") {
		t.Fatalf("collapsed header must describe both folders: %v", rows)
	}
	m.timeline.expandedThreads[m.timeline.threadGroups[0].normalizedSubject] = true
	m.updateTimelineTable()
	requireHintSegments(t, stripANSI(m.renderMainView()), "[INBOX] Orchid one", "[Archive] Re: Orchid one")
}

func TestTimelineSearchScopeShortWindow(t *testing.T) {
	for _, height := range []int{18, 24} {
		m, _ := newSearchScopeModel(t)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		m.folderStatus = map[string]models.FolderStatus{"INBOX": {Total: 2, Unseen: 1}}
		view := stripANSI(m.renderMainView())
		requireHintSegments(t, view, "[INBOX]", "F12: help", "Type /*term for all folders")
		for _, r := range "/*Orchid" {
			m.Update(keyRunes(string(r)))
		}
		_, cmd, _ := m.handleOverlayKey(keyCode(tea.KeyEnter))
		m.Update(cmd())
		view = stripANSI(m.renderMainView())
		assertFitsHeight(t, height, view)
		assertFitsWidth(t, 80, view)
		requireHintSegments(t, view, "/*Orchid", "3 results · All folders", "[Archive] Orchid three")
		status := stripANSI(m.renderStatusBar())
		if strings.Contains(status, "2t") || strings.Contains(status, "2 total") {
			t.Fatalf("INBOX count in all-folders results: %q", status)
		}
		m.Update(keyCode(tea.KeyEsc))
		m.Update(keyCode(tea.KeyEsc))
		requireHintSegments(t, stripANSI(m.renderStatusBar()), "INBOX")
	}
}

func TestTimelineSearchScopeFromEmptyFolder(t *testing.T) {
	m, _ := newSearchScopeModel(t)
	m.timeline.emails = []*models.EmailData{}
	m.timeline.searchInput.SetValue("/*Orchid")
	m.Update(m.performSearch("/*Orchid")())
	view := stripANSI(m.renderTimelineView())
	requireHintSegments(t, view, "[Archive] Orchid three")
	if strings.Contains(view, "No emails in this folder") {
		t.Fatal("the current folder hid the search results")
	}
}

func TestTimelineSearchScopeEmptyServerResults(t *testing.T) {
	m, b := newSearchScopeModel(t)
	b.imapSearchResult = nil
	m.timeline.searchInput.SetValue("/*Orchid")
	m.Update(m.performIMAPSearch("/*Orchid")())
	if len(m.timelineTable.Rows()) != 0 || !strings.Contains(m.timelineSearchStatus(80), "0 results") {
		t.Fatalf("server search with no hits showed original messages: %q, %d rows", m.timelineSearchStatus(80), len(m.timelineTable.Rows()))
	}
}

func TestTimelineSearchScopeCustomHelpAndLongFolder(t *testing.T) {
	m, _ := newSearchScopeModel(t)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte(`
extends: default
bindings:
  global:
    normal:
      f12: logs.toggle
      f10: help.open
`)); err != nil {
		t.Fatal(err)
	}
	m.currentFolder = strings.Repeat("管理", 16)
	m.timeline.searchInput.SetValue(strings.Repeat("long ", 24) + "tail")
	m.timeline.searchInput.CursorEnd()
	rows := stripANSI(strings.Join(m.timelineSearchRows(78), "\n"))
	assertFitsWidth(t, 78, rows)
	requireHintSegments(t, rows, "管理", "tail", "F10: help")
	if strings.Contains(rows, "F12: help") {
		t.Fatal("retired help binding still appears")
	}
}
