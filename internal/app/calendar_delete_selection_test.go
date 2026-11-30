package app

import (
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCalendarDeleteKeepsSelectionInVisibleRange(t *testing.T) {
	for _, view := range []calendarViewMode{calendarViewDay, calendarViewWeek, calendarViewThreeDay} {
		for _, remaining := range []bool{true, false} {
			t.Run(string(view)+map[bool]string{true: "/survivor", false: "/empty"}[remaining], func(t *testing.T) {
				m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
				day := time.Date(2026, 11, 29, 0, 0, 0, 0, time.Local)
				event := func(id string, at time.Time) models.CalendarEvent {
					return models.CalendarEvent{Ref: models.EventRef{SourceID: "demo-calendar", CalendarID: "work", EventID: id}.WithDefaults(), Title: id, Start: at, End: at.Add(time.Hour)}
				}
				survivor := event("visible-survivor", day.Add(9*time.Hour))
				deleted := event("deleted", day.Add(15*time.Hour))
				outside := event("outside-range", day.AddDate(0, 0, 25))
				events := []models.CalendarEvent{deleted, outside}
				if remaining {
					events = []models.CalendarEvent{survivor, deleted, outside}
				}
				m.setCalendarEventsForDisplay(events)
				m.calendarView = view
				m.calendarDay = day
				m.calendarWeekStart = day
				m.calendarThreeDayStart = day
				m.calendarCursor = 0
				if remaining {
					m.calendarCursor = 1
				}
				m.calendarDetail = &deleted
				m.applyDeletedCalendarEvent(deleted.Ref)
				selected := m.selectedCalendarEvent()
				if !remaining {
					if selected != nil || m.calendarDetail != nil {
						t.Fatalf("empty range selected=%v detail=%v", selected, m.calendarDetail)
					}
					m.openCalendarEdit()
					if m.calendarEdit.Active {
						t.Fatal("edit targeted hidden event")
					}
					m.openCalendarDelete()
					if m.calendarDelete.Active {
						t.Fatal("delete targeted hidden event")
					}
					return
				}
				if selected == nil || selected.Ref.LocalID != survivor.Ref.LocalID || m.calendarDetail == nil || m.calendarDetail.Ref.LocalID != survivor.Ref.LocalID {
					t.Fatalf("want visible survivor; selected=%v detail=%v", selected, m.calendarDetail)
				}
				m.openCalendarDelete()
				if m.calendarDelete.Ref.LocalID != survivor.Ref.LocalID {
					t.Fatalf("next deletion targets %v", m.calendarDelete.Ref)
				}
			})
		}
	}
}

func TestCalendarDeletePreservesSurvivingSelectionIdentity(t *testing.T) {
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	first := richCalendarEventForTest()
	selected := first
	selected.Ref.EventID = "selected"
	selected.Ref.LocalID = ""
	selected.Ref = selected.Ref.WithDefaults()
	selected.Start = first.Start.Add(time.Hour)
	selected.End = selected.Start.Add(time.Hour)
	later := selected
	later.Ref.EventID = "later"
	later.Ref.LocalID = ""
	later.Ref = later.Ref.WithDefaults()
	later.Start = selected.Start.Add(time.Hour)
	later.End = later.Start.Add(time.Hour)
	m.setCalendarEventsForDisplay([]models.CalendarEvent{first, selected, later})
	m.calendarView = calendarViewDay
	m.calendarDay = calendarDayStartFor(first.Start)
	m.calendarCursor = 1
	m.calendarDetail = &selected
	m.applyDeletedCalendarEvent(first.Ref)
	if got := m.selectedCalendarEvent(); got == nil || got.Ref.LocalID != selected.Ref.LocalID {
		t.Fatalf("selection changed after earlier row removed: %v", got)
	}
}
