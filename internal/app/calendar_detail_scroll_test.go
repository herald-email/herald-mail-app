package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// The live demo uses tomorrow for its long review. Use a fixed Sunday in tests.
func calendarDetailSearchModel(t *testing.T, width, height int) *Model {
	t.Helper()
	review := richCalendarEventForTest()
	review.Title = "Design Review"
	review.AlternateTimeZones = []string{"Europe/London"}
	review.Description = "Review the agenda.\nPrototype alignment\nAccessibility notes"
	for i := 0; i < 4; i++ {
		review.Attendees = append(review.Attendees, models.CalendarAttendee{Name: fmt.Sprintf("Guest %d", i), RSVP: "needs-action"})
	}
	first := review
	first.Title = "Design recap"
	first.Ref.EventID = "first"
	first.Ref.LocalID = ""
	first.Ref = first.Ref.WithDefaults()
	first.Start = review.End
	first.End = review.End.Add(review.End.Sub(review.Start))
	b := &calendarAgendaStubBackend{available: true, events: []models.CalendarEvent{first, review}}
	m := New(b, nil, "", nil, false)
	m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m.loading = false
	m.activeTab = tabCalendar
	m.calendarView = calendarViewSearch
	m.calendarSearchResults = b.events
	m.calendarSearchCursor = 1
	m.calendarSearchQuery = "Design"
	m.calendarEvents = b.events
	m.calendarFocus = calendarFocusMain
	m.Update(m.openCalendarDetail()())
	return m
}

func detailViewForTest(t *testing.T, m *Model) string {
	t.Helper()
	v := stripANSI(m.renderMainView())
	assertFitsWidth(t, m.windowWidth, v)
	assertFitsHeight(t, m.windowHeight, v)
	return v
}

func TestCalendarDetailScrollEndAndReturn(t *testing.T) {
	for _, size := range [][2]int{{80, 18}, {80, 24}, {120, 40}, {220, 24}, {220, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := calendarDetailSearchModel(t, size[0], size[1])
			top := detailViewForTest(t, m)
			requireHintSegments(t, top, "Design Review", "Sun May 24", "America/Los_Angeles", "Europe/London", "Lines 1", "PgUp/PgDn", "scroll")
			if strings.Contains(top, "Conflict") {
				t.Fatal("adjacent events and pending RSVPs are not conflicts")
			}
			m.Update(keyCode(tea.KeyEnd))
			end := detailViewForTest(t, m)
			requireHintSegments(t, end, "Design Review", "Sun May 24", "America/Los_Angeles", "Europe/London", "Accessibility notes")
			all := end
			for range 5 {
				m.Update(keyCode(tea.KeyPgUp))
				all += detailViewForTest(t, m)
			}
			requireHintSegments(t, all, "Agenda (application/pdf)", "popup 30m before", "Calendar:", "Scope:", "Organizer:")
			m.Update(keyCode(tea.KeyHome))
			requireHintSegments(t, detailViewForTest(t, m), "Lines 1", "Organizer:")
			m.Update(keyCode(tea.KeyEsc))
			if m.calendarDetailOpen || m.calendarSearchCursor != 1 || m.calendarSearchQuery != "Design" || m.calendarView != calendarViewSearch || m.selectedCalendarEvent().Title != "Design Review" {
				t.Fatal("Esc failed to restore the selected search hit")
			}
		})
	}
}

func TestCalendarDetailScrollLinePageHelpResize(t *testing.T) {
	m := calendarDetailSearchModel(t, 80, 18)
	original := stripANSI(m.renderCalendarDetailFullView())
	m.Update(keyCode(tea.KeyDown))
	down := stripANSI(m.renderCalendarDetailFullView())
	if original == down {
		t.Fatal("Down did not scroll")
	}
	m.Update(keyRunes("k"))
	if stripANSI(m.renderCalendarDetailFullView()) != original {
		t.Fatal("k failed to return to first line")
	}
	m.Update(keyCode(tea.KeyPgDown))
	page := stripANSI(m.renderCalendarDetailFullView())
	if page == down || page == original {
		t.Fatal("page did not move by multiple lines")
	}
	for _, q := range []string{"page", "scroll"} {
		m.Update(keyRunes("?"))
		m.Update(keyRunes("/"))
		m.Update(keyRunes(q))
		if !m.showHelp || strings.Contains(stripANSI(m.View().Content), "No Matches") {
			t.Fatalf("missing %s route in Help", q)
		}
		m.Update(keyCode(tea.KeyEsc))
		m.Update(keyCode(tea.KeyEsc))
		if m.showHelp || stripANSI(m.renderCalendarDetailFullView()) != page {
			t.Fatal("Help changed position")
		}
	}
	for range 2 {
		for _, size := range [][2]int{{220, 50}, {120, 40}, {80, 24}, {50, 15}, {80, 18}} {
			m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			if size[0] == 50 && !strings.Contains(stripANSI(m.View().Content), "Terminal too narrow") {
				t.Fatal("minimum guard missing")
			}
		}
		if stripANSI(m.renderCalendarDetailFullView()) != page {
			t.Fatal("resize changed detail position")
		}
	}
	m.Update(keyCtrl('u'))
	if stripANSI(m.renderCalendarDetailFullView()) != original {
		t.Fatal("Ctrl+U did not page up")
	}
	m.Update(keyCtrl('d'))
	if stripANSI(m.renderCalendarDetailFullView()) != page {
		t.Fatal("Ctrl+D did not page down")
	}
	m.Update(keyCode(tea.KeyEnd))
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 24})
	requireHintSegments(t, detailViewForTest(t, m), "Accessibility notes")
	m.Update(keyCode(tea.KeyEsc))
	m.Update(m.openCalendarDetail()())
	requireHintSegments(t, detailViewForTest(t, m), "Lines 1", "Organizer:")
}

func TestCalendarDetailScrollConflictAndLongMetadata(t *testing.T) {
	m := calendarDetailSearchModel(t, 80, 18)
	m.calendarEvents[0].Start = m.calendarDetail.Start
	m.calendarDetail.Attendees[0].Name = strings.Repeat("Long name ", 11) + "AttendeeTail"
	m.calendarDetail.Attachments[0].Title = strings.Repeat("Annual report ", 9) + "FileTail"
	m.calendarDetail.Description = "Check https://example.com/events first. " + strings.Repeat("review ", 20) + "NoteTail"
	m.calendarDetail.Title = strings.Repeat("Design ", 80) + "TitleTail"
	var body string
	for range 20 {
		v := detailViewForTest(t, m)
		requireHintSegments(t, v, "Design", "Sun May 24", "Conflict", "Design recap")
		body += v
		m.Update(keyCode(tea.KeyPgDown))
	}
	requireHintSegments(t, body, "AttendeeTail", "FileTail", "NoteTail", "TitleTail", "accepted", "application/pdf")
	if strings.Contains(body, "https://calendar.example") {
		t.Fatal("leaked attachment target")
	}
}

func TestCalendarDetailScrollProfiles(t *testing.T) {
	for _, profile := range []string{"default", "vim", "emacs"} {
		m := calendarDetailSearchModel(t, 80, 18)
		cfg := &config.Config{}
		cfg.Keyboard.Profile = profile
		m.keyboard = NewKeyboardResolver(cfg)
		m.Update(keyCode(tea.KeyEnd))
		requireHintSegments(t, detailViewForTest(t, m), "Accessibility notes")
		m.Update(keyCode(tea.KeyHome))
		requireHintSegments(t, detailViewForTest(t, m), "Organizer:")
	}
	m := calendarDetailSearchModel(t, 80, 18)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  calendar:\n    normal:\n      b: calendar.page_up\n      v: calendar.page_down\n      J: calendar.detail_end\n      K: calendar.detail_home\n")); err != nil {
		t.Fatal(err)
	}
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "b/v", "K/J")
	if !shortcutHelpSectionsContain(m.shortcutHelpSections(), "v", "page") {
		t.Fatal("missing remapped page in Help")
	}
	m.Update(keyRunes("v"))
	if strings.Contains(stripANSI(m.renderCalendarDetailFullView()), "Organizer:") {
		t.Fatal("remapped page down ignored")
	}
	m.Update(keyRunes("J"))
	requireHintSegments(t, detailViewForTest(t, m), "Accessibility notes")
	m.Update(keyRunes("K"))
	requireHintSegments(t, detailViewForTest(t, m), "Organizer:")
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyRunes("v"))
	if m.calendarSearchQuery != "Designv" {
		t.Fatal("custom page key stole search input")
	}
}

func TestCalendarDetailScrollDismissBeforeLoad(t *testing.T) {
	m := calendarDetailSearchModel(t, 80, 18)
	cmd := m.openCalendarDetail()
	m.Update(keyCode(tea.KeyEsc))
	m.Update(cmd())
	if m.calendarDetailOpen || m.calendarSearchCursor != 1 {
		t.Fatal("late detail response reopened the event after Esc")
	}
}

func TestCalendarDetailScrollSavedEventIdentity(t *testing.T) {
	m := calendarDetailSearchModel(t, 80, 18)
	m.Update(keyCode(tea.KeyEnd))
	event := *m.calendarDetail
	event.Title = "Edited design review"
	m.applySavedCalendarEvent(event)
	requireHintSegments(t, detailViewForTest(t, m), event.Title, "Accessibility notes")
	event.Title = "New event"
	event.Ref.EventID, event.Ref.LocalID = "new", ""
	event.Ref = event.Ref.WithDefaults()
	m.applySavedCalendarEvent(event)
	requireHintSegments(t, detailViewForTest(t, m), event.Title, "Lines 1–", "Organizer:")
}

func TestCalendarDetailScrollLongReminder(t *testing.T) {
	m := calendarDetailSearchModel(t, 80, 18)
	m.calendarDetail.Reminders[0].Method = strings.Repeat("notify ", 15) + "target"
	var detail string
	for range 4 {
		detail += detailViewForTest(t, m)
		m.Update(keyCode(tea.KeyPgDown))
	}
	requireHintSegments(t, detail, "target 30m before")
}
