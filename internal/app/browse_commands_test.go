package app

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
)

func TestSharedBrowsePrimaryCommandsAcrossProfiles(t *testing.T) {
	for _, profile := range []string{keyboardProfileDefault, keyboardProfileVim, keyboardProfileEmacs} {
		cfg := &config.Config{}
		cfg.Keyboard.Profile = profile
		r := NewKeyboardResolver(cfg)
		for _, command := range []string{CommandBrowseNew, CommandBrowseEdit, CommandBrowseDelete, CommandBrowseBack, CommandAppRefresh, CommandPaneNext} {
			key := r.PrimaryKey("timeline", keyboardModeNormal, command)
			if got, ok := r.Resolve("calendar", keyboardModeNormal, key); !ok || got != command {
				t.Errorf("%s: calendar %q => %q, want shared %s", profile, key, got, command)
			}
			if got := r.PrimaryKey("calendar", keyboardModeNormal, command); got != key {
				t.Errorf("%s: primary %s differs: mail=%q calendar=%q", profile, command, key, got)
			}
		}
	}
}

func sharedBrowseCalendarFixture(t *testing.T) *Model {
	t.Helper()
	m := New(&calendarAgendaStubBackend{available: true}, nil, "", nil, false)
	m.Update(tea.WindowSizeMsg{Width: 140, Height: 40})
	m.loading = false
	m.activeTab = tabCalendar
	m.calendarAvailable = true
	m.calendarFocus = calendarFocusMain
	return m
}

func TestCalendarGlobalBrowseCommandsTargetCalendar(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyF6})
	if m.calendarFocus == calendarFocusMain {
		t.Error("F6 did not cycle calendar focus")
	}
	m = sharedBrowseCalendarFixture(t)
	_, cmd := m.handleKeyMsg(tea.KeyPressMsg{Code: 'r', Mod: tea.ModAlt})
	if !m.calendarLoading || m.loading || cmd == nil {
		t.Fatalf("refresh targeted mail: calendarLoading=%v mailLoading=%v cmd=%v", m.calendarLoading, m.loading, cmd != nil)
	}
	for _, msg := range calendarImmediateMessagesForTest(cmd) {
		m.Update(msg)
	}
	if b := m.backend.(*calendarAgendaStubBackend); b.refreshAgendaCalls != 1 {
		t.Fatalf("provider calendar refresh calls = %d", b.refreshAgendaCalls)
	}
}

func TestSharedBrowseCustomCommandsRouteToActiveSurface(t *testing.T) {
	for _, command := range []string{CommandBrowseNew, CommandBrowseEdit, CommandBrowseDelete, CommandBrowseBack, CommandAppRefresh, CommandPaneNext} {
		for _, scope := range []string{"timeline", "calendar"} {
			t.Run(scope+"/"+command, func(t *testing.T) {
				var m *Model
				if scope == "timeline" {
					m, _ = draftResumeFixture(t, keyboardProfileDefault)
				} else {
					m = sharedBrowseCalendarFixture(t)
					e := richCalendarEventForTest()
					m.calendarView = calendarViewDay
					m.calendarDay = calendarDayStartFor(e.Start)
					m.calendarNow = e.Start
					m.calendarEvents = []models.CalendarEvent{e}
					m.calendarDetail = &e
					m.setCalendarCollections([]models.CalendarCollection{{Ref: models.CollectionRef{SourceID: e.Ref.SourceID, AccountID: e.Ref.AccountID, CollectionID: e.Ref.CalendarID, Kind: models.SourceKindCalendar}, AccessRole: "owner"}})
				}
				r := NewKeyboardResolver(nil)
				if err := r.ApplyCustomKeymap([]byte(fmt.Sprintf("extends: default\nbindings:\n  %s:\n    normal:\n      x: %s\n", scope, command))); err != nil {
					t.Fatal(err)
				}
				m.keyboard = r
				if !shortcutHelpSectionsContain(m.shortcutHelpSections(), "x", "") {
					t.Fatal("custom command absent from help")
				}
				if command == CommandBrowseBack {
					if scope == "calendar" {
						m.calendarDetailOpen = true
					} else {
						m.timeline.selectedEmail = m.timeline.emails[0]
						m.focusedPanel = panelPreview
					}
				}
				oldFocus := m.focusedPanel
				_, cmd := m.handleKeyMsg(tea.KeyPressMsg{Code: 'x', Text: "x"})
				switch command {
				case CommandBrowseNew:
					if scope == "calendar" {
						if !m.calendarEdit.Active || !m.calendarEdit.Create {
							t.Fatal("custom New did not create event")
						}
					} else if m.activeTab != tabCompose {
						t.Fatal("custom New did not compose")
					}
				case CommandBrowseEdit:
					if scope == "calendar" {
						if !m.calendarEdit.Active || m.calendarEdit.Create {
							t.Fatal("custom Edit did not edit event")
						}
					} else if cmd == nil {
						t.Fatal("custom Edit did not load draft")
					}
				case CommandBrowseDelete:
					if scope == "calendar" {
						if !m.calendarDelete.Active {
							t.Fatal("custom Delete did not confirm event")
						}
					} else if !m.pendingDeleteConfirm {
						t.Fatal("custom Delete did not confirm mail")
					}
				case CommandBrowseBack:
					if scope == "calendar" {
						if m.calendarDetailOpen {
							t.Fatal("custom Back did not close detail")
						}
					} else if m.timeline.selectedEmail != nil {
						t.Fatal("custom Back did not close preview")
					}
				case CommandAppRefresh:
					if cmd == nil {
						t.Fatal("custom Refresh did not dispatch")
					}
					if scope == "calendar" && (!m.calendarLoading || m.loading) {
						t.Fatal("calendar refresh changed mail loading")
					}
				case CommandPaneNext:
					if scope == "calendar" {
						if m.calendarFocus == calendarFocusMain {
							t.Fatal("custom panel did not cycle calendar")
						}
					} else if m.focusedPanel == oldFocus {
						t.Fatal("custom panel did not cycle mail")
					}
				}
			})
		}
	}
}

func TestCalendarBrowseAliasesAndEditorInput(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	m.handleKeyMsg(keyRunes("d"))
	if m.calendarView != calendarViewDay || m.calendarDelete.Active {
		t.Fatal("Day shortcut became Delete")
	}
	e := richCalendarEventForTest()
	m.calendarNow = e.Start
	m.calendarDay = calendarDayStartFor(e.Start)
	m.calendarEvents = []models.CalendarEvent{e}
	m.calendarCursor = 0
	m.calendarDetail = &e
	if m.selectedCalendarEvent() == nil {
		t.Fatalf("fixture has no visible event: now=%v day=%v start=%v", m.calendarNow, m.calendarDay, e.Start)
	}
	m.handleKeyMsg(keyRunes("e"))
	if !m.calendarEdit.Active {
		t.Fatal("legacy edit alias stopped working")
	}
	old := m.calendarEdit.Draft.Title
	m.handleKeyMsg(keyRunes("c"))
	if m.calendarEdit.Create || m.calendarEdit.Draft.Title == old || !strings.Contains(m.calendarEdit.Draft.Title, "c") {
		t.Fatal("browse New intercepted editor typing")
	}
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.calendarDetailOpen = false
	m.openCalendarSearch()
	m.handleKeyMsg(keyRunes("c"))
	if m.calendarEdit.Active || !strings.Contains(m.calendarSearchQuery, "c") {
		t.Fatal("browse New intercepted search typing")
	}
}

func TestGlobalCustomRefreshHintAndCalendarDispatch(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	r := NewKeyboardResolver(nil)
	if err := r.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      x: app.refresh\n")); err != nil {
		t.Fatal(err)
	}
	m.keyboard = r
	if m.commandKey("calendar", CommandAppRefresh) != "x" {
		t.Fatal("calendar hid global custom refresh binding")
	}
	_, cmd := m.handleKeyMsg(keyRunes("x"))
	if cmd == nil || !m.calendarLoading || m.loading {
		t.Fatal("custom global refresh did not target calendar")
	}
}
