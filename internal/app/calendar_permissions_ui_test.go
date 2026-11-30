package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
)

func TestCalendarReadOnlyDoesNotOfferOrOpenMutations(t *testing.T) {
	for _, role := range []string{"reader", "freeBusyReader"} {
		m, _ := calendarSelectionModel(t)
		m.calendarDetailOpen = true
		m.calendarCollections[0].AccessRole = role
		m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
		detail := stripANSI(m.renderCalendarEventDetail(80, 45, true))
		if !strings.Contains(detail, "Read-only calendar") || strings.Contains(detail, "edit event") {
			t.Errorf("misleading read-only detail: %s", detail)
		}
		hints := stripANSI(m.renderKeyHints())
		if strings.Contains(hints, ": edit") || strings.Contains(hints, ": delete") {
			t.Errorf("read-only mutation hints: %s", hints)
		}
		m.openCalendarEdit()
		if m.calendarEdit.Active || !strings.Contains(m.calendarStatus, "Read-only") {
			t.Error("read-only edit opened or lacked explanation")
		}
		m.openCalendarDelete()
		if m.calendarDelete.Active {
			t.Error("read-only delete opened")
		}
	}
}

func TestCalendarEditorExplainsGoogleSaveEffects(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.cfg = &config.Config{Sources: []config.SourceConfig{{ID: string(m.calendarEdit.Ref.SourceID), Kind: string(models.SourceKindCalendar), Provider: "google_calendar"}}}
	got := stripANSI(m.renderCalendarEventEdit(100, 60))
	for _, want := range []string{"Save to Google", "Guest email updates are disabled"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q: %s", want, got)
		}
	}
	for _, bad := range []string{"provider save-through", "cache after success"} {
		if strings.Contains(got, bad) {
			t.Errorf("storage jargon: %s", got)
		}
	}
}

func TestCalendarPermissionChangeKeepsUnsavedDraft(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.calendarEdit.Draft.Title = "Unsaved work"
	m.calendarCollections[0].AccessRole = "reader"
	if cmd := m.saveCalendarEdit(); cmd != nil || m.calendarEdit.Saving {
		t.Fatal("save started after known permission change")
	}
	if m.calendarEdit.Draft.Title != "Unsaved work" || !m.calendarEdit.Active {
		t.Fatal("unsaved work lost")
	}
}

func TestCalendarWritableAndUnknownPermissionsRetainEdit(t *testing.T) {
	for _, role := range []string{"owner", "writer", ""} {
		m, _ := calendarSelectionModel(t)
		m.calendarDetailOpen = true
		m.calendarCollections[0].AccessRole = role
		m.openCalendarEdit()
		if !m.calendarEdit.Active {
			t.Fatalf("%q calendar lost edit", role)
		}
	}
	m, _ := calendarSelectionModel(t)
	m.calendarDetailOpen = true
	m.calendarCollections = nil
	m.openCalendarEdit()
	if !m.calendarEdit.Active {
		t.Fatal("unknown metadata no longer defers to backend")
	}
}

func TestCalendarReadOnlyModifierActionsAndDeleteRecheck(t *testing.T) {
	m, _ := calendarSelectionModel(t)
	m.calendarDetailOpen = true
	m.openCalendarDelete()
	if !m.calendarDelete.Active {
		t.Fatal("writable delete unavailable")
	}
	m.calendarCollections[0].AccessRole = "reader"
	if cmd := m.deleteCalendarEvent(); cmd != nil || m.calendarDelete.Deleting {
		t.Fatal("delete started after permission change")
	}
	m.calendarDelete.Active = false
	for _, action := range m.activeModifierActions(ChromeState{}, "") {
		if action.Desc == "edit" || action.Desc == "delete" {
			t.Fatalf("unavailable modifier action: %#v", action)
		}
	}
}

func TestCalendarSaveResultAndNotificationCopyUseActualSource(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	ref := m.calendarEdit.Ref
	if got := m.calendarGuestUpdateHint(ref); strings.Contains(got, "Demo") {
		t.Fatal("source name incorrectly implies demo mode")
	}
	m.cfg = &config.Config{Sources: []config.SourceConfig{{ID: string(ref.SourceID), Kind: string(models.SourceKindCalendar), Provider: "google_calendar"}}}
	m.Update(CalendarEventSavedMsg{Ref: ref, Event: &m.calendarEdit.Base})
	if m.calendarStatus != "Saved to Google" {
		t.Fatalf("save result: %q", m.calendarStatus)
	}
}
