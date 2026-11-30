package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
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
