package app

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func calendarSelectionModel(t *testing.T) (*Model, models.CalendarEvent) {
	t.Helper()
	m, _ := newCalendarCreateUXModelForTest(t)
	event := m.calendarEdit.Base
	event.Title = "Only event"
	event.Start = time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	event.End = event.Start.Add(time.Hour)
	m.calendarEdit.Active = false
	m.calendarDetailOpen = false
	m.calendarEvents = []models.CalendarEvent{event}
	m.calendarCursor = 0
	m.calendarDetail = &event
	m.calendarFocus = calendarFocusMain
	m.theme = defaultTheme
	return m, event
}

func TestCalendarGridSelectionHasTextCueAndPersistentMarker(t *testing.T) {
	m, event := calendarSelectionModel(t)
	for _, focus := range []calendarFocusPanel{calendarFocusMain, calendarFocusRail, calendarFocusDetail} {
		m.calendarFocus = focus
		got := m.calendarGridCell(&event, 30)
		if !strings.HasPrefix(stripANSI(got), ">│") {
			t.Fatalf("selected single event lacks cue/category marker with focus %v: %q", focus, stripANSI(got))
		}
		if ansi.StringWidth(got) != 30 {
			t.Fatalf("cell width = %d", ansi.StringWidth(got))
		}
	}
	other := event
	other.Ref.EventID = "other"
	other.Ref.LocalID = ""
	other.Ref = other.Ref.WithDefaults()
	if got := stripANSI(m.calendarGridCell(&other, 30)); !strings.HasPrefix(got, " │") {
		t.Fatalf("unselected event lacks separate category marker: %q", got)
	}
}

func TestCalendarGridSelectionSubduedOutsideMain(t *testing.T) {
	m, event := calendarSelectionModel(t)
	active := m.calendarGridCell(&event, 30)
	activeContinuation := m.calendarGridContinuationCell(&event, 30)
	m.calendarFocus = calendarFocusRail
	inactive := m.calendarGridCell(&event, 30)
	inactiveContinuation := m.calendarGridContinuationCell(&event, 30)
	if active == inactive {
		t.Fatal("event keeps active selection styling when rail is focused")
	}
	if activeContinuation == inactiveContinuation {
		t.Fatal("continuation ignores focus/selection")
	}
	if stripANSI(active) != stripANSI(inactive) {
		t.Fatal("focus changed event text/selection identity")
	}
}

func TestCalendarFocusedPaneHasNonColorBorderCue(t *testing.T) {
	m, _ := calendarSelectionModel(t)
	active := stripANSI(m.calendarPanel(30, 5, true).Render("Event"))
	inactive := stripANSI(m.calendarPanel(30, 5, false).Render("Event"))
	if active == inactive {
		t.Fatal("focused pane only differs by color")
	}
}

func TestCalendarCompactThreeDayMouseMatchesRenderedTarget(t *testing.T) {
	m, event := calendarSelectionModel(t)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	m.calendarView = calendarViewThreeDay
	m.calendarThreeDayStart = calendarDayStartFor(event.Start)
	m.calendarDay = m.calendarThreeDayStart
	event.Title = "Click target"
	event.End = event.Start.Add(15 * time.Minute)
	m.setCalendarEventsForDisplay([]models.CalendarEvent{event})
	const width = 55
	lines := strings.Split(stripANSI(m.renderCalendarThreeDayLanes(width, m.calendarPanelInnerHeight())), "\n")
	for y, line := range lines {
		if strings.Contains(line, "Click target") && strings.Contains(line, ">") {
			hit, ok := m.calendarEventAtMainContentPoint(10, y, width)
			if !ok || hit.event.Title != event.Title {
				t.Fatalf("rendered row %d misses target after compact summary: %#v %v", y, hit, ok)
			}
			return
		}
	}
	t.Fatalf("no rendered target: %v", lines)
}

func TestCalendarSelectionAcrossThemesAndWidths(t *testing.T) {
	for _, theme := range []string{"inherited", "herald-dark", "herald-light", "jade-signal"} {
		t.Run(theme, func(t *testing.T) {
			m, event := calendarSelectionModel(t)
			m.theme = ThemeByName(theme)
			for _, width := range []int{4, 8, 30, 100} {
				m.calendarFocus = calendarFocusMain
				active := m.calendarGridCell(&event, width)
				m.calendarFocus = calendarFocusRail
				inactive := m.calendarGridCell(&event, width)
				if active == inactive || stripANSI(active) != stripANSI(inactive) {
					t.Fatalf("focus loses selection or fails to subdue at width %d", width)
				}
				if ansi.StringWidth(active) != width || !strings.HasPrefix(stripANSI(inactive), ">│") {
					t.Fatalf("width/cue lost at %d: %q", width, inactive)
				}
				marker := dynamicForegroundStyle(m.calendarEventColor(event)).Render("│")
				if !strings.Contains(active, marker) || !strings.Contains(inactive, marker) {
					t.Fatalf("category marker changed with focus at %d", width)
				}
			}
		})
	}
}

func TestCalendarBrowseListsSubdueSelectionOutsideMain(t *testing.T) {
	m, event := calendarSelectionModel(t)
	m.calendarAgendaStart = calendarDayStartFor(event.Start)
	m.calendarAgendaEnd = m.calendarAgendaStart.AddDate(0, 0, 7)
	m.calendarSearchResults = []models.CalendarEvent{event}
	m.calendarSearchQuery = "Only"
	for name, render := range map[string]func() string{
		"agenda": func() string { return m.renderCalendarAgendaList(80, 20) },
		"search": func() string { return m.renderCalendarSearchResults(80, 20) },
	} {
		t.Run(name, func(t *testing.T) {
			m.calendarFocus = calendarFocusMain
			active := render()
			m.calendarFocus = calendarFocusRail
			inactive := render()
			if !strings.Contains(stripANSI(active), event.Title) {
				t.Fatalf("fixture lacks event: %s", active)
			}
			if active == inactive {
				t.Fatal("list retains active selection outside main pane")
			}
			eventLine := func(value string) string {
				for _, line := range strings.Split(stripANSI(value), "\n") {
					if strings.Contains(line, event.Title) {
						return line
					}
				}
				return ""
			}
			if eventLine(active) != eventLine(inactive) {
				t.Fatalf("focus changed selected item text: active=%q inactive=%q", eventLine(active), eventLine(inactive))
			}
		})
	}
}
