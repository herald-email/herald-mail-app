package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/memory"
)

func TestComposeReviewAcceptanceDoesNotSend(t *testing.T) {
	for name, accept := range map[string]tea.KeyPressMsg{
		"plain": keyCtrl('l'), "extended": {Code: tea.KeyEnter, Mod: tea.ModCtrl},
	} {
		t.Run(name, func(t *testing.T) {
			m := newEditableReview(t, 80, 18)
			m.composeTo.SetValue("test@example.invalid")
			m.Update(keyRunes("1"))
			m.Update(keyCode(tea.KeyEnter))
			if got := m.composeAIResponse.Value(); got != "1\nplan" {
				t.Fatalf("numbers and plain Enter should be literal, got %q", got)
			}
			m.Update(keyCode(tea.KeyTab))
			m.Update(accept)
			if m.composeBody.Value() != "draft" || !m.composeAIShowOriginal || m.composeSending {
				t.Fatal("comparison must stay read-only")
			}
			m.Update(keyCode(tea.KeyTab))
			for i := 0; i < 2; i++ {
				_, cmd := m.handleKeyMsg(accept)
				if cmd != nil || m.composeSending || m.pendingComposeSend || m.composeAIReviewActive() || m.composeBody.Value() != "1\nplan" || m.composeAIUndoBody != "draft" {
					t.Fatalf("press %d should accept once, never queue a send, body=%q sending=%t", i+1, m.composeBody.Value(), m.composeSending)
				}
			}
			m.Update(keyCtrl('z'))
			if m.composeBody.Value() != "draft" {
				t.Fatal("repeating Accept replaced the undo target")
			}
		})
	}
}

func TestComposeReviewEmptyCannotFallThroughToSend(t *testing.T) {
	m := newEditableReview(t, 80, 24)
	for range 4 {
		m.Update(keyCode(tea.KeyDelete))
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	if !m.composeAIReviewActive() || m.composeSending || m.composeBody.Value() != "draft" {
		t.Fatal("empty suggestion escaped review or sent the underlying draft")
	}
	m.Update(keyRunes("x"))
	m.Update(keyCtrl('l'))
	if m.composeBody.Value() != "x" {
		t.Fatal("could not recover from empty review")
	}
}

func TestComposeReviewFocusedHints(t *testing.T) {
	m := newEditableReview(t, 80, 18)
	m.Update(keyCode(tea.KeyF12))
	view := strings.ToLower(stripANSI(m.View().Content))
	for _, stale := range []string{"send the current", "send fallback", "switch tabs", "next compose field"} {
		if strings.Contains(view, stale) {
			t.Errorf("review Help advertises %q", stale)
		}
	}
	if !strings.Contains(view, "ctrl+l") || !strings.Contains(view, "accept") {
		t.Error("missing terminal-safe acceptance in Help")
	}
	m.Update(keyCode(tea.KeyEsc))
	hints := strings.ToLower(stripANSI(m.renderKeyHints()))
	if !strings.Contains(hints, "ctrl+l") || !strings.Contains(hints, "ctrl+enter: accept") || strings.Contains(hints, ": send") {
		t.Errorf("review hints %q", hints)
	}
	m.Update(keyCode(tea.KeyTab))
	if strings.Contains(strings.ToLower(stripANSI(m.renderKeyHints())), "accept") || strings.Contains(strings.ToLower(stripANSI(m.renderComposeAIActionRow(80))), "accept") {
		t.Error("comparison should only offer a return to suggestion or discard")
	}
	m.Update(keyCode(tea.KeyTab))
	m.Update(keyCtrl('l'))
	if strings.Contains(strings.ToLower(stripANSI(m.renderKeyHints())), "ctrl+enter: send") {
		t.Error("a repeated acceptance shortcut must not send")
	}
}

func TestComposeAIHistoryKeepsManualSuffix(t *testing.T) {
	for _, draft := range []string{"draft", ""} {
		m := newEditableReview(t, 120, 40)
		m.composeBody.SetValue(draft)
		m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
		const suffix = ".  Bring the parking permit!\n終"
		m.Update(tea.PasteMsg{Content: suffix})
		m.Update(keyCtrl('z'))
		if got := m.composeBody.Value(); got != draft+suffix {
			t.Fatalf("Undo lost appended text, got %q", got)
		}
		if !strings.Contains(stripANSI(m.View().Content), "Redo") || !strings.Contains(m.composeStatus, "undone") {
			t.Errorf("Undo should offer Redo, got %q", m.composeStatus)
		}
		m.helpSearch = "redo"
		if lines := strings.Join(m.shortcutHelpLines(70), " "); !strings.Contains(lines, "Ctrl+Z") {
			t.Errorf("no Redo in Help: %s", lines)
		}
		m.helpSearch = ""
		m.Update(tea.PasteMsg{Content: "!"})
		m.Update(keyCtrl('z'))
		if got := m.composeBody.Value(); got != "plan"+suffix+"!" || !strings.Contains(m.composeStatus, "redone") || !strings.Contains(stripANSI(m.View().Content), "Undo") {
			t.Fatalf("Redo lost edits or failed to describe Undo: %q, %q", got, m.composeStatus)
		}
		m.openBlankComposeFromCurrent()
		m.Update(keyCtrl('z'))
		if m.composeBody.Value() != "" || m.composeAIUndoAvailable {
			t.Fatal("undo crossed into another draft")
		}
	}
}

func TestComposeAIHistoryProtectsChangedText(t *testing.T) {
	m := newEditableReview(t, 120, 40)
	m.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
	m.composeBody.SetValue("plXan")
	m.Update(keyCtrl('z'))
	if m.composeBody.Value() != "plXan" || !strings.Contains(m.composeStatus, "changed") {
		t.Fatalf("ambiguous Undo must keep manual edits and explain why: %q, %q", m.composeBody.Value(), m.composeStatus)
	}
	m.composeBody.SetValue("plan")
	m.Update(keyCtrl('z'))
	m.composeBody.SetValue("manually edited")
	m.Update(keyCtrl('z'))
	if m.composeBody.Value() != "manually edited" || !strings.Contains(m.composeStatus, "changed") {
		t.Fatal("ambiguous Redo overwrote a manual edit")
	}
}

func TestComposeAIHistoryRadarPreservesLaterText(t *testing.T) {
	m := makeSizedModel(t, 120, 40)
	m.activeTab = tabCompose
	m.composeAIPanel = true
	m.focusComposeField(composeFieldBody)
	m.composeMemoryPrep = memory.ReplyPrep{Nudges: []memory.Nudge{composeMemoryTestNudge()}}
	m.Update(keyAltRunes("i"))
	inserted := m.composeBody.Value()
	m.Update(tea.PasteMsg{Content: " later"})
	m.Update(keyCtrl('z'))
	if inserted == "" || m.composeBody.Value() != " later" {
		t.Fatalf("Radar Undo lost text: %q", m.composeBody.Value())
	}
	m.Update(keyCtrl('z'))
	if m.composeBody.Value() != inserted+" later" {
		t.Fatal("Radar Redo lost text")
	}
}

func TestComposeReviewIgnoresEarlierDraftResults(t *testing.T) {
	m := makeSizedModel(t, 120, 40)
	m.classifier = &stubClassifier{chatResponse: `{"status":"ok","text":"Rewritten first draft"}`}
	m.openBlankComposeFromCurrent()
	m.composeBody.SetValue("first draft")
	request := m.aiAssistCmd("Fix typos")
	m.openBlankComposeFromCurrent()
	m.composeBody.SetValue("second draft")
	msg := request().(AIAssistMsg)
	if msg.Err != nil {
		t.Fatal(msg.Err)
	}
	m.Update(msg)
	m.Update(keyCtrl('l'))
	if m.composeAIReviewActive() || m.composeBody.Value() != "second draft" || m.composeAIUndoAvailable {
		t.Fatal("a delayed suggestion must not appear or enter history in the second draft")
	}
}

func TestComposeAIHistoryOnlyTracksLatestEdit(t *testing.T) {
	m := newEditableReview(t, 120, 40)
	m.Update(keyCtrl('l'))
	m.Update(keyCtrl('z'))
	m.Update(AIAssistMsg{Original: "draft", Result: "replacement"})
	m.Update(keyCtrl('l'))
	m.Update(keyCtrl('z'))
	if m.composeBody.Value() != "draft" || !strings.Contains(m.composeStatus, "undone") {
		t.Fatal("new acceptance must replace the older Redo target")
	}
	m.Update(keyCtrl('z'))
	if m.composeBody.Value() != "replacement" {
		t.Fatal("only the last acceptance belongs in redo")
	}
}
