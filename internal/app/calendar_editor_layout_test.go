package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCalendarEditorFocusedFieldVisibleAtStandardSize(t *testing.T) {
	labels := map[calendarEditField]string{calendarEditFieldCalendar: "Calendar", calendarEditFieldTitle: "Title", calendarEditFieldLocation: "Location", calendarEditFieldStart: "Start", calendarEditFieldStartTimeZone: "Start TZ", calendarEditFieldEnd: "End", calendarEditFieldEndTimeZone: "End TZ", calendarEditFieldAlternateTimeZones: "Compare TZs", calendarEditFieldAllDay: "All day", calendarEditFieldAttendees: "Attendees", calendarEditFieldRecurrence: "Recurrence", calendarEditFieldReminders: "Reminders", calendarEditFieldDescription: "Notes"}
	for _, theme := range []string{"inherited", "herald-dark", "herald-light"} {
		m, _ := newCalendarCreateUXModelForTest(t)
		m.theme = ThemeByName(theme)
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		for field, label := range labels {
			m.focusCalendarEditField(field)
			got := stripANSI(m.renderMainView())
			if !strings.Contains(got, "> "+label+":") {
				t.Errorf("%s hides focused %s at 80×24: %s", theme, label, got)
			}
		}
	}
}

func TestCalendarEditorOptionalFieldsDiscloseWithoutDataLoss(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.calendarEdit.Draft.AttendeesText = "guest@example.com"
	m.calendarEdit.Draft.AlternateTimeZones = []string{"Asia/Tokyo"}
	got := stripANSI(m.renderCalendarEventEdit(100, 45))
	if strings.Contains(got, "Compare TZs:") || strings.Contains(got, "Attendees:") {
		t.Fatal("optional fields compete with essentials before focus")
	}
	m.focusCalendarEditField(calendarEditFieldAlternateTimeZones)
	if got = stripANSI(m.renderCalendarEventEdit(100, 45)); !strings.Contains(got, "Compare TZs:") {
		t.Fatal("timezone controls not revealed on focus")
	}
	if m.calendarEdit.Draft.AttendeesText != "guest@example.com" || len(m.calendarEdit.Draft.AlternateTimeZones) != 1 {
		t.Fatal("disclosure changed draft values")
	}
}

func TestStandardThemePairOwnsScreenSurface(t *testing.T) {
	for _, name := range []string{"herald-dark", "herald-light"} {
		theme := ThemeByName(name)
		if theme.Text.Primary.Background == nil {
			t.Errorf("%s depends on the terminal background despite fixed foreground", name)
		}
	}
	if ThemeByName("inherited").Text.Primary.Background != nil {
		t.Fatal("inherited no longer adapts to terminal")
	}
}

func TestCalendarEditorLongFocusedValueKeepsCursorEndVisible(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	input := m.calendarEdit.Inputs[calendarEditFieldTitle]
	input.SetValue(strings.Repeat("long title ", 20) + "TAIL")
	input.CursorEnd()
	m.calendarEdit.Inputs[calendarEditFieldTitle] = input
	if got := stripANSI(m.renderCalendarEditField("Title", calendarEditFieldTitle, "", 76)); !strings.Contains(got, "TAIL") {
		t.Fatalf("focused value hides cursor end: %s", got)
	}
}

func TestCalendarEditorTabRevealsEveryFieldAndPicker(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	seen := map[calendarEditField]bool{}
	for range calendarEditFields {
		field := m.calendarEdit.Field
		seen[field] = true
		label := ""
		for _, section := range m.calendarEditorSections() {
			for _, row := range section.fields {
				if row.field == field {
					label = row.label
				}
			}
		}
		if got := stripANSI(m.renderMainView()); !strings.Contains(got, "> "+label+":") {
			t.Fatalf("Tab focused invisible field %s: %s", label, got)
		}
		m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	if len(seen) != len(calendarEditFields) {
		t.Fatalf("Tab only reached %d fields", len(seen))
	}
	m.focusCalendarEditField(calendarEditFieldStartTimeZone)
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEnter})
	got := stripANSI(m.renderMainView())
	if !strings.Contains(got, "Timezone picker") || !strings.Contains(got, "> Local") {
		t.Fatalf("focused picker is clipped: %s", got)
	}
}

func TestCalendarEditorNotesCursorVisibleAtStandardSize(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.calendarEdit.DescriptionInput.SetValue(strings.Repeat("long notes ", 30) + "NOTES_TAIL")
	m.calendarEdit.DescriptionInput.CursorEnd()
	m.focusCalendarEditField(calendarEditFieldDescription)
	beforeValue, beforeColumn := m.calendarEdit.DescriptionInput.Value(), m.calendarEdit.DescriptionInput.Column()
	if got := stripANSI(m.renderMainView()); !strings.Contains(got, "NOTES_TAIL") {
		t.Fatalf("notes cursor end hidden: %s", got)
	}
	if m.calendarEdit.DescriptionInput.Value() != beforeValue || m.calendarEdit.DescriptionInput.Column() != beforeColumn {
		t.Fatal("rendering changed notes text or cursor")
	}
}

func TestCalendarEditorConflictVisibleWhileTyping(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keyRunes("1"))
	m.Update(keyRunes("q"))
	m.Update(keyRunes(" "))
	if !strings.HasPrefix(m.calendarEdit.Draft.Title, "1q") || m.calendarEdit.Draft.AllDay {
		t.Fatalf("expected literal title, got %q", m.calendarEdit.Draft.Title)
	}
	event, err := m.calendarEdit.Draft.Apply(m.calendarEdit.Base)
	if err != nil {
		t.Fatal(err)
	}
	event.Ref.LocalID = "other"
	event.Title = "Lunch"
	m.calendarEvents = []models.CalendarEvent{event}
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, field := range []calendarEditField{calendarEditFieldTitle, calendarEditFieldAttendees} {
			m.focusCalendarEditField(field)
			view := stripANSI(m.renderMainView())
			if !strings.Contains(view, "Overlaps Lunch") || strings.Contains(view, "No validation issues") {
				t.Errorf("missing conflict at %v in field %v", size, field)
			}
			hints := stripANSI(m.renderKeyHints())
			for _, inactive := range []string{"space: all day", ": tabs", "q: quit", "m: mouse"} {
				if strings.Contains(hints, inactive) {
					t.Errorf("inactive hint %q in %s", inactive, hints)
				}
			}
			assertFitsHeight(t, size[1], view)
		}
	}
	m.focusCalendarEditField(calendarEditFieldAllDay)
	if !strings.Contains(stripANSI(m.renderKeyHints()), "space: all day") {
		t.Fatal("missing all-day toggle")
	}
	m.calendarEdit.Error = "Invalid time"
	if got := stripANSI(m.renderCalendarEditValidationStatus(70)); !strings.Contains(got, "Invalid time") || strings.Contains(got, "Overlaps") {
		t.Fatalf("validation must take priority: %q", got)
	}
	m.calendarEdit.Error = ""
	m.calendarEvents = nil
	if got := stripANSI(m.renderCalendarEditValidationStatus(70)); !strings.Contains(got, "No validation issues") {
		t.Fatalf("stale conflict: %q", got)
	}
}
