package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCompactChromeListAndReader(t *testing.T) {
	for _, width := range []int{80, 220} {
		m := makeSizedModel(t, width, 24)
		m.activeTab = tabTimeline
		m.timeline.emails = mockEmails()
		m.updateTimelineTable()
		m.statusMessage = "Settings saved."
		for _, focus := range []int{panelTimeline, panelPreview} {
			if focus == panelPreview {
				m.timeline.selectedEmail = m.timeline.emails[0]
				m.timeline.bodyMessageID = m.timeline.selectedEmail.MessageID
				m.timeline.body = &models.EmailBody{TextPlain: strings.Repeat("Line\n", 45)}
			}
			m.setFocusedPanel(focus)
			m.updateTableDimensions(width, 24)
			view := stripANSI(m.renderMainView())
			assertFitsWidth(t, width, view)
			lines := strings.Split(view, "\n")
			plan := m.buildLayoutPlan(width, 24)
			if len(lines) != 24 || plan.ContentHeight != 19 || m.mousePanelHeight() != 21 || !strings.Contains(lines[22], "Settings saved.") {
				t.Errorf("expected 21 panel rows, status and one hint row at %d, got %d inner rows:\n%s", width, plan.ContentHeight, view)
				continue
			}
			requireHintSegments(t, lines[23], "?: help", "Ctrl+R: reply", "Del: delete")
			if focus == panelTimeline {
				requireHintSegments(t, lines[23], "Enter: open", "Ctrl+N: new", "/: search")
			} else {
				requireHintSegments(t, lines[23], "Esc: close", "z: full", "Y: copy")
				if strings.Contains(lines[23], "close z:") {
					t.Fatalf("leave room between reader actions: %q", lines[23])
				}
			}
		}
	}
}

func TestCompactChromeTransitionKeepsInputAndConfirmation(t *testing.T) {
	m := makeMouseTimelineModel(t)
	for _, height := range []int{24, 25, 26, 27, 24} {
		m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		view := strings.Split(stripANSI(m.renderMainView()), "\n")
		if len(view) != height {
			t.Fatalf("height after resize to %d: %d", height, len(view))
		}
		divider := strings.Repeat("─", 80)
		if got := strings.Contains(strings.Join(view[height-4:], "\n"), divider); got != (height >= 27) {
			t.Fatalf("divider at height %d: %t", height, got)
		}
	}
	m.Update(keyRune('/'))
	m.timeline.searchInput.SetValue(strings.Repeat("long query ", 15) + "last")
	m.timeline.searchInput.CursorEnd()
	view := stripANSI(m.renderMainView())
	assertFitsHeight(t, 24, view)
	requireHintSegments(t, view, "last", "Enter: results", "Esc: clear", "Ctrl+I: server search")
	m.Update(keyCode(tea.KeyEsc))
	m.pendingDeleteConfirm = true
	m.pendingDeleteDesc = "Delete this email?"
	view = stripANSI(m.renderMainView())
	assertFitsHeight(t, 24, view)
	requireHintSegments(t, view, m.pendingDeleteDesc, "[y] confirm", "[n/Esc] cancel")
}

func TestCompactChromeTabsUseVisibleMouseTargets(t *testing.T) {
	m := makeSizedModel(t, 60, 24)
	m.calendarAvailable = true
	m.accounts = []backend.AccountInfo{{SourceID: "one", DisplayName: "Work"}, {SourceID: "two", DisplayName: "Other"}}
	m.activeSourceID = "one"
	title := stripANSI(m.renderTitleBar(60))
	assertFitsWidth(t, 60, title)
	for _, tab := range m.visibleTopLevelTabNavigation() {
		start := strings.Index(title, tab.label)
		if start < 0 {
			t.Fatalf("missing %s tab in %q", tab.label, title)
		}
		x := ansi.StringWidth(title[:start]) + len(tab.label) - 1
		if _, ok := m.handleMouseTabClick(mousePress(x, 0).Mouse()); !ok || m.activeTab != tab.tab {
			t.Fatalf("clicking %q at x=%d reached tab %d in %q", tab.label, x, m.activeTab, title)
		}
	}
}

func TestCompactChromeStatusUsesWholeDetails(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.accounts = []backend.AccountInfo{{SourceID: "one", DisplayName: "Work Mail"}, {SourceID: "two", DisplayName: "Personal"}}
	m.activeSourceID = "one"
	m.syncStatusMode = "polling-accounts"
	m.classifier = &stubClassifier{}
	m.sidebarTooWide = true
	m.dryRun = true
	status := stripANSI(m.renderStatusBar())
	requireHintSegments(t, status, "Work Mail", "INBOX", "12u/38t", "[DRY RUN]", "sidebar hidden")
	m.statusMessage = "Could not save layout. Permission denied."
	status = stripANSI(m.renderStatusBar())
	requireHintSegments(t, status, m.statusMessage, "[DRY RUN]")
	if strings.Contains(status, "…") {
		t.Fatalf("avoid cutting off optional status items: %q", status)
	}
}

func TestCompactChromeSidebarClickTracksViewport(t *testing.T) {
	m := makeSizedModel(t, 120, 24)
	m.showSidebar = true
	for i := range 40 {
		m.folders = append(m.folders, fmt.Sprintf("Folder-%02d", i))
	}
	m.folderTree = buildFolderTree(m.folders)
	m.updateTableDimensions(120, 24)
	items := m.visibleSidebarItems()
	m.sidebarCursor = len(items) - 1
	rect := mouseRect{x: 0, y: m.mouseContentTop(), w: sidebarContentWidth + 2, h: m.mousePanelHeight()}
	want := len(items) - (rect.h - 2)
	if !strings.Contains(strings.Split(stripANSI(m.renderSidebar()), "\n")[0], items[want].label) {
		t.Fatal("unexpected sidebar fixture")
	}
	m.handleSidebarMouse(mousePress(1, rect.y+1).Mouse(), rect)
	if m.sidebarCursor != want {
		t.Fatalf("first visible sidebar folder was row %d, click reached %d", want, m.sidebarCursor)
	}
}
