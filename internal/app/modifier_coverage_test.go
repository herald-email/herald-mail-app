package app

import (
	tea "charm.land/bubbletea/v2"
	"strings"
	"testing"
)

func TestModifierCalendarCoverageAndNavigation(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	hints := stripANSI(m.renderKeyHints())
	for _, want := range []string{"[Ctrl]", "Ctrl+N: new", "help", "back"} {
		if !strings.Contains(hints, want) {
			t.Errorf("missing %q: %s", want, hints)
		}
	}
	m.calendarEdit.Active = true
	hints = stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "Ctrl+D: delete") {
		t.Errorf("missing existing-event delete: %s", hints)
	}
	m.calendarEdit.Create = true
	if strings.Contains(stripANSI(m.renderKeyHints()), "Ctrl+D: delete") {
		t.Fatal("creation advertised delete")
	}
}

func TestModifierCombinationAndOverflowAreExplicit(t *testing.T) {
	m := modifierHintTimelineModel(t)
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftShift})
	hints := stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "[Ctrl+Shift]") || strings.Contains(hints, "Ctrl+N: new") {
		t.Fatalf("combined modifiers collapsed: %s", hints)
	}
	m.Update(tea.KeyReleaseMsg(tea.Key{Code: tea.KeyLeftShift}))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	hints = stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "more") || !strings.Contains(hints, "help") || !strings.Contains(hints, "back") {
		t.Fatalf("silent overflow or missing navigation: %s", hints)
	}
}

func TestModifierReleaseClearsFallbackAndKeepsOtherSide(t *testing.T) {
	m := modifierHintTimelineModel(t)
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m.Update(tea.KeyReleaseMsg(tea.Key{Code: tea.KeyLeftCtrl}))
	if m.activeModifierHintLayer() != modifierHintNone {
		t.Fatal("released Ctrl left fallback visible")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	m.Update(tea.KeyPressMsg{Code: tea.KeyRightCtrl})
	m.Update(tea.KeyReleaseMsg(tea.Key{Code: tea.KeyLeftCtrl}))
	if m.activeModifierHintLayer() == modifierHintNone {
		t.Fatal("left release cleared still-held right Ctrl")
	}
	m.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
	if m.activeModifierHintLayer() != modifierHintNone {
		t.Fatal("unmodified key did not recover lost release")
	}
}

func TestEditorHelpDoesNotStealQuestionMark(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	e := richCalendarEventForTest()
	m.calendarDetail = &e
	m.calendarDetailOpen = true
	m.openCalendarEdit()
	m.handleKeyMsg(keyRunes("?"))
	if m.showHelp || !strings.Contains(m.calendarEdit.Draft.Title, "?") {
		t.Fatal("typed question mark was intercepted")
	}
	m.handleKeyMsg(tea.KeyPressMsg{Code: tea.KeyF12})
	if !m.showHelp {
		t.Fatal("non-text editor Help key did not open help")
	}
	if got := m.shortcutHelpContextTitle(); got != "Calendar Editor" {
		t.Fatalf("editor help context = %q", got)
	}
}

func TestModifierHintsFollowCustomBindingsAndProfileConflicts(t *testing.T) {
	m := sharedBrowseCalendarFixture(t)
	r := NewKeyboardResolver(nil)
	if err := r.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  calendar:\n    normal:\n      ctrl+n: pane.down\n      ctrl+alt+x: compose.new\n      ctrl+d: compose.new\n")); err != nil {
		t.Fatal(err)
	}
	m.keyboard = r
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	hints := stripANSI(m.renderKeyHints())
	if strings.Contains(hints, "Ctrl+N: new") || strings.Contains(hints, "Ctrl+D: page down") {
		t.Fatalf("hints ignored custom binding: %s", hints)
	}
	requireHintSegments(t, hints, "Ctrl+N: down", "Ctrl+D: new")
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftAlt})
	requireHintSegments(t, stripANSI(m.renderKeyHints()), "[Ctrl+Alt]", "Ctrl+Alt+X: new")
}

func TestModifierOverlayDoesNotAdvertiseHiddenBrowseActions(t *testing.T) {
	m := modifierHintTimelineModel(t)
	m.showProblemReport = true
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	if hints := stripANSI(m.renderKeyHints()); strings.Contains(hints, "Ctrl+N: new") {
		t.Fatalf("overlay advertised hidden browse action: %s", hints)
	}
}
