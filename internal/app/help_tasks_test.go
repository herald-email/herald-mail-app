package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func topHelpAnswers(m *Model, query string) string {
	m.helpSearch = query
	var rows []string
	for _, section := range m.shortcutHelpFilteredSections() {
		for _, item := range section.Entries {
			rows = append(rows, item.Key+" "+item.Desc)
			if len(rows) == 3 {
				return strings.Join(rows, "\n")
			}
		}
	}
	return strings.Join(rows, "\n")
}

func TestHelpTaskAnswersAcrossContexts(t *testing.T) {
	for _, context := range []string{"list", "reader", "empty results", "confirmation", "editor"} {
		t.Run(context, func(t *testing.T) {
			m := modifierHintTimelineModel(t)
			t.Cleanup(m.cleanup)
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			switch context {
			case "reader":
				m.timeline.selectedEmail = m.currentTimelineRowEmail()
				m.timeline.bodyMessageID = m.timeline.selectedEmail.MessageID
				m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "test.txt"}}}
				m.setFocusedPanel(panelPreview)
			case "empty results":
				m.openTimelineSearch()
				m.timeline.searchInput.SetValue("nothinghere")
				m.timeline.searchResultsQuery = "nothinghere"
				m.updateTimelineTable()
			case "confirmation":
				m.Update(keyCode(tea.KeyDelete))
			case "editor":
				m.openBlankComposeFromCurrent()
				m.focusComposeField(composeFieldBody)
			}
			m.Update(keyCode(tea.KeyF12))
			if !m.showHelp {
				t.Fatal("Help did not open")
			}
			for _, tc := range []struct {
				query string
				need  []string
			}{
				{"download", []string{"attachment", "s to save"}},
				{"downlaod", []string{"s to save"}},
				{" download   files ", []string{"s to save"}},
				{"show files", []string{"F9", "attachment"}},
				{"send later", []string{"scheduled", "unavailable", "draft"}},
				{"get back", []string{"Esc"}},
				{"undo", []string{"Ctrl+Z", "Memories"}},
				{"change account", []string{"Settings", "Accounts"}},
				{"all folders", []string{"/*", "field"}},
			} {
				for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 120, Height: 40}} {
					m.Update(size)
					got := topHelpAnswers(m, tc.query)
					panel := stripANSI(m.renderShortcutHelpPanel())
					for _, word := range tc.need {
						if !strings.Contains(strings.ToLower(got), strings.ToLower(word)) {
							t.Errorf("%q missing %s in top three answers: %s", tc.query, word, got)
						}
						if !strings.Contains(strings.ToLower(panel), strings.ToLower(word)) {
							t.Errorf("%q missing %s in visible panel at %d columns", tc.query, word, size.Width)
						}
					}
				}
			}
			if context == "reader" {
				if got := topHelpAnswers(m, "download"); !strings.HasPrefix(got, "s ") {
					t.Fatalf("first result should be available here: %q", got)
				}
			}
			if context == "confirmation" {
				if got := topHelpAnswers(m, "get back"); !strings.Contains(strings.ToLower(got), "cancel") {
					t.Fatalf("missing cancel: %s", got)
				}
				m.Update(keyCode(tea.KeyEsc))
				if m.showHelp || !m.pendingDeleteConfirm || m.deleting {
					t.Fatal("closing Help changed the confirmation")
				}
			}
		})
	}
}

func TestHelpTaskCuesProtectTextAndConfirmations(t *testing.T) {
	m := modifierHintTimelineModel(t)
	t.Cleanup(m.cleanup)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keyCode(tea.KeyDelete))
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "F12: help") || !strings.Contains(hints, "[n/Esc] cancel") {
		t.Errorf("dialog: %q", hints)
	}
	m.Update(keyCode(tea.KeyF12))
	m.Update(keyRunes("/"))
	m.Update(keyRunes("y"))
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if m.showHelp || !m.pendingDeleteConfirm || m.deleting {
		t.Fatal("search stole confirmation")
	}
	m.Update(keyCode(tea.KeyEsc))
	m.openBlankComposeFromCurrent()
	m.focusComposeField(composeFieldBody)
	m.Update(keyRunes("?"))
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "F12: help") || m.showHelp || m.composeBody.Value() != "?" {
		t.Errorf("draft=%q hints=%s", m.composeBody.Value(), hints)
	}
	m.Update(keyCode(tea.KeyF12))
	m.Update(keyRunes("/"))
	m.Update(tea.PasteMsg{Content: "send later"})
	if m.helpSearch != "send later" || m.composeBody.Value() != "?" {
		t.Errorf("paste reached hidden field: draft=%q query=%q", m.composeBody.Value(), m.helpSearch)
	}
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyRunes("x"))
	if m.composeBody.Value() != "?x" {
		t.Fatalf("draft lost on return %q", m.composeBody.Value())
	}
}

func TestHelpTaskAnswersUseActiveKeys(t *testing.T) {
	m := modifierHintTimelineModel(t)
	t.Cleanup(m.cleanup)
	m.accounts = []backend.AccountInfo{{SourceID: "home"}, {SourceID: "work"}}
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f7: help.open\n      f5: account.switcher\n      f8: pane.next\n  timeline:\n    normal:\n      b: timeline.activate\n      f3: mail.attachments_toggle\n      ';': help.search\n")); err != nil {
		t.Fatal(err)
	}
	for query, want := range map[string]string{"change account": "F5", "show files": "F3", "all folders": ";", "download": "F8", "download attachment": "using b"} {
		if got := topHelpAnswers(m, query); !strings.Contains(got, want) {
			t.Errorf("%s missing %q: %s", query, want, got)
		}
	}
	m.openBlankComposeFromCurrent()
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "F7: help") {
		t.Errorf("wrong help cue %q", hints)
	}
	m.Update(keyCode(tea.KeyF7))
	if !m.showHelp {
		t.Error("advertised Help key failed")
	}
}

func TestHelpTaskFullScreenActions(t *testing.T) {
	m := modifierHintTimelineModel(t)
	t.Cleanup(m.cleanup)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	email := m.currentTimelineRowEmail()
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: email.MessageID, Body: &models.EmailBody{TextPlain: "test"}})
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyRunes("z"))
	requireHintSegments(t, stripANSI(m.View().Content), "exit full-screen", "?: help", "Ctrl+R: reply")
	m.Update(keyRunes("?"))
	requireHintSegments(t, stripANSI(m.View().Content), "Shortcut Help", "Full-Screen")
	m.Update(keyCode(tea.KeyEsc))
	if !m.timeline.fullScreen || m.timeline.selectedEmail != email {
		t.Fatal("closing Help lost the reader")
	}
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f7: help.open\n  timeline:\n    normal:\n      f8: mail.reply_sender\n")); err != nil {
		t.Fatal(err)
	}
	requireHintSegments(t, m.timelineFullScreenFooter(78, 1, 24), "F7: help", "F8: reply")
	m.timeline.body.Attachments = []models.Attachment{{Filename: "one"}, {Filename: "two"}}
	for _, width := range []int{60, 78, 118, 218} {
		footer := m.timelineFullScreenFooter(width, 90, 16)
		requireHintSegments(t, footer, "exit full-screen", "[/] file", "s save")
		assertFitsWidth(t, width, footer)
		if width >= 78 {
			requireHintSegments(t, footer, "line 1/90", "F7: help")
		}
	}
	m.timeline.attachmentSavePrompt = true
	got := m.timelineFullScreenFooter(78, 90, 16)
	requireHintSegments(t, got, "F7: help", "Esc: cancel")
	if strings.Contains(got, "reply") {
		t.Error("reply unavailable in save prompt")
	}
}

func TestHelpTaskFullScreenStaleRow(t *testing.T) {
	m := modifierHintTimelineModel(t)
	t.Cleanup(m.cleanup)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	email := m.currentTimelineRowEmail()
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: email.MessageID, Body: &models.EmailBody{TextPlain: "Keep this reader"}})
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyRunes("z"))
	m.timelineTable.SetCursor(1)
	if m.currentTimelineRowEmail() == email {
		t.Fatal("test requires a different row")
	}
	m.Update(keyCtrl('r'))
	if !m.timeline.fullScreen || m.activeTab != tabTimeline || !strings.Contains(stripANSI(m.View().Content), "Message changed") {
		t.Fatalf("a stale reply needs a visible reason in the reader, got %s", m.timelineFullScreenFooter(78, 1, 20))
	}
}
