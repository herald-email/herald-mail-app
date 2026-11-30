package app

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

func TestCalendarDefaultScheduleGetsMostWindowWidth(t *testing.T) {
	for _, width := range []int{220, 140, 80} {
		m, _ := calendarSelectionModel(t)
		m.Update(tea.WindowSizeMsg{Width: width, Height: 50})
		m.calendarView = calendarViewWeek
		m.calendarFocus = calendarFocusMain
		rail, main, detail := m.calendarMousePanelWidths(m.buildLayoutPlan(width, 50))
		if main < width*60/100 {
			t.Errorf("%d-column window gives schedule only %d columns (rail=%d detail=%d)", width, main, rail, detail)
		}
		if width == 220 && detail > 44 {
			t.Errorf("wide detail monopolizes %d columns", detail)
		}
	}
}

func TestCalendarCompactFocusedPanesStayReachable(t *testing.T) {
	m, _ := calendarSelectionModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.calendarFocus = calendarFocusRail
	rail, _, _ := m.calendarMousePanelWidths(m.buildLayoutPlan(80, 24))
	if rail == 0 {
		t.Fatal("focused calendar rail is hidden at standard width")
	}
	m.calendarFocus = calendarFocusDetail
	rail, main, detail := m.calendarMousePanelWidths(m.buildLayoutPlan(80, 24))
	if rail != 0 || main != 0 || detail != 80 {
		t.Fatalf("requested compact detail remains squeezed: %d/%d/%d", rail, main, detail)
	}
}

func TestCalendarDetailWrapsLongTitleAndCalendarIdentity(t *testing.T) {
	m, event := calendarSelectionModel(t)
	event.Title = "International product launch review and final partnership handoff"
	m.calendarCollections[0].Ref.DisplayName = "International Product Delivery Partners"
	m.calendarDetail = &event
	m.calendarDetailOpen = true
	rendered := stripANSI(m.renderCalendarEventDetail(40, 45, true))
	for _, want := range []string{"handoff", "Partners"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("detail truncates %q despite available height: %s", want, rendered)
		}
	}
}

func TestCalendarCompactFocusAndBackKeepScheduleReachable(t *testing.T) {
	m, event := calendarSelectionModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.calendarView = calendarViewDay
	m.calendarDay = calendarDayStartFor(event.Start)
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyF6})
	if m.calendarFocus != calendarFocusDetail {
		t.Fatal("F6 did not reach detail")
	}
	if got := stripANSI(m.renderMainView()); !strings.Contains(got, "Day Drawer") || !strings.Contains(got, event.Title) {
		t.Fatalf("requested detail missing: %s", got)
	}
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.calendarFocus != calendarFocusMain || m.calendarView != calendarViewDay {
		t.Fatal("Back did not restore schedule/view")
	}
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyF6})
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyF6})
	if m.calendarFocus != calendarFocusRail {
		t.Fatal("F6 did not reach calendar rail")
	}
	if got := stripANSI(m.renderMainView()); !strings.Contains(got, "Calendars") {
		t.Fatalf("focused rail missing: %s", got)
	}
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	if m.calendarFocus != calendarFocusMain {
		t.Fatal("Back did not leave rail")
	}
}

func TestCalendarStandaloneDetailMouseStartsAtWindowEdge(t *testing.T) {
	m, event := calendarSelectionModel(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.calendarFocus = calendarFocusDetail
	_, _, handled := m.handleCalendarMouse(tea.Mouse{X: 0, Y: 1, Button: tea.MouseLeft}, m.buildLayoutPlan(80, 24), 0)
	if !handled || m.calendarDetail.Ref != event.Ref {
		t.Fatal("standalone detail hitbox is offset or changes selection")
	}
}

func TestCalendarCompactDetailPreservesViewSpecificContent(t *testing.T) {
	for _, tc := range []struct {
		view calendarViewMode
		want string
	}{
		{calendarViewThreeDay, "Next Up"},
		{calendarViewSearch, "Search Detail"},
	} {
		m, event := calendarSelectionModel(t)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
		m.calendarDay = calendarDayStartFor(event.Start)
		m.calendarView = tc.view
		m.calendarFocus = calendarFocusDetail
		if got := stripANSI(m.renderMainView()); !strings.Contains(got, tc.want) {
			t.Fatalf("%s lost contextual detail: %s", tc.view, got)
		}
	}
}

func TestCalendarPaneBudgetIncludesChatAndResize(t *testing.T) {
	m, _ := calendarSelectionModel(t)
	m.showChat = true
	for _, width := range []int{220, 120, 80, 220} {
		m.Update(tea.WindowSizeMsg{Width: width, Height: 50})
		plan := m.buildLayoutPlan(width, 50)
		rail, main, detail := m.calendarPanelWidths(plan)
		total := rail + main + detail
		if rail > 0 {
			total += panelGapWidth
		}
		if detail > 0 {
			total += panelGapWidth
		}
		available := width
		if plan.ChatVisible {
			available -= m.chatLayoutDeduction(width)
		}
		if total != available {
			t.Fatalf("%d: panes consume %d of %d available columns", width, total, available)
		}
	}
}
