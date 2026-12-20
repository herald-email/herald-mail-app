package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

func TestReturnExitRoutes(t *testing.T) {
	m := modifierHintTimelineModel(t)
	_, _ = m.Update(keyRunes("q"))
	if got := stripANSI(m.View().Content); strings.Count(got, "within 3s") != 1 || strings.Contains(got, "again") || !strings.Contains(got, "Esc: cancel") {
		t.Errorf("q must name next key once: %s", stripANSI(m.renderStatusBar()))
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.quitConfirmationActive() {
		t.Fatal("escape did not cancel")
	}
	_, _ = m.Update(keyRunes("q"))
	m.quitDeadline = time.Now().Add(-time.Second)
	_, cmd := m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if cmd == nil || !strings.Contains(stripANSI(m.renderStatusBar()), "again") {
		t.Fatal("stale q confirmed")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	_, _ = m.Update(keyRunes("q"))
	_, cmd = m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
	if !commandIsQuit(cmd) {
		t.Fatal("q followed by ctrl+c did not confirm")
	}
}
func TestReturnModalOwnsFooter(t *testing.T) {
	m := modifierHintTimelineModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.pendingDeleteConfirm = true
	m.pendingDeleteDesc = "Delete domain group \"cobalt-works.example\" (4 messages)?"
	got := stripANSI(m.renderStatusBar() + "\n" + m.renderKeyHints())
	if strings.Count(got, "[y]") != 1 || strings.Contains(got, "?: help") || !strings.Contains(got, "[n/Esc] cancel") {
		t.Errorf("duplicate or incomplete choices %s", got)
	}
	m.pendingDeleteConfirm = false
	_, _ = m.Update(keyRunes("S"))
	if got := stripANSI(m.renderKeyHints()); !strings.Contains(got, "open category") || strings.Contains(got, "No matching") {
		t.Errorf("settings hints: %s", got)
	}
}
func TestReturnHelpRoutes(t *testing.T) {
	for _, w := range []int{80, 220} {
		m := modifierHintTimelineModel(t)
		_, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		for _, q := range []string{"reply", "forward", "save attachment", "switch folder", "group by sender"} {
			m.helpSearch = q
			got := stripANSI(strings.Join(m.shortcutHelpLines(w-8), " "))
			if strings.Contains(got, "No Matches") || (q == "save attachment" && (!strings.Contains(got, "reader") || !strings.Contains(got, "Tab"))) {
				t.Errorf("%s at %d: %s", q, w, got)
			}
		}
	}
}
func TestReturnSearchPositionAndScope(t *testing.T) {
	m := modifierHintTimelineModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	_, _ = m.Update(keyRunes("/"))
	m.timeline.searchInput.SetValue("Northstar")
	m.timeline.searchResultsQuery = "Northstar"
	for _, n := range []int{0, 2} {
		m.timeline.searchResults = m.timeline.emails[:n]
		m.updateTimelineTable()
		if got := lipgloss.Height(m.renderMainView()); got != 24 {
			t.Errorf("%d matches: got %d rows", n, got)
		}
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := stripANSI(m.renderStatusBar()); !strings.Contains(got, "Northstar") || !strings.Contains(got, "2 results") {
		t.Errorf("missing scope %s", got)
	}
	if got := stripANSI(m.renderKeyHints()); !strings.Contains(got, "back to search") {
		t.Errorf("no way back: %s", got)
	}
}

func TestReturnResolvedActions(t *testing.T) {
	m := modifierHintTimelineModel(t)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f9: help.open\n      f8: pane.next\n  timeline:\n    normal:\n      x: compose.new\n      b: timeline.activate\n")); err != nil {
		t.Fatal(err)
	}
	if got := stripANSI(m.renderKeyHints()); !strings.Contains(got, "x: compose") && !strings.Contains(got, "x: new") {
		t.Errorf("new action missing %s", got)
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if !m.showHelp {
		t.Fatal("F9 did not open help")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyF9})
	if m.showHelp {
		t.Error("F9 did not close help")
		m.showHelp = false
	}
	m.helpSearch = "attachment"
	if got := stripANSI(strings.Join(m.shortcutHelpLines(70), " ")); !strings.Contains(got, "F8") || !strings.Contains(got, "using b") {
		t.Errorf("custom reader route: %s", got)
	}
	_, _ = m.Update(keyRunes("x"))
	if m.activeTab != tabCompose {
		t.Fatal("x did not start compose")
	}
}

func TestReturnFolderRouteAndOneHelpPrompt(t *testing.T) {
	m := modifierHintTimelineModel(t)
	_, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.showHelp = true
	m.helpSearchActive = true
	m.helpSearch = "switch folder"
	got := stripANSI(m.View().Content)
	if strings.Count(got, "backspace: delete") != 1 || !strings.Contains(got, "100") {
		t.Errorf("duplicate instructions or unreachable folder route: %s", got)
	}
}

func TestReturnWorkspaceSearchKeys(t *testing.T) {
	for _, width := range []int{80, 220} {
		for _, tab := range []int{tabTimeline, tabContacts, tabCalendar, tabMemories} {
			for _, key := range []string{"/", ";"} {
				m := modifierHintTimelineModel(t)
				m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
				m.calendarAvailable = true
				m.activeTab = tab
				m.setFocusedPanel(m.defaultFocusPanel())
				scope := m.activeKeyboardScope()
				if key != "/" {
					m.keyboard = NewKeyboardResolver(nil)
					if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  " + scope + ":\n    normal:\n      ';': help.search\n")); err != nil {
						t.Fatal(err)
					}
				}
				if got := stripANSI(m.renderKeyHints()); !strings.Contains(got, key+": search") && !strings.Contains(got, key+": hybrid search") {
					t.Errorf("missing %s search in %s at %d: %s", key, scope, width, got)
				}
				m.Update(keyRunes(key))
				if !m.questionMarkBelongsToTextInput() {
					t.Errorf("%s did not enter %s search at %d", key, scope, width)
					continue
				}
				m.Update(keyRunes("q"))
				if m.quitConfirmationActive() || strings.Contains(stripANSI(m.renderKeyHints()), "q: quit") {
					t.Errorf("q needs to be text in %s at %d", scope, width)
				}
				m.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
				if m.questionMarkBelongsToTextInput() {
					t.Errorf("Esc did not clear %s", scope)
				}
			}
		}
	}
}
