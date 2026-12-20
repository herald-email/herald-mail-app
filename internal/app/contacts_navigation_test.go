package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func contactsNavigationModel(t *testing.T, width, height int) *Model {
	t.Helper()
	m := makeSizedModel(t, width, height)
	m.activeTab = tabContacts
	m.contactsList = []models.ContactData{
		{DisplayName: "Another contact", Email: "someone@example.test"},
		{DisplayName: "Northstar", Email: "billing@northstar.example"},
		{DisplayName: "Mina Park", Email: "mina@example.test"},
	}
	m.contactsFiltered = m.contactsList
	m.contactsIdx = 1
	return m
}

func TestContactsRecentMailKeyboard(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		for _, next := range []tea.KeyPressMsg{keyCode(tea.KeyTab), keyCode(tea.KeyF6), keyCode(tea.KeyRight)} {
			t.Run(fmt.Sprintf("%dx%d/%s", size[0], size[1], next.String()), func(t *testing.T) {
				m := contactsNavigationModel(t, size[0], size[1])
				m.Update(keyCode(tea.KeyEnter))
				if m.contactDetail == nil || m.contactDetail.DisplayName != "Northstar" {
					t.Fatal("Enter did not open Northstar")
				}
				m.contactDetailEmails = []*models.EmailData{{MessageID: "one", Subject: "Usage alert"}, {MessageID: "two", Subject: "Budget forecast"}}
				m.Update(next)
				view := stripANSI(m.View().Content)
				if !strings.Contains(view, "› Usage alert") || !strings.Contains(view, "Recent Emails") || !strings.Contains(view, "open email") {
					t.Fatalf("no visible focus on first message:\n%s", view)
				}
				m.Update(keyCode(tea.KeyDown))
				if m.contactsIdx != 1 || m.contactDetailIdx != 1 || !strings.Contains(stripANSI(m.View().Content), "› Budget forecast") {
					t.Fatal("Down should select Northstar's next message")
				}
				m.Update(keyCode(tea.KeyEnter))
				if m.contactPreviewEmail != m.contactDetailEmails[1] {
					t.Fatal("Enter should preview Northstar's second email")
				}
				m.Update(keyCode(tea.KeyEscape))
				if m.contactPreviewEmail != nil || m.contactDetailIdx != 1 || m.contactFocusPanel != 1 {
					t.Fatal("Esc should return to the same message")
				}
				m.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
				if m.contactFocusPanel != 0 || m.contactsIdx != 1 {
					t.Fatal("reverse cycle should return to the same person")
				}
				m.Update(keyCode(tea.KeyTab))
				if m.contactFocusPanel != 1 || m.contactDetailIdx != 1 {
					t.Fatal("switching back should retain message selection")
				}
				m.Update(keyCode(tea.KeyEscape))
				if m.contactDetail != nil || m.contactFocusPanel != 0 || m.contactsIdx != 1 {
					t.Fatal("Esc should close detail and preserve the person")
				}
			})
		}
	}
}

func TestContactsRecentMailEmptyAndLoading(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyTab))
	if !strings.Contains(stripANSI(m.View().Content), "Loading") {
		t.Fatal("missing loading indicator")
	}
	m.Update(m.loadContactDetail(*m.contactDetail)())
	view := stripANSI(m.View().Content)
	if !strings.Contains(view, "No recent emails") || strings.Contains(view, "open email") {
		t.Fatalf("expected an explicit empty history and no open action:\n%s", view)
	}
	m.Update(keyCode(tea.KeyDown))
	m.Update(keyCode(tea.KeyEnter))
	if m.contactsIdx != 1 || m.contactPreviewEmail != nil {
		t.Fatal("empty history should not move to another person or open a preview")
	}
	m.Update(keyCode(tea.KeyLeft))
	if m.contactFocusPanel != 0 {
		t.Fatal("Left should return to the contact list")
	}
}

func TestContactsRecentMailScroll(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	m.Update(keyCode(tea.KeyEnter))
	for i := 1; i <= 20; i++ {
		m.contactDetailEmails = append(m.contactDetailEmails, &models.EmailData{Subject: fmt.Sprintf("Message %02d", i)})
	}
	m.Update(keyCode(tea.KeyTab))
	for i := 1; i < 20; i++ {
		m.Update(keyCode(tea.KeyDown))
	}
	view := stripANSI(m.View().Content)
	if !strings.Contains(view, "› Message 20") || !strings.Contains(view, "Northstar") || !strings.Contains(view, "Recent Emails") {
		t.Fatalf("selected message lost at bottom:\n%s", view)
	}
	assertFitsHeight(t, 24, view)
}

func TestContactsRecentMailProfileAndSearchHints(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	if hints := stripANSI(m.renderKeyHints()); strings.Contains(hints, "?: semantic") || !strings.Contains(hints, "?: help") {
		t.Fatalf("ambiguous browse hints: %s", hints)
	}
	if err := m.keyboard.ApplyCustomKeymap([]byte(`
extends: default
bindings:
  global:
    normal:
      x: pane.next
  contacts:
    normal:
      z: pane.prev
      o: contacts.activate
      b: browse.back
      ";": help.search
`)); err != nil {
		t.Fatal(err)
	}
	m.Update(keyRunes("o"))
	m.contactDetailEmails = []*models.EmailData{{Subject: "Hello"}}
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "x: recent") {
		t.Fatalf("wrong custom pane hint: %s", hints)
	}
	m.Update(keyRunes("x"))
	if m.contactFocusPanel != 1 || !strings.Contains(stripANSI(m.renderKeyHints()), "o: open email") {
		t.Fatal("global pane binding or custom open hint ignored")
	}
	m.Update(keyRunes("z"))
	if m.contactFocusPanel != 0 {
		t.Fatal("local previous pane binding ignored")
	}
	m.Update(keyRunes("b"))
	if m.contactDetail != nil {
		t.Fatal("custom back ignored")
	}
	m.Update(keyRunes(";"))
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "semantic") || strings.Contains(hints, "q: quit") {
		t.Fatalf("missing search guidance: %s", hints)
	}
	m.Update(keyRunes("?"))
	m.Update(keyRunes("q"))
	if m.contactSearchMode != "semantic" || m.contactSearch != "q" {
		t.Fatal("semantic text input not preserved")
	}
}

func TestContactsRecentMailFilteredSelection(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	m.Update(keyRunes("/"))
	for _, r := range "north" {
		m.Update(keyRune(r))
	}
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyCode(tea.KeyEscape))
	if m.contactDetail != nil || len(m.contactsFiltered) != 1 || m.contactsFiltered[0].DisplayName != "Northstar" {
		t.Fatal("closing details should preserve the confirmed filter")
	}
	m.Update(keyCode(tea.KeyEscape))
	if len(m.contactsFiltered) != len(m.contactsList) {
		t.Fatal("Esc in the list should clear the filter")
	}
}

func TestContactsRecentMailClosedPane(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	x, y := contactsPreviewContentPointForTest(t, m, 0, 1)
	m.Update(mouseWheelDown(x, y))
	m.Update(keyCode(tea.KeyEnter))
	if m.contactDetail == nil || m.contactDetail.DisplayName != "Northstar" {
		t.Fatal("an empty pane stole focus and blocked Enter")
	}
	old := m.contactDetail.Email
	m.Update(keyCode(tea.KeyDown))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(ContactDetailLoadedMsg{Email: old, Emails: []*models.EmailData{{Subject: "Old email"}}})
	if m.contactDetail == nil || m.contactDetail.DisplayName != "Mina Park" || len(m.contactDetailEmails) != 0 {
		t.Fatal("late results replaced the new contact's history")
	}
	m.Update(ContactDetailLoadedMsg{Email: m.contactDetail.Email, Err: fmt.Errorf("unavailable")})
	if !strings.Contains(stripANSI(m.View().Content), "Could not load recent emails") {
		t.Fatal("failed lookups should display an error")
	}
}

func TestContactsRecentMailLateBody(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	m.Update(keyCode(tea.KeyEnter))
	first := &models.EmailData{MessageID: "one", Subject: "Usage alert"}
	second := &models.EmailData{MessageID: "two", Subject: "Budget forecast"}
	m.Update(ContactDetailLoadedMsg{Email: m.contactDetail.Email, Emails: []*models.EmailData{first, second}})
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyDown))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageRef: first.MessageRef(), MessageID: first.MessageID, Body: &models.EmailBody{TextPlain: "First body"}})
	if !m.contactPreviewLoading || m.contactPreviewBody != nil {
		t.Fatal("a late response filled in the wrong email body")
	}
	body := &models.EmailBody{TextPlain: "Second body"}
	m.Update(EmailBodyMsg{MessageRef: second.MessageRef(), MessageID: second.MessageID, Body: body})
	if m.contactPreviewBody != body || m.contactPreviewLoading {
		t.Fatal("the selected email did not receive its body")
	}
}
