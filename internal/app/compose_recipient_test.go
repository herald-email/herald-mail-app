package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func recipientModel(t *testing.T, field int, width, height int) *Model {
	t.Helper()
	m := makeSizedModel(t, width, height)
	m.Update(keyCtrl('n'))
	if field != composeFieldTo {
		key := 'c'
		if field == composeFieldBCC {
			key = 'b'
		}
		m.Update(tea.KeyPressMsg{Code: key, Mod: tea.ModCtrl | tea.ModAlt})
	}
	m.composeBody.SetValue("Draft text")
	m.Update(keyRune('m'))
	m.Update(keyRune('a'))
	if m.activeTab != tabCompose || m.composeField != field {
		t.Fatalf("expected Compose field %d, got tab=%d field=%d", field, m.activeTab, m.composeField)
	}
	result := m.searchContactsCmd()().(ContactSuggestionsMsg)
	result.Contacts = []models.ContactData{
		{DisplayName: "Mara Vale", Email: "mara@example.test"},
		{DisplayName: "Mara Vale", Email: "mara@example.org"},
		{DisplayName: "Mark", Email: "mark@example.test"},
		{DisplayName: "Marie", Email: "marie@example.test"},
		{DisplayName: strings.Repeat("Maria ", 18), Email: "maria@example.test"},
	}
	m.Update(result)
	return m
}

func TestComposeRecipientVisibleSelection(t *testing.T) {
	for _, tc := range []struct {
		name   string
		field  int
		accept rune
	}{
		{"To", composeFieldTo, tea.KeyTab},
		{"Cc", composeFieldCC, tea.KeyEnter},
		{"Bcc", composeFieldBCC, tea.KeyTab},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := recipientModel(t, tc.field, 80, 24)
			for i, candidate := range m.suggestions {
				if i > 0 {
					m.Update(keyCode(tea.KeyDown))
				}
				view := stripANSI(m.renderMainView())
				assertFitsHeight(t, 24, view)
				assertFitsWidth(t, 80, view)
				for _, want := range []string{candidate.Email, "Draft text", "Esc: back"} {
					if !strings.Contains(view, want) {
						t.Fatalf("missing %q with candidate %d selected:\n%s", want, i, view)
					}
				}
			}
			m.Update(keyCode(tea.KeyUp))
			if !strings.Contains(stripANSI(m.renderMainView()), "marie@example.test") {
				t.Fatal("moving back up must reveal the selected address")
			}
			m.Update(keyCode(tc.accept))
			fields := []string{m.composeTo.Value(), m.composeCC.Value(), m.composeBCC.Value()}
			if got := fields[tc.field]; got != "Marie <marie@example.test>, " || m.composeField != tc.field {
				t.Fatalf("accepted wrong address or changed focus: %q, field=%d", got, m.composeField)
			}
		})
	}
}

func TestComposeRecipientNoRoom(t *testing.T) {
	for _, tc := range []struct {
		name          string
		field, height int
	}{
		// The compact footer frees one extra line for a visible suggestion.
		{"To", composeFieldTo, 16},
		{"Cc", composeFieldCC, 19},
		{"Bcc", composeFieldBCC, 19},
	} {
		for _, key := range []tea.KeyPressMsg{keyCode(tea.KeyTab), keyCode(tea.KeyEnter)} {
			t.Run(tc.name+"/"+key.String(), func(t *testing.T) {
				m := recipientModel(t, tc.field, 80, tc.height)
				view := stripANSI(m.renderMainView())
				assertFitsHeight(t, tc.height, view)
				if strings.Contains(view, "mara@example.test") || !strings.Contains(view, "Draft text") {
					t.Fatalf("expected room only for the draft:\n%s", view)
				}
				m.Update(key)
				fields := []string{m.composeTo.Value(), m.composeCC.Value(), m.composeBCC.Value()}
				if got := fields[tc.field]; got != "ma" {
					t.Fatalf("%s accepted an invisible address %q", key.String(), got)
				}
				if key.Code == tea.KeyTab && m.composeField != composeFieldSubject {
					t.Fatalf("Tab left focus in field %d", m.composeField)
				}
			})
		}
	}
}

func TestComposeRecipientResize(t *testing.T) {
	m := recipientModel(t, composeFieldTo, 220, 50)
	for i := 0; i < 4; i++ {
		m.Update(keyCode(tea.KeyDown))
	}
	for _, size := range []tea.WindowSizeMsg{{Width: 220, Height: 50}, {Width: 80, Height: 24}, {Width: 50, Height: 15}, {Width: 80, Height: 24}} {
		m.Update(size)
		view := stripANSI(m.View().Content)
		if size.Width == 50 {
			if !strings.Contains(view, "Terminal too narrow") {
				t.Fatal("missing size guard")
			}
			continue
		}
		assertFitsWidth(t, size.Width, view)
		assertFitsHeight(t, size.Height, view)
		for _, want := range []string{"maria@example.test", "Draft text", "Esc: back"} {
			if !strings.Contains(view, want) {
				t.Fatalf("missing %q at %dx%d:\n%s", want, size.Width, size.Height, view)
			}
		}
	}
	m.Update(keyCode(tea.KeyEnter))
	if !strings.Contains(m.composeTo.Value(), "maria@example.test") {
		t.Fatalf("wrong recipient after resize: %q", m.composeTo.Value())
	}
}

func TestComposeRecipientCannotAcceptClippedAddress(t *testing.T) {
	m := recipientModel(t, composeFieldTo, 80, 24)
	longAddress := "ma" + strings.Repeat("x", 60) + "@example.test"
	m.Update(ContactSuggestionsMsg{Session: m.composeSession, Field: composeFieldTo, Query: "ma", Contacts: []models.ContactData{{Email: longAddress}}})
	view := stripANSI(m.renderMainView())
	assertFitsWidth(t, 80, view)
	m.Update(keyCode(tea.KeyTab))
	if m.composeTo.Value() != "ma" || m.composeField != composeFieldSubject {
		t.Fatalf("clipped address accepted or blocked Tab: %q, field=%d", m.composeTo.Value(), m.composeField)
	}
}

func TestComposeRecipientSwitchClearsMatches(t *testing.T) {
	m := recipientModel(t, composeFieldTo, 80, 24)
	m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl | tea.ModAlt})
	m.Update(keyCode(tea.KeyTab))
	if m.composeTo.Value() != "ma" || m.composeCC.Value() != "" || m.composeField != composeFieldSubject {
		t.Fatalf("To match followed focus to Cc: To=%q Cc=%q field=%d", m.composeTo.Value(), m.composeCC.Value(), m.composeField)
	}
}

func TestComposeRecipientDropsStaleResults(t *testing.T) {
	for _, change := range []string{"field", "query", "session", "closed"} {
		t.Run(change, func(t *testing.T) {
			m := recipientModel(t, composeFieldTo, 80, 24)
			m.Update(keyCode(tea.KeyEsc))
			pending := m.searchContactsCmd()
			switch change {
			case "field":
				m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl | tea.ModAlt})
				m.Update(keyRunes("ma"))
			case "query":
				m.Update(keyRune('r'))
			case "session":
				m.openBlankComposeFromCurrent()
				m.Update(keyRunes("ma"))
			case "closed":
				m.Update(keyCode(tea.KeyEsc))
			}
			late := pending().(ContactSuggestionsMsg)
			late.Contacts = []models.ContactData{{Email: "old@example.test"}}
			m.Update(late)
			if len(m.suggestions) != 0 {
				t.Fatalf("old result populated suggestions after %s changed", change)
			}
		})
	}
}

func TestComposeRecipientDelayedEmptyResultKeepsNewMatches(t *testing.T) {
	m := recipientModel(t, composeFieldTo, 80, 24)
	m.Update(keyCode(tea.KeyBackspace))
	pending := m.searchContactsCmd()
	m.Update(keyRune('a'))
	m.Update(ContactSuggestionsMsg{Session: m.composeSession, Field: composeFieldTo, Query: "ma", Contacts: []models.ContactData{{Email: "mara@example.test"}}})
	m.Update(pending())
	if !strings.Contains(stripANSI(m.renderMainView()), "mara@example.test") {
		t.Fatal("delayed empty result for a short prefix cleared the current matches")
	}
}
