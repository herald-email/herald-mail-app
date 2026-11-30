package app

import (
	"github.com/herald-email/herald-mail-app/internal/models"
)

// Unknown collection permissions remain subject to the backend's authoritative
// checks. Known read-only access is explained before opening a mutation flow.
func (m *Model) calendarMutationRestriction(ref models.EventRef) string {
	for _, collection := range m.calendarCollections {
		if calendarCollectionRefKey(collection.Ref) == calendarEventRefCollectionKey(ref.WithDefaults()) && !models.CalendarCollectionWritableForMutation(collection) {
			return "Read-only calendar"
		}
	}
	return ""
}

func (m *Model) calendarSelectedEventEditable() bool {
	event := m.calendarContextEvent()
	if event == nil {
		return false
	}
	_, available := m.calendarMutationBackend()
	return available && m.calendarMutationRestriction(event.Ref) == ""
}

func (m *Model) calendarMutationHint(command, label string) string {
	if !m.calendarSelectedEventEditable() {
		return ""
	}
	return m.commandHint("calendar", command, label)
}

func (m *Model) calendarSaveDestination(ref models.EventRef) string {
	if m.cfg != nil {
		for _, source := range m.cfg.NormalizedSources() {
			if source.Kind == string(models.SourceKindCalendar) && models.NormalizeSourceID(models.SourceID(source.ID), models.DefaultCalendarSourceID) == ref.WithDefaults().SourceID {
				if source.Provider == "google_calendar" {
					return "Google"
				}
			}
		}
	}
	return "calendar"
}

func (m *Model) calendarGuestUpdateHint(ref models.EventRef) string {
	if m.calendarSaveDestination(ref) == "Google" {
		return "Guest email updates are disabled"
	}
	if m.demoMode {
		return "Demo only; no invitations sent"
	}
	return "Guest notifications follow your calendar server's settings"
}
