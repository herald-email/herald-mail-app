package app

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
	"time"
)

func TestCalendarAgendaNavigationSkipsEventsOutsideVisibleRange(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	m.calendarNow = now
	m.calendarView = calendarViewAgenda
	m.calendarFocus = calendarFocusMain
	m.calendarAgendaShowPast = true
	m.calendarAgendaStart, m.calendarAgendaEnd = calendarAgendaWindowFor(now)
	events := testCalendarEvents()[:3]
	for i := range events {
		events[i].Start = now.Add(time.Duration(i) * time.Hour)
		events[i].End = events[i].Start.Add(time.Hour)
	}
	// A hidden collection lies between two visible events.
	events[1].Ref.CalendarID = "hidden"
	m.calendarEvents = events
	m.calendarHiddenCollections = map[string]bool{calendarEventCollectionKey(events[1]): true}
	m.calendarCursor = 0
	m.handleCalendarKey(tea.KeyPressMsg{Code: tea.KeyDown})
	if m.calendarCursor != 2 {
		t.Fatalf("cursor=%d, want next visible index 2", m.calendarCursor)
	}
}

func TestCalendarContextDoesNotCallEventModificationSync(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.calendarView = calendarViewAgenda
	m.calendarEvents = testCalendarEvents()
	m.calendarEvents[0].UpdatedAt = time.Now()
	m.calendarAgendaStart, m.calendarAgendaEnd = calendarAgendaWindowFor(time.Date(2026, 11, 29, 0, 0, 0, 0, time.Local))
	got := m.calendarStatusLine()
	if strings.Contains(got, "Week 44") || strings.Contains(got, "Updated:") {
		t.Fatalf("misleading calendar status: %s", got)
	}
	if !strings.Contains(got, "Today:") || !strings.Contains(got, "Not synced") {
		t.Fatalf("missing context: %s", got)
	}
}

func TestCalendarEmptyGridExplainsContextBeforeSlots(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.theme = defaultTheme
	m.calendarView = calendarViewDay
	m.calendarDay = time.Date(2026, 11, 29, 0, 0, 0, 0, time.Local)
	got := stripANSI(m.renderCalendarDayAgenda(60, 12))
	for _, want := range []string{"No events", "Nov 29", "Calendars:", "Not synced"} {
		if !strings.Contains(got, want) {
			t.Fatalf("empty grid missing %q:\n%s", want, got)
		}
	}
}

func TestCalendarThreeDayDoesNotLabelHistoricalRangeToday(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.theme = defaultTheme
	m.calendarNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	start := m.calendarNow.AddDate(0, 0, -7)
	cfg := calendarTimeGridConfig{Start: start, DayCount: 3}
	got := stripANSI(strings.Join(m.calendarTimeGridRows(cfg, 100, 20), "\n"))
	if strings.Contains(got, "today") || strings.Contains(got, "tomorrow") {
		t.Fatalf("historical range mislabeled: %s", got)
	}
}

func TestCalendarMouseGridMatchesVisibleEventAfterStatus(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	m.theme = defaultTheme
	m.calendarView = calendarViewDay
	m.calendarDay = time.Date(2026, 11, 29, 0, 0, 0, 0, time.Local)
	event := testCalendarEvents()[0]
	event.Title = "Click target"
	event.Start = m.calendarDay.Add(10 * time.Hour)
	event.End = event.Start.Add(30 * time.Minute)
	m.setCalendarEventsForDisplay([]models.CalendarEvent{event})
	m.calendarStatus = "Refresh failed; showing cached events"
	rendered := strings.Split(stripANSI(m.renderCalendarDayAgenda(80, m.calendarPanelInnerHeight())), "\n")
	for y, line := range rendered {
		if strings.Contains(line, "Click target") {
			got, ok := m.calendarEventAtMainContentPoint(10, y, 80)
			if !ok || got.event.Title != "Click target" {
				t.Fatalf("click at rendered row %d misses target: %#v %v", y, got, ok)
			}
			return
		}
	}
	t.Fatal("fixture event not visible")
}

func TestCalendarSyncTimestampRequiresSuccessfulFreshResult(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	synced := time.Date(2026, 11, 29, 12, 10, 0, 0, time.Local)
	m.calendarLoading = true
	m.Update(CalendarAgendaLoadedMsg{Cached: true, Refreshing: true, SyncedAt: synced})
	if !m.calendarLastSuccessfulSync.IsZero() {
		t.Fatal("cache marked synced")
	}
	m.Update(CalendarAgendaLoadedMsg{SyncedAt: synced})
	if !m.calendarLastSuccessfulSync.Equal(synced) {
		t.Fatal("successful refresh did not record completion")
	}
	m.Update(CalendarAgendaLoadedMsg{Err: errors.New("offline"), SyncedAt: synced.Add(time.Hour)})
	if !m.calendarLastSuccessfulSync.Equal(synced) {
		t.Fatal("failed refresh changed successful timestamp")
	}
	m.calendarAvailable = true
	m.calendarLoading = false
	m.applyCalendarBackgroundRefresh(calendarBackgroundRefreshedMsg{generation: m.calendarRefreshGeneration + 1, syncedAt: synced.Add(2 * time.Hour)})
	if !m.calendarLastSuccessfulSync.Equal(synced) {
		t.Fatal("stale background refresh changed timestamp")
	}
	m.applyCalendarBackgroundRefresh(calendarBackgroundRefreshedMsg{generation: m.calendarRefreshGeneration, syncedAt: synced.Add(3 * time.Hour)})
	if !m.calendarLastSuccessfulSync.Equal(synced.Add(3 * time.Hour)) {
		t.Fatal("background success did not update timestamp")
	}
}

func TestCalendarDrawerCannotRetainHiddenPastEvent(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.theme = defaultTheme
	m.calendarNow = time.Date(2026, 11, 29, 12, 0, 0, 0, time.Local)
	event := testCalendarEvents()[0]
	event.Start = m.calendarNow.AddDate(0, 0, -1)
	event.End = event.Start.Add(time.Hour)
	m.setCalendarEventsForDisplay([]models.CalendarEvent{event})
	m.calendarView = calendarViewAgenda
	m.calendarAgendaStart, m.calendarAgendaEnd = calendarAgendaWindowFor(event.Start)
	m.calendarDetail = &event
	got := stripANSI(m.renderCalendarEventDetailWithHeader(60, 20, false, "Event Detail"))
	if strings.Contains(got, event.Title) {
		t.Fatalf("hidden event leaked into drawer: %s", got)
	}
	m.openCalendarEdit()
	if m.calendarEdit.Active {
		t.Fatal("hidden event remained editable")
	}
	m.openCalendarDelete()
	if m.calendarDelete.Active {
		t.Fatal("hidden event remained a deletion target")
	}

}

func TestCalendarGridMouseTracksHalfHourEventsAcrossViewsAndSizes(t *testing.T) {
	for _, height := range []int{24, 50} {
		for _, view := range []calendarViewMode{calendarViewDay, calendarViewWeek, calendarViewThreeDay} {
			m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
			m.Update(tea.WindowSizeMsg{Width: 220, Height: height})
			m.theme = defaultTheme
			m.calendarView = view
			m.calendarFocus = calendarFocusMain
			day := time.Date(2026, 11, 29, 0, 0, 0, 0, time.Local)
			m.calendarNow = day.Add(8 * time.Hour)
			m.calendarDay = day
			m.calendarWeekStart = m.calendarWeekStartFor(day)
			m.calendarThreeDayStart = day
			event := testCalendarEvents()[0]
			event.Title = "Half-hour target"
			event.Start = day.Add(10*time.Hour + 30*time.Minute)
			event.End = event.Start.Add(30 * time.Minute)
			m.setCalendarEventsForDisplay([]models.CalendarEvent{event})
			m.calendarStatus = "Cached after refresh error"
			width := 100
			h := m.calendarPanelInnerHeight()
			var rendered string
			days := 1
			dayIndex := 0
			switch view {
			case calendarViewDay:
				rendered = m.renderCalendarDayAgenda(width, h)
			case calendarViewWeek:
				rendered = m.renderCalendarWeekGrid(width, h)
				days = 7
				dayIndex = 6
			case calendarViewThreeDay:
				rendered = m.renderCalendarThreeDayLanes(width, h)
				days = 3
			}
			x := 8 + dayIndex*((width-7-(days-1))/days+1)
			found := false
			for y, line := range strings.Split(stripANSI(rendered), "\n") {
				if strings.Contains(line, "Events:") || !strings.Contains(line, "Half") {
					continue
				}
				item, ok := m.calendarEventAtMainContentPoint(x, y, width)
				if !ok || item.event.Title != event.Title {
					t.Fatalf("%s height%d row%d missed target", view, height, y)
				}
				found = true
				break
			}
			if !found {
				t.Fatalf("%s height%d target not visible", view, height)
			}
		}
	}
}

func TestCalendarRefreshRecordsCompletionTime(t *testing.T) {
	b := &calendarAgendaStubBackend{available: true}
	m := New(b, nil, "", nil, false)
	before := time.Now()
	msg := m.refreshCalendarAgenda(b)().(CalendarAgendaLoadedMsg)
	if msg.Err != nil || msg.SyncedAt.Before(before) || msg.SyncedAt.After(time.Now()) {
		t.Fatalf("refresh completion: %#v", msg)
	}
}
