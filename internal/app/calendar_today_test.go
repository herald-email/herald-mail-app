package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCalendarTodayReturnsEveryBrowseViewToLocalDate(t *testing.T) {
	now := time.Date(2026, 11, 29, 23, 50, 0, 0, time.FixedZone("Local test", -8*3600))
	for _, view := range []calendarViewMode{calendarViewAgenda, calendarViewDay, calendarViewWeek, calendarViewThreeDay, calendarViewSearch, calendarViewCrossSearch} {
		t.Run(string(view), func(t *testing.T) {
			m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
			m.calendarNow = now
			m.calendarView = view
			m.calendarDay = now.AddDate(0, 0, -28)
			m.calendarWeekStart = m.calendarDay
			m.calendarThreeDayStart = m.calendarDay
			m.calendarAgendaStart, m.calendarAgendaEnd = calendarAgendaWindowFor(m.calendarDay)
			m.calendarDetailOpen = true
			m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
			start, end, _ := m.calendarActiveRange()
			day := calendarDayStartFor(now)
			if day.Before(start) || day.After(end) || !m.calendarDay.Equal(day) || m.calendarDetailOpen {
				t.Fatalf("Today failed: view=%s range=%s..%s day=%s detail=%v", m.calendarView, start, end, m.calendarDay, m.calendarDetailOpen)
			}
			if m.calendarDetail != nil {
				t.Fatal("empty range kept stale detail")
			}
			if view != calendarViewSearch && view != calendarViewCrossSearch && m.calendarView != view {
				t.Fatal("Today changed browse mode")
			}
		})
	}
}

func TestCalendarTodayControlAndProfiles(t *testing.T) {
	for _, profile := range []string{keyboardProfileDefault, keyboardProfileVim, keyboardProfileEmacs} {
		cfg := &config.Config{}
		cfg.Keyboard.Profile = profile
		resolver := NewKeyboardResolver(cfg)
		if command, ok := resolver.Resolve("calendar", keyboardModeNormal, "alt+t"); !ok || command != "calendar.today" {
			t.Fatalf("%s: %s %v", profile, command, ok)
		}
	}
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.theme = defaultTheme
	if !strings.Contains(stripANSI(m.renderCalendarLeftPanel(24, 18)), "Today") {
		t.Fatal("missing Today control")
	}
}

func TestCalendarTodaySelectsCurrentEventAndPreservesRefreshDate(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	old := models.CalendarEvent{Title: "Old", Start: now.AddDate(0, 0, -28), End: now.AddDate(0, 0, -28).Add(time.Hour)}
	current := models.CalendarEvent{Title: "Today meeting", Start: now, End: now.Add(time.Hour)}
	m.calendarNow = now
	m.calendarEvents = []models.CalendarEvent{old, current}
	m.calendarView = calendarViewDay
	m.calendarDay = calendarDayStartFor(old.Start)
	m.calendarDetail = &old
	m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if got := m.selectedCalendarEvent(); got == nil || got.Title != "Today meeting" {
		t.Fatalf("selected=%#v", got)
	}
	m.moveCalendarRange(-3)
	browsed := m.calendarDay
	m.Update(CalendarAgendaLoadedMsg{Events: []models.CalendarEvent{old, current}})
	if !m.calendarDay.Equal(browsed) {
		t.Fatal("refresh reset browsed date")
	}
	m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Text: "t"})
	if m.calendarView != calendarViewThreeDay {
		t.Fatal("t lost 3-Day binding")
	}
}

func TestCalendarTodayMouseAndModalProtection(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.calendarNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	m.calendarView = calendarViewDay
	m.calendarDay = m.calendarNow.AddDate(0, 0, -28)
	m.handleCalendarRailMouse(tea.Mouse{X: 2, Y: 1, Button: tea.MouseLeft}, mouseRect{x: 0, y: 0, w: 26, h: 40})
	if !m.calendarDay.Equal(calendarDayStartFor(m.calendarNow)) {
		t.Fatal("Today click missed")
	}
	gridStart := m.calendarWeekStartFor(time.Date(2026, 11, 1, 0, 0, 0, 0, time.Local))
	if day, ok := m.calendarMiniMonthDayAt(0, 4); !ok || !day.Equal(gridStart) {
		t.Fatalf("mini-month offset mismatch: %s %v", day, ok)
	}
	browsed := m.calendarDay.AddDate(0, 0, -7)
	m.calendarDay = browsed
	m.calendarEdit.Active = true
	m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if !m.calendarDay.Equal(browsed) {
		t.Fatal("Today escaped editor")
	}
	m.calendarEdit.Active = false
	m.calendarDelete.Active = true
	m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if !m.calendarDay.Equal(browsed) {
		t.Fatal("Today escaped confirmation")
	}
}

func TestCalendarTodayLeavesSearchTextEntryIntact(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.calendarView = calendarViewSearch
	m.handleCalendarKey(tea.KeyPressMsg{Code: 'S', Text: "S"})
	if m.calendarSearchQuery != "S" || m.showSettings {
		t.Fatal("search text was routed as browse command")
	}
	m.calendarNow = time.Now()
	m.handleCalendarKey(tea.KeyPressMsg{Code: 't', Mod: tea.ModAlt})
	if m.calendarView != calendarViewAgenda {
		t.Fatal("Today did not exit search")
	}
	m.Update(CalendarSearchLoadedMsg{Query: "S", Events: testCalendarEvents()})
	if m.calendarDetail != nil {
		t.Fatal("late search result replaced Today detail")
	}
}
