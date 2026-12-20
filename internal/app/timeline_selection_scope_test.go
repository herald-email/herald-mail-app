package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func groupedSelectionModel(t *testing.T, width int) *Model {
	t.Helper()
	accounts := []backend.AccountInfo{
		{SourceID: "first", AccountID: "alice", DisplayName: "Alice"},
		{SourceID: "second", AccountID: "bob", DisplayName: "Bob"},
	}
	b := newAccountAwareStubBackend(accounts)
	b.activeSource = backend.AllAccountsSourceID
	b.snapshots = accountSwitcherSnapshots(accounts)
	m := accountSwitcherTestModel(b)
	m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	m.activeTab = tabTimeline
	m.setFocusedPanel(panelTimeline)
	m.timeline.emails = timelineBulkEmails()
	for i, email := range m.timeline.emails {
		account := accounts[i/2]
		email.SourceID, email.AccountID = account.SourceID, account.AccountID
	}
	m.updateTimelineTable()
	m.timelineTable.SetCursor(0)
	m.openTimelineSearch()
	m.timeline.searchInput.SetValue("example")
	m.Update(SearchResultMsg{Query: "example", Emails: m.timeline.emails, Token: m.timeline.searchToken})
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeySpace))
	if m.timelineSelectedCount() != 2 || len(m.timeline.threadRowMap) != 2 {
		t.Fatalf("expected one checked two-message thread and one unchecked message")
	}
	return m
}

func selectSecondAccount(t *testing.T, m *Model) {
	t.Helper()
	m.Update(keyCode(tea.KeyDown))
	m.Update(keyCode(tea.KeySpace))
	if m.timelineSelectedCount() != 3 {
		t.Fatal("expected three selected messages")
	}
}

func TestTimelineSelectionScopeGroupedSearch(t *testing.T) {
	for _, width := range []int{80, 120} {
		m := groupedSelectionModel(t, width)
		selectSecondAccount(t, m)
		view := stripANSI(m.renderMainView())
		assertFitsWidth(t, width, view)
		assertFitsHeight(t, 24, view)
		requireHintSegments(t, view, "3 selected", "Alice 2", "Bob 1", "example", "3 messages · 2 rows", "INBOX", "label one message", "move (one account)", "back to search")
		if strings.Contains(view, "2 results") {
			t.Fatal("the number of visible rows was presented as a message count")
		}
		m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModAlt})
		if m.mailLabels != nil || m.mailMove != nil {
			t.Fatal("bulk labels opened a picker")
		}
		requireHintSegments(t, stripANSI(m.renderStatusBar()), "one message", "clear checks")
		m.Update(keyRunes("M"))
		if m.mailMove != nil {
			t.Fatal("mixed selection opened Move")
		}
		requireHintSegments(t, stripANSI(m.renderStatusBar()), "one account", "Alice 2", "Bob 1")
	}
}

func TestTimelineSelectionScopeCancelAndClear(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	m.Update(keyRunes("M"))
	if m.mailMove == nil {
		t.Fatal("no Move picker")
	}
	requireHintSegments(t, stripANSI(m.View().Content), "Move 2 emails · Alice")
	m.Update(keyCode(tea.KeyEsc))
	if m.timelineSelectedCount() != 2 || m.mailMove != nil || m.timelineTable.Cursor() != 0 || m.timeline.searchInput.Value() != "example" {
		t.Fatal("cancel Move changed checks, cursor or query")
	}
	selectSecondAccount(t, m)
	m.Update(keyCode(tea.KeyDelete))
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Delete 3 selected messages?", "Alice 2", "Bob 1")
	m.Update(keyRunes("?"))
	if !m.showHelp || !m.pendingDeleteConfirm {
		t.Fatal("Help lost the confirmation")
	}
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if m.showHelp || m.pendingDeleteConfirm || m.deleting || m.timelineSelectedCount() != 3 || m.timelineTable.Cursor() != 1 || m.timeline.searchInput.Value() != "example" || m.timeline.searchFocus != timelineSearchFocusResults {
		t.Fatal("cancel Delete changed checks, cursor or query")
	}
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "keep 3 selected")
	m.Update(keyCode(tea.KeyEsc))
	if m.timeline.searchMode || m.timelineSelectedCount() != 3 {
		t.Fatal("visible checks were lost on search clear")
	}
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Search cleared", "Alice 2", "Bob 1")
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Selection cleared")
	for _, row := range m.timelineTable.Rows() {
		if row[0] != "" {
			t.Fatal("selection cleared but check marks remain in table")
		}
	}
}

func TestTimelineSelectionScopeCrossFolderReturn(t *testing.T) {
	m, b := newSearchScopeModel(t)
	m.timeline.searchInput.SetValue("/*Orchid")
	m.Update(m.performSearch("/*Orchid")())
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeySpace))
	m.timelineTable.SetCursor(2)
	m.Update(keyCode(tea.KeySpace))
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "keep", "1")
	m.Update(keyCode(tea.KeyEsc))
	requireTimelineSelectedIDs(t, m, timelineSelectionKey(b.all[0]))
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Search cleared", "1 message selected", "1 unchecked")
}

func TestTimelineSelectionScopeMailboxSwitch(t *testing.T) {
	m := groupedSelectionModel(t, 120)
	m.setFocusedPanel(panelSidebar)
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "clears checks")
	m.switchActiveAccount("second")
	if m.timeline.searchOrigin != nil || len(m.timeline.selectedMessageIDs) > 0 || m.timeline.searchMode || m.timeline.searchInput.Focused() {
		t.Fatal("new account retained checks or old search")
	}
	requireHintSegments(t, m.statusMessage, "Bob", "checks cleared")

	m = makeSizedModel(t, 120, 40)
	m.activeTab = tabTimeline
	m.folders = []string{"INBOX", "Receipts"}
	m.folderTree = buildFolderTree(m.folders)
	m.timeline.emails = timelineBulkEmails()
	m.setFocusedPanel(panelTimeline)
	m.updateTimelineTable()
	m.toggleTimelineSelection()
	m.openTimelineSearch()
	token := m.timeline.searchToken
	m.setFocusedPanel(panelSidebar)
	for i, item := range m.visibleSidebarItems() {
		if item.node != nil && item.node.fullPath == "Receipts" {
			m.sidebarCursor = i
		}
	}
	m.selectSidebarFolder()
	m.Update(SearchResultMsg{Query: "stale", Token: token, Emails: timelineBulkEmails()})
	if m.currentFolder != "Receipts" || m.timeline.searchMode || m.timeline.searchResults != nil || m.timeline.searchOrigin != nil || len(m.timeline.selectedMessageIDs) != 0 {
		t.Fatal("single-account folder retained checks or old search")
	}
	requireHintSegments(t, m.statusMessage, "checks cleared")
}

func TestTimelineSelectionScopeConfirmSnapshot(t *testing.T) {
	for _, archive := range []bool{false, true} {
		m := groupedSelectionModel(t, 80)
		selectSecondAccount(t, m)
		if archive {
			m.confirmArchiveSelected()
		} else {
			m.confirmDeleteSelected()
		}
		delete(m.timeline.selectedMessageIDs, timelineSelectionKey(m.timeline.emails[2]))
		m.updateTimelineTable()
		requireHintSegments(t, stripANSI(m.renderStatusBar()), "Alice 2", "Bob 1")
		m.deletionRequestCh = make(chan models.DeletionRequest, 4)
		m.Update(keyRunes("y"))
		if m.deleting || m.deletionsPending != 0 || !strings.Contains(m.statusMessage, "changed") {
			t.Fatal("changed selection was allowed to proceed")
		}
	}
}

func TestTimelineSelectionScopeArchiveSkipsDraft(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	selectSecondAccount(t, m)
	m.timeline.emails[2].IsDraft = true
	m.confirmArchiveSelected()
	status := stripANSI(m.renderStatusBar())
	requireHintSegments(t, status, "Archive 2 selected messages", "skipping 1 draft", "Alice 2")
	if strings.Contains(status, "Bob 1") {
		t.Fatal("a skipped draft appeared in the archive target count")
	}
}

func TestTimelineSelectionScopeDuplicateAccountNames(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	m.accounts[0].DisplayName, m.accounts[1].DisplayName = "Team", "Team"
	m.accounts[0].Address, m.accounts[1].Address = "east@example.test", "west@example.test"
	m.openMailMovePicker()
	requireHintSegments(t, stripANSI(m.View().Content), "Move 2 emails · east@")
	m.Update(keyCode(tea.KeyEsc))
	selectSecondAccount(t, m)
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "east@", "west@")
	m.confirmDeleteSelected()
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "east@", "west@", "3 selected messages?")
}

func TestTimelineSelectionScopeNoChecksOnMixedThread(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	m.clearTimelineSelection()
	m.timeline.emails[2].Subject = "Re: Quarterly plan"
	m.updateTimelineTable()
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Alice 2", "Bob 1")
	m.confirmDeleteSelected()
	requireHintSegments(t, stripANSI(m.renderStatusBar()), "Alice 2", "Bob 1", "3 messages")
}

func TestTimelineSelectionScopeLongQuery(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	selectSecondAccount(t, m)
	query := "/*Orchid " + strings.Repeat("long ", 15)
	m.timeline.searchInput.SetValue(query)
	m.timeline.searchResultsQuery = query
	status := stripANSI(m.renderStatusBar())
	requireHintSegments(t, status, "Alice 2", "Bob 1", "/*Or", "3 messages · 2 rows", "All folders")
}

func TestTimelineSelectionScopeCompactSearch(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	m.Update(keyCode(tea.KeyEsc))
	for _, width := range []int{58, 78} {
		rows := m.timelineSearchRows(width)
		assertFitsWidth(t, width, strings.Join(rows, "\n"))
		requireHintSegments(t, rows[1], "keep 2 selected", "Ctrl+I", "/*term")
	}
}

func TestTimelineSelectionScopeDiagnosticSearch(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	m.currentFolder = virtualFolderAllMailOnly
	m.Update(keyCode(tea.KeyEsc))
	hints := stripANSI(m.renderKeyHints())
	requireHintSegments(t, hints, "read-only local search")
	if strings.Contains(hints, "server") || strings.Contains(hints, "/*term") {
		t.Fatal("diagnostic search advertised an unsupported action")
	}
}

func TestTimelineSelectionScopeNoticeAndHelp(t *testing.T) {
	m := groupedSelectionModel(t, 80)
	selectSecondAccount(t, m)
	key := m.commandHelpKey("timeline", CommandMailDeleteImmediate)
	if !shortcutHelpSectionsContain(m.shortcutHelpSections(), key, "delete highlighted or selected mail immediately") {
		t.Fatalf("missing immediate delete shortcut %s in Help", key)
	}
	m.openMailMovePicker()
	m.timeline.emails = m.timeline.emails[:2]
	m.timeline.searchResults = m.timeline.emails
	m.updateTimelineTable()
	if strings.Contains(m.statusMessage, "one account") {
		t.Fatal("old Move warning survived the removal of the other account")
	}
	m.openMailLabels()
	m.Update(tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift})
	if strings.Contains(m.statusMessage, "one message") {
		t.Fatal("old label warning survived a range change")
	}
}
