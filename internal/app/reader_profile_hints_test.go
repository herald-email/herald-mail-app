package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
)

const readerProfileBindings = `extends: default
bindings:
  global:
    normal:
      f10: layout.toggle
      f7: help.open
  timeline:
    normal:
      f11: mail.attachments_toggle
      ctrl+x: compose.new
`

func TestReaderProfileRoutes(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, profile := range []string{"default", "custom", "vim", "emacs"} {
		for _, height := range []int{18, 24, 40} {
			t.Run(fmt.Sprintf("%s/%d", profile, height), func(t *testing.T) {
				m := compactReaderFixture(t, 80, height)
				m.demoMode = true
				cfg := &config.Config{}
				cfg.Keyboard.Profile = profile
				m.keyboard = NewKeyboardResolver(cfg)
				help, files := "?: help", "F9"
				helpKey, filesKey := keyRunes("?"), keyCode(tea.KeyF9)
				if profile == "custom" {
					if err := m.keyboard.ApplyCustomKeymap([]byte(readerProfileBindings)); err != nil {
						t.Fatal(err)
					}
					help, files = "F7: help", "F11"
					helpKey, filesKey = keyCode(tea.KeyF7), keyCode(tea.KeyF11)
				}
				if m.attachmentsFolded() {
					requireHintSegments(t, stripANSI(m.View().Content), files+" show")
					m.Update(filesKey)
				}
				hints := stripANSI(m.renderKeyHints())
				requireHintSegments(t, hints, help, "Esc: close", "z: full", m.timelineAction(CommandMailReplySender, "reply"))
				if height <= 24 {
					if rows := m.buildLayoutPlan(80, height).HintRows; len(rows) != 1 {
						t.Errorf("compact reader used %d rows: %q", len(rows), hints)
					}
					requireHintSegments(t, stripANSI(m.View().Content), files+" hide", "[/] pick", "s save")
				}
				m.Update(keyRunes("]"))
				m.Update(keyRunes("s"))
				if !m.timeline.attachmentSavePrompt || m.timeline.selectedAttachment != 1 {
					t.Fatal("could not save second attachment")
				}
				m.Update(keyCode(tea.KeyEsc))
				m.Update(helpKey)
				if !m.showHelp {
					t.Fatal("reader Help did not open")
				}
				m.Update(keyCode(tea.KeyEsc))
				m.Update(keyRunes("z"))
				if !m.timeline.fullScreen || m.timeline.selectedAttachment != 1 {
					t.Fatal("reader lost selection or failed to enter full view")
				}
				m.Update(keyCode(tea.KeyEsc))
				if m.timeline.fullScreen || m.timeline.selectedEmail == nil {
					t.Fatal("expected return to split reader")
				}
				m.Update(keyCode(tea.KeyEsc))
				if m.timeline.selectedEmail != nil {
					t.Fatal("close did not return to list")
				}
			})
		}
	}
}

func TestReaderProfileRemappedActions(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte(readerProfileBindings + "      f5: browse.back\n      f8: mail.reply_sender\n")); err != nil {
		t.Fatal(err)
	}
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "F7: help", "F5: close", "z: full", "F8: reply")
	m.Update(keyCode(tea.KeyF5))
	if m.timeline.selectedEmail != nil {
		t.Fatal("remapped close did not return to list")
	}
}

func TestMoveProfileControlsOwnFooter(t *testing.T) {
	m, b := newMoveTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	m.Update(keyRunes("M"))
	if m.mailMove == nil {
		t.Fatal("Move did not open")
	}
	check := func() {
		t.Helper()
		hints := stripANSI(m.renderKeyHints())
		requireHintSegments(t, hints, "↑/↓: choose", "Enter: move", "Esc: cancel")
		if strings.Contains(hints, "delete") || strings.Contains(hints, "reply") || strings.Contains(hints, "help") {
			t.Fatalf("Move advertised a background shortcut: %q", hints)
		}
	}
	check()
	m.Update(tea.KeyboardEnhancementsMsg{Flags: ansi.KittyReportEventTypes})
	for _, code := range []rune{tea.KeyLeftShift, tea.KeyLeftCtrl, tea.KeyLeftAlt} {
		m.Update(tea.KeyPressMsg{Code: code})
		check()
		m.Update(tea.KeyReleaseMsg(tea.Key{Code: code}))
		check()
	}
	m.Update(keyRunes("?"))
	if m.mailMove.input.Value() != "?" || m.showHelp {
		t.Fatal("punctuation must edit the filter")
	}
	view := stripANSI(m.View().Content)
	requireHintSegments(t, view, "No matching folders", "Esc: cancel")
	if strings.Contains(view, "Enter: move") || strings.Contains(view, "Enter move") {
		t.Fatal("Move advertised a nonexistent destination")
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.mailMove != nil || len(b.refs) != 0 || len(m.timeline.selectedMessageIDs) != 2 {
		t.Fatal("cancellation should preserve the original selection")
	}
}

func TestMoveProfileBusy(t *testing.T) {
	m, _ := newMoveTestModel(t)
	m.Update(keyRunes("M"))
	m.Update(keyCode(tea.KeyEnter))
	hints := stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "Moving") || strings.Contains(hints, "cancel") || strings.Contains(hints, "delete") {
		t.Fatalf("busy Move must not suggest inactive keys: %q", hints)
	}
}

func TestReaderProfileFullScreenOverride(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte(readerProfileBindings + "      z: mail.delete_confirm\n      w: preview.full_screen\n")); err != nil {
		t.Fatal(err)
	}
	hints := stripANSI(m.renderKeyHints())
	if strings.Contains(hints, "z: full") {
		t.Fatalf("z now deletes: %q", hints)
	}
	requireHintSegments(t, hints, "w: full", "z: delete")
	m.Update(keyRunes("w"))
	if !m.timeline.fullScreen {
		t.Fatal("remapped full view did not open")
	}
	requireHintSegments(t, stripANSI(m.View().Content), "w/esc: exit")
	requireHintSegments(t, m.helpReturnRoute("Inbox"), "press w to leave full screen")
	m.Update(keyRunes("w"))
	if m.timeline.fullScreen || m.timeline.selectedEmail == nil {
		t.Fatal("remapped full view did not return to split reader")
	}
}

func TestReaderProfileSearchReturn(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte(readerProfileBindings)); err != nil {
		t.Fatal(err)
	}
	m.timeline.searchMode = true
	m.timeline.searchFocus = timelineSearchFocusResults
	m.timeline.searchResults = m.timeline.emails
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "F7: help", "Esc: back to results", "z: full")
	m.Update(keyCode(tea.KeyEsc))
	if m.timeline.searchFocus != timelineSearchFocusResults || m.timeline.selectedEmail != nil {
		t.Fatal("did not return to matching rows")
	}
}

func TestReaderProfileFunctionKeysBeforeTabAliases(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.demoMode = true
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte(`extends: default
bindings:
  global:
    normal:
      f2: layout.toggle
  timeline:
    normal:
      f3: mail.attachments_toggle
`)); err != nil {
		t.Fatal(err)
	}
	requireHintSegments(t, stripANSI(m.View().Content), "F3 show")
	m.Update(keyCode(tea.KeyF3))
	if m.activeTab != tabTimeline || m.attachmentsFolded() {
		t.Fatal("F3 opened Contacts instead of expanding files")
	}
	m.Update(keyCode(tea.KeyF2))
	if m.activeTab != tabTimeline || m.compactLayout(18) {
		t.Fatal("F2 opened Contacts instead of changing layout")
	}
}
