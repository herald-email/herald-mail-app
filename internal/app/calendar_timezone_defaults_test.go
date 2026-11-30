package app

import (
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestCalendarCreateDoesNotInventComparisonZones(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	if got := m.calendarEdit.Draft.AlternateTimeZones; len(got) != 0 {
		t.Fatalf("new event comparison zones = %v, want none until chosen", got)
	}
	preview := m.renderCalendarEditPreview(120)
	if strings.Contains(preview, "Asia/Tokyo") || strings.Contains(preview, "Europe/London") {
		t.Fatalf("new event preview includes unrelated comparison zones: %s", preview)
	}
}

func TestCalendarCreateUsesSelectedCalendarTimeZone(t *testing.T) {
	m, b := newCalendarCreateUXModelForTest(t)
	collection := b.collections[0]
	collection.TimeZone = "America/New_York"
	m.setCalendarCollections([]models.CalendarCollection{collection})
	m.openCalendarCreate()
	if got := m.calendarEdit.Draft.StartTimeZone; got != "America/New_York" {
		t.Fatalf("new event start timezone = %q, want selected calendar America/New_York", got)
	}
	if got := m.calendarEdit.Draft.EndTimeZone; got != "America/New_York" {
		t.Fatalf("new event end timezone = %q, want selected calendar America/New_York", got)
	}
}

func TestCalendarDefaultPreviewShowsOnePrimaryRange(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.calendarEdit.Draft.Title = "New event"
	m.calendarEdit.Draft.AlternateTimeZones = nil
	preview := m.renderCalendarEditPreview(160)
	if strings.Contains(preview, "Local time") || strings.Contains(preview, "Alt TZ rows") {
		t.Fatalf("default preview still shows comparison table: %s", preview)
	}
}

func TestCalendarEditPreservesExplicitZones(t *testing.T) {
	start := time.Date(2026, 12, 1, 18, 0, 0, 0, time.UTC)
	event := models.CalendarEvent{Title: "Flight", Start: start, End: start.Add(12 * time.Hour), TimeZone: "America/Los_Angeles", StartTimeZone: "America/Los_Angeles", EndTimeZone: "Asia/Tokyo", AlternateTimeZones: []string{"Europe/London"}}
	draft := models.NewCalendarEventEditDraft(event)
	saved, err := draft.Apply(event)
	if err != nil {
		t.Fatal(err)
	}
	if saved.StartTimeZone != event.StartTimeZone || saved.EndTimeZone != event.EndTimeZone || len(saved.AlternateTimeZones) != 1 || saved.AlternateTimeZones[0] != "Europe/London" || !saved.Start.Equal(start) || !saved.End.Equal(event.End) {
		t.Fatalf("explicit event timezone choices changed: %#v", saved)
	}
}

func TestCalendarCreateCalendarSwitchDefaultsAndExplicitZones(t *testing.T) {
	for _, explicit := range []bool{false, true} {
		t.Run(map[bool]string{false: "default", true: "explicit"}[explicit], func(t *testing.T) {
			m, b := newCalendarCreateUXModelForTest(t)
			collection := b.collections[0]
			collection.TimeZone = "Europe/Paris"
			m.setCalendarCollections([]models.CalendarCollection{collection})
			if explicit {
				m.setCalendarEditFieldValueFor(calendarEditFieldStartTimeZone, "Asia/Tokyo")
				m.setCalendarEditFieldValueFor(calendarEditFieldEndTimeZone, "America/Los_Angeles")
			}
			before := m.calendarEdit.Draft.StartText
			m.calendarEdit.PickerCursor = 0
			m.applyCalendarEditCalendarSelection()
			want := "Europe/Paris"
			if explicit {
				want = "Asia/Tokyo"
			}
			if got := m.calendarEdit.Draft.StartTimeZone; got != want {
				t.Fatalf("start timezone = %q, want %q", got, want)
			}
			if m.calendarEdit.Draft.StartText != before {
				t.Fatal("calendar switch changed chosen wall-clock slot")
			}
			if explicit && m.calendarEdit.Draft.EndTimeZone != "America/Los_Angeles" {
				t.Fatal("lost deliberate end zone")
			}
		})
	}
}

func TestCalendarDetailHasOnePrimaryRangeWithoutComparisons(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	event := m.calendarEdit.Base
	event.Title = "Team meeting"
	event.AlternateTimeZones = nil
	m.calendarEdit.Active = false
	m.calendarDetail = &event
	m.calendarDetailOpen = true
	detail := m.renderCalendarEventDetailWithHeader(160, 40, true, "Event")
	if strings.Contains(detail, "Local:") || strings.Contains(detail, "Event TZ:") {
		t.Fatalf("detail repeats primary range: %s", detail)
	}
}

func TestCalendarCreationZoneInvalidMetadataUsesLocal(t *testing.T) {
	for _, value := range []string{"", "Invalid/Zone"} {
		zone, loc := calendarCreationZone(models.CalendarCollection{TimeZone: value})
		if loc != time.Local || zone != time.Local.String() {
			t.Fatalf("fallback = %q, %v", zone, loc)
		}
	}
}

func TestCalendarLocalZoneFieldNamesOffset(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.calendarEdit.Draft.StartTimeZone = "Local"
	m.calendarEdit.Draft.EndTimeZone = "Local"
	rendered := stripANSI(m.renderCalendarEventEdit(80, 40))
	if !strings.Contains(rendered, "Local (") || !strings.Contains(rendered, "UTC") {
		t.Fatalf("local fallback lacks named zone and offset: %s", rendered)
	}
}

func TestCalendarPrimaryRangePutsTimeBeforeLongZone(t *testing.T) {
	loc, err := time.LoadLocation("America/Argentina/Buenos_Aires")
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 12, 1, 9, 0, 0, 0, loc)
	event := models.CalendarEvent{Start: start, End: start.Add(time.Hour), TimeZone: loc.String()}
	got := calendarPrimaryTimeRange(event)
	if !strings.HasPrefix(got, "Tue Dec 1 09:00") {
		t.Fatalf("primary range hides time behind zone: %q", got)
	}
}

func TestCalendarCreateKeepsChosenDateAcrossCalendarZones(t *testing.T) {
	for _, date := range []time.Time{time.Date(2027, 3, 14, 0, 0, 0, 0, time.Local), time.Date(2027, 11, 7, 0, 0, 0, 0, time.Local)} {
		m, b := newCalendarCreateUXModelForTest(t)
		collection := b.collections[0]
		collection.TimeZone = "America/New_York"
		m.setCalendarCollections([]models.CalendarCollection{collection})
		m.calendarView = calendarViewDay
		m.calendarDay = date
		m.openCalendarCreate()
		start, end := m.calendarEdit.Base.Start, m.calendarEdit.Base.End
		if start.Format("2006-01-02") != date.Format("2006-01-02") || start.Location().String() != "America/New_York" || end.Sub(start) != 30*time.Minute {
			t.Fatalf("creation changed chosen day or duration: %s to %s", start, end)
		}
		draft := m.calendarEdit.Draft
		draft.Title = "DST day"
		saved, err := draft.Apply(m.calendarEdit.Base)
		if err != nil {
			t.Fatal(err)
		}
		if !saved.Start.Equal(start) || !saved.End.Equal(end) {
			t.Fatalf("DST-day round trip changed instants: %#v", saved)
		}
	}
}

func TestCalendarComparisonZonesAreExplicitAndRemovable(t *testing.T) {
	m, _ := newCalendarCreateUXModelForTest(t)
	m.calendarEdit.Draft.Title = "Meeting"
	before := m.calendarEdit.Draft.StartTimeZone
	m.toggleCalendarEditAlternateTimeZone("Asia/Tokyo")
	if !strings.Contains(m.renderCalendarEditPreview(160), "Asia/Tokyo") {
		t.Fatal("chosen comparison not shown")
	}
	if m.calendarEdit.Draft.StartTimeZone != before {
		t.Fatal("comparison changed saved start zone")
	}
	m.toggleCalendarEditAlternateTimeZone("Asia/Tokyo")
	if strings.Contains(m.renderCalendarEditPreview(160), "Asia/Tokyo") {
		t.Fatal("removed comparison still shown")
	}
}
