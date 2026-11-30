package app

import (
	"fmt"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type calendarEditorFieldRow struct {
	label string
	field calendarEditField
	value string
}
type calendarEditorSection struct {
	title, summary string
	fields         []calendarEditorFieldRow
}

func (m *Model) calendarEditorSections() []calendarEditorSection {
	d := m.calendarEdit.Draft
	return []calendarEditorSection{
		{"Essentials", "", []calendarEditorFieldRow{
			{"Calendar", calendarEditFieldCalendar, m.calendarEditCalendarLabel()},
			{"Title", calendarEditFieldTitle, d.Title}, {"Location", calendarEditFieldLocation, d.Location},
			{"Start", calendarEditFieldStart, d.StartText}, {"End", calendarEditFieldEnd, d.EndText},
			{"All day", calendarEditFieldAllDay, m.calendarEditAllDayLabel()},
		}},
		{"Time zones", fmt.Sprintf("%s · %d comparisons", calendarEditorZoneLabel(d.StartTimeZone, d.StartText), len(d.AlternateTimeZones)), []calendarEditorFieldRow{
			{"Start TZ", calendarEditFieldStartTimeZone, calendarEditorZoneLabel(d.StartTimeZone, d.StartText)},
			{"End TZ", calendarEditFieldEndTimeZone, calendarEditorZoneLabel(d.EndTimeZone, d.EndText)},
			{"Compare TZs", calendarEditFieldAlternateTimeZones, firstNonEmptyString(strings.Join(d.AlternateTimeZones, ", "), "None (Enter to add)")},
		}},
		{"People & Rules", firstNonEmptyString(d.AttendeesText, "No guests") + " · " + calendarEditRecurrencePreview(d), []calendarEditorFieldRow{
			{"Attendees", calendarEditFieldAttendees, d.AttendeesText}, {"Recurrence", calendarEditFieldRecurrence, d.RecurrenceText}, {"Reminders", calendarEditFieldReminders, d.RemindersText},
		}},
		{"Notes", firstNonEmptyString(calendarEditSingleLine(calendarRenderedNotes(d.Description)), "None"), []calendarEditorFieldRow{{"Notes", calendarEditFieldDescription, d.Description}}},
	}
}

func (m *Model) renderCalendarEventEdit(width, height int) string {
	width = max(12, width)
	state := m.calendarEdit
	title := "Event Edit"
	if state.Create {
		title = "Create Event"
	}
	subtitle := "Save to " + m.calendarSaveDestination(state.Draft.Ref)
	if state.Dirty {
		subtitle += " · unsaved"
	}
	if state.Saving {
		subtitle = "Saving calendar event..."
	}
	header := []string{m.theme.Text.Primary.Style().Bold(true).Render(title), m.theme.Text.Dim.Style().Render(calendarFit(subtitle, width)), m.theme.Text.Primary.Style().Render(calendarFit("Ctrl+S: Save · "+m.calendarGuestUpdateHint(state.Draft.Ref), width))}
	if hint := m.calendarEditFocusedFieldHint(); hint != "" {
		header = append(header, m.theme.Severity.Info.Style().Render(calendarFit(hint, width)))
	}
	header = append(header, "")
	leftW, rightW := width, 0
	if width >= 120 {
		leftW = width*58/100 - 1
		rightW = width - leftW - panelGapWidth
	}
	var fields []string
	focusRow := 0
	for i, section := range m.calendarEditorSections() {
		expanded := i == 0
		for _, row := range section.fields {
			if row.field == state.Field {
				expanded = true
			}
		}
		if !expanded {
			fields = append(fields, m.renderCalendarEditSectionTitle("› "+section.title+" · "+section.summary, leftW))
			continue
		}
		fields = append(fields, m.renderCalendarEditSectionTitle(section.title, leftW))
		for _, row := range section.fields {
			if row.field == state.Field {
				focusRow = len(fields)
			}
			if row.field == calendarEditFieldDescription && row.field == state.Field {
				fields = append(fields, m.renderCalendarEditSectionTitle("> Notes:", leftW))
				fields = append(fields, strings.Split(m.renderCalendarNotesInput(leftW), "\n")...)
			} else {
				fields = append(fields, m.renderCalendarEditField(row.label, row.field, row.value, leftW))
			}
			if row.field == state.Field {
				if picker := m.renderCalendarEditPicker(leftW); picker != "" {
					fields = append(fields, strings.Split(picker, "\n")...)
				}
				if suggestions := m.renderCalendarEditContactSuggestions(leftW); suggestions != "" {
					fields = append(fields, strings.Split(suggestions, "\n")...)
				}
			}
		}
	}
	hint := m.calendarEditFooterHint(state)
	footer := []string{m.renderCalendarEditValidationStatus(width), m.theme.Text.Dim.Style().Render(calendarFit(hint, width))}
	bodyH := max(1, height-len(header)-len(footer))
	// Keep the selected picker option visible along with its owning field.
	anchor := focusRow
	if state.Field == calendarEditFieldDescription {
		anchor += 3
	}
	if state.PickerMode != calendarEditPickerNone || len(state.ContactSuggestions) > 0 {
		for i := focusRow + 1; i < len(fields); i++ {
			if strings.HasPrefix(strings.TrimSpace(ansi.Strip(fields[i])), "> ") {
				anchor = i
				break
			}
		}
	}
	offset := max(0, anchor-bodyH+2)
	offset = min(offset, focusRow)
	end := min(len(fields), offset+bodyH)
	visible := fitPanelContentHeight(strings.Join(fields[offset:end], "\n"), bodyH)
	if rightW > 0 {
		preview := m.renderCalendarEditPreviewBox(m.renderCalendarEditPreview(max(12, rightW-2)), rightW)
		visible = lipgloss.JoinHorizontal(lipgloss.Top, visible, panelGap, fitPanelContentHeight(preview, bodyH))
	}
	lines := append(header, strings.Split(visible, "\n")...)
	lines = append(lines, footer...)
	return fitPanelContentHeight(strings.Join(lines, "\n"), height)
}

func (m *Model) renderCalendarNotesInput(width int) string {
	input := m.calendarEdit.DescriptionInput
	input.Prompt = "│ "
	input.ShowLineNumbers = false
	styles := input.Styles()
	styles.Focused.Base = m.theme.Text.Primary.Style()
	styles.Focused.Text = m.theme.Text.Primary.Style()
	styles.Focused.CursorLine = m.theme.Focus.SelectionActive.Style()
	styles.Focused.Prompt = m.theme.Focus.PanelBorderFocused.Style()
	styles.Focused.EndOfBuffer = m.theme.Text.Dim.Style()
	styles.Cursor.Color = m.theme.Severity.Info.Foreground
	input.SetStyles(styles)
	input.SetWidth(width)
	input.SetHeight(3)
	// Reflow the viewport before positioning the cursor after a resize. A nil
	// update changes no text; retaining geometry also keeps wrapped-line arrows
	// consistent with the rendered editor.
	input, _ = input.Update(nil)
	m.calendarEdit.DescriptionInput = input
	return input.View()
}
