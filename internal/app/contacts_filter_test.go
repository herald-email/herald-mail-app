package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/demo"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func typeContactQuery(m *Model, query string) {
	m.Update(keyRunes("/"))
	for _, r := range query {
		m.Update(keyRune(r))
	}
}

func TestContactsFilterZeroRecovery(t *testing.T) {
	for _, h := range []int{18, 24} {
		for _, query := range []string{"ZZZXX", "Park?"} {
			t.Run(fmt.Sprintf("80x%d/%s", h, query), func(t *testing.T) {
				m := contactsNavigationModel(t, 80, h)
				typeContactQuery(m, query)
				requireHintSegments(t, contactScreen(t, m), "Keyword", "/"+query, "0 matches", "F12: help", "esc: clear")
				if m.showHelp {
					t.Fatal("trailing question mark opened Help")
				}
				m.Update(keyCode(tea.KeyEnter))
				for range 2 {
					screen := contactScreen(t, m)
					requireHintSegments(t, screen, "Keyword", "/"+query, "0 matches", "esc: clear filter", "?: help", "/: new search")
					for _, stale := range []string{"Select a contact", "No contacts", "enter: detail", "e: enrich", ": nav", "recent emails"} {
						if strings.Contains(screen, stale) {
							t.Fatalf("stale %q in zero matches:\n%s", stale, screen)
						}
					}
					for _, key := range []tea.KeyPressMsg{keyCode(tea.KeyEnter), keyCode(tea.KeyTab), keyCode(tea.KeyRight), keyCode(tea.KeyDown), keyRunes("e")} {
						_, cmd := m.handleKeyMsg(key)
						if cmd != nil || m.contactDetail != nil || m.contactFocusPanel != 0 {
							t.Fatalf("zero list accepted %s", key.String())
						}
					}
					m.Update(keyRunes("?"))
					requireHintSegments(t, contactScreen(t, m), "clear filter")
					if shortcutHelpSectionsContain(m.shortcutHelpSections(), "Enter", "open contact detail") {
						t.Fatal("Help offers a missing result")
					}
					m.Update(keyCode(tea.KeyEsc))
					m.Update(keyRunes("1"))
					m.Update(keyRunes("2"))
					m.Update(ContactsLoadedMsg{Contacts: m.contactsList})
				}
				m.Update(keyCode(tea.KeyEsc))
				requireHintSegments(t, contactScreen(t, m), "Contacts (3)", "Mina Park", "enter: detail")
				if m.contactSearch != "" || len(m.contactsFiltered) != 3 {
					t.Fatal("Esc did not restore all contacts")
				}
			})
		}
	}
}

func TestContactsFilterSemanticIdentity(t *testing.T) {
	m := contactsNavigationModel(t, 80, 18)
	m.backend = backend.NewDemoBackend()
	m.classifier = demo.NewAI()
	m.Update(m.loadContacts()())
	typeContactQuery(m, "?cloud")
	requireHintSegments(t, contactScreen(t, m), "Semantic", "/?cloud", "2 matches", "F12: help")
	m.Update(keyCode(tea.KeyEnter))
	for range 2 {
		requireHintSegments(t, contactScreen(t, m), "Semantic", "/?cloud", "2 matches", "Northstar", "Mara Vale", "esc: clear filter")
		m.Update(keyRunes("?"))
		m.Update(keyCode(tea.KeyEsc))
		m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
	}
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyRunes("1"))
	m.Update(keyRunes("2"))
	requireHintSegments(t, contactScreen(t, m), "Semantic", "/?cloud", "Recent Emails")
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, contactScreen(t, m), "Semantic", "/?cloud", "2 matches")
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, contactScreen(t, m), "Contacts (9)")
}

func TestContactsFilterEditingAndFallback(t *testing.T) {
	m := contactsNavigationModel(t, 80, 18)
	typeContactQuery(m, "?north")
	m.Update(keyCode(tea.KeyEnter))
	requireHintSegments(t, contactScreen(t, m), "Semantic", "/?north", "1 match", "Keyword fallback")
	typeContactQuery(m, "")
	if len(m.contactsFiltered) != 3 {
		t.Fatal("new search reused previous results")
	}
	m.Update(keyRune('?'))
	m.Update(keyCode(tea.KeyBackspace))
	requireHintSegments(t, contactScreen(t, m), "Keyword", "3 matches")
	m.Update(keyRunes("Park"))
	m.Update(keyCode(tea.KeyF12))
	help := contactScreen(t, m)
	requireHintSegments(t, help, "semantic", "literal")
	if strings.Contains(help, "open contact detail") {
		t.Fatal("Help advertised the wrong Enter action")
	}
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyRunes("?"))
	m.Update(keyCode(tea.KeyEnter))
	requireHintSegments(t, contactScreen(t, m), "Keyword", "/Park?", "0 matches")
	m.Update(keyRunes("/"))
	m.Update(tea.PasteMsg{Content: "?cloud"})
	requireHintSegments(t, contactScreen(t, m), "Semantic", "/?cloud")
	m.Update(keyCode(tea.KeyEsc))
}

func TestContactsFilterNoStaleReader(t *testing.T) {
	m := contactsReader(t, 80, 18)
	openContactReaderFixture(t, m, 1)
	typeContactQuery(m, "ZZZXX")
	m.Update(keyCode(tea.KeyEnter))
	if m.contactPreviewEmail != nil || m.contactDetail != nil || m.contactFocusPanel != 0 {
		t.Fatal("an empty filter retained the old preview")
	}
	m.Update(ContactDetailLoadedMsg{Email: "billing@northstar.example", Emails: []*models.EmailData{{MessageID: "stale"}}})
	m.Update(keyRunes("s"))
	m.Update(keyRunes("e"))
	m.Update(keyCode(tea.KeyEnter))
	requireHintSegments(t, contactScreen(t, m), "0 matches", "/ZZZXX")
	if m.contactFiles.attachmentSavePrompt || m.contactDetail != nil {
		t.Fatal("stale action on a hidden message")
	}
}

func TestContactsFilterProfileAndLongText(t *testing.T) {
	m := contactsNavigationModel(t, 80, 18)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  contacts:\n    normal:\n      ';': help.search\n      b: browse.back\n  global:\n    normal:\n      f7: help.open\n")); err != nil {
		t.Fatal(err)
	}
	m.Update(keyRunes(";"))
	query := strings.Repeat("高橋", 32) + "tail?"
	m.Update(tea.PasteMsg{Content: query})
	requireHintSegments(t, contactScreen(t, m), "F7: help", "tail?", "0 matches")
	m.Update(keyCode(tea.KeyEnter))
	requireHintSegments(t, contactScreen(t, m), "Keyword", "tail?", "b: clear filter", ";: new search")
	if m.contactSearch != query {
		t.Fatal("truncated the actual query")
	}
	m.Update(keyRunes("b"))
	requireHintSegments(t, contactScreen(t, m), "Contacts (3)")
}

func TestContactsFilterPendingLoad(t *testing.T) {
	m := contactsNavigationModel(t, 80, 24)
	all := m.contactsList
	m.contactsList, m.contactsFiltered = nil, nil
	typeContactQuery(m, "Park")
	m.Update(keyCode(tea.KeyEnter))
	m.Update(ContactsLoadedMsg{Contacts: all})
	requireHintSegments(t, contactScreen(t, m), "Mina Park", "1 match", "/Park")
}

func TestContactsFilterInterruptedTyping(t *testing.T) {
	m := contactsNavigationModel(t, 80, 18)
	typeContactQuery(m, "Park")
	m.Update(keyCode(tea.KeyF5))
	if m.activeTab != tabMemories {
		t.Fatal("F5 did not open Memories")
	}
	m.Update(keyRunes("2"))
	if m.activeTab != tabContacts {
		t.Fatal("a background Contacts search blocked the 2 shortcut in Memories")
	}
	requireHintSegments(t, contactScreen(t, m), "/Park_", "Keyword", "1 match", "F12: help")
	m.Update(keyRunes("?"))
	m.Update(keyCode(tea.KeyEnter))
	requireHintSegments(t, contactScreen(t, m), "/Park?", "0 matches", "esc: clear filter")
	m.Update(keyCode(tea.KeyEsc))
	requireHintSegments(t, contactScreen(t, m), "Contacts (3)")
}
