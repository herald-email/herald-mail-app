package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func newEditableReview(t *testing.T, width, height int) *Model {
	t.Helper()
	m := makeSizedModel(t, width, height)
	m.activeTab = tabCompose
	m.classifier = &stubClassifier{}
	m.composeAIPanel = true
	m.focusComposeField(composeFieldBody)
	m.composeBody.SetValue("draft")
	m.Update(AIAssistMsg{Original: "draft", Result: "plan"})
	return m
}

func TestComposeAIReviewEditingSurvivesRedraw(t *testing.T) {
	for _, w := range []int{80, 120, 220} {
		for _, h := range []int{18, 24, 25} {
			t.Run(fmt.Sprintf("%dx%d", w, h), func(t *testing.T) {
				m := newEditableReview(t, w, h)
				step := func(msg tea.Msg) string {
					m.Update(msg)
					return stripANSI(m.View().Content)
				}
				m.View()
				for _, ch := range "abcd" {
					step(keyRunes(string(ch)))
				}
				if got := m.composeAIResponse.Value(); got != "abcdplan" {
					t.Fatalf("typed suggestion = %q, want abcdplan", got)
				}
				step(tea.KeyPressMsg{Code: tea.KeyLeft})
				step(tea.KeyPressMsg{Code: tea.KeyTab})
				step(tea.PasteMsg{Content: "ignored"})
				step(tea.KeyPressMsg{Code: tea.KeyTab})
				step(tea.WindowSizeMsg{Width: 120, Height: 18})
				step(tea.WindowSizeMsg{Width: w, Height: h})
				step(keyRunes("x"))
				if got := m.composeAIResponse.Value(); got != "abcxdplan" {
					t.Fatalf("after resize and insertion = %q, want abcxdplan", got)
				}
				step(tea.KeyPressMsg{Code: tea.KeyBackspace})
				view := step(tea.PasteMsg{Content: "12"})
				if got := m.composeAIResponse.Value(); got != "abc12dplan" || !strings.Contains(view, "abc12dplan") || !strings.Contains(stripANSI(m.composeAIDiff), "abc12dplan") {
					t.Fatalf("after paste = %q, want abc12dplan in suggestion and diff\n%s", got, view)
				}
				if m.composeBody.Value() != "draft" {
					t.Fatal("review changed original before acceptance")
				}
				step(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModCtrl})
				if m.composeAIReviewActive() || m.composeBody.Value() != "abc12dplan" {
					t.Fatalf("accepted body = %q", m.composeBody.Value())
				}
				step(tea.KeyPressMsg{Code: 'z', Mod: tea.ModCtrl})
				if m.composeBody.Value() != "draft" {
					t.Fatalf("Undo returned %q", m.composeBody.Value())
				}
			})
		}
	}
}

func TestComposeAIReviewShortControlsAndPaste(t *testing.T) {
	for _, height := range []int{18, 24, 25} {
		t.Run(fmt.Sprint(height), func(t *testing.T) {
			m := newEditableReview(t, 80, height)
			m.Update(tea.PasteMsg{Content: "abcd"})
			if got := m.composeAIResponse.Value(); got != "abcdplan" {
				t.Errorf("pasted suggestion = %q", got)
			}
			view := stripANSI(m.View().Content)
			if strings.Count(view, "\n")+1 != height || !strings.Contains(view, "Accept ctrl+enter") || !strings.Contains(view, "Discard esc") || !strings.Contains(view, "ctrl+enter: accept") {
				t.Errorf("review does not fit %d rows with controls and footer:\n%s", height, view)
			}
			m.showHelp = true
			m.Update(tea.PasteMsg{Content: "hidden"})
			if strings.Contains(m.composeAIResponse.Value(), "hidden") {
				t.Fatal("pasted through Help")
			}
		})
	}
}

func TestComposeAIReviewReflowKeepsCaretVisible(t *testing.T) {
	m := newEditableReview(t, 220, 50)
	m.Update(tea.PasteMsg{Content: strings.Repeat("previous paragraph\n", 8) + strings.Repeat("wrapping words ", 10) + "here"})
	m.View()
	for _, size := range [][2]int{{80, 18}, {80, 25}, {220, 50}, {80, 24}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := stripANSI(m.View().Content)
		suggestion, _, _ := strings.Cut(view, "Changes")
		if !strings.Contains(suggestion, "hereplan") {
			t.Errorf("lost insertion point at %dx%d:\n%s", size[0], size[1], suggestion)
		}
	}
	m.Update(keyRunes("!"))
	if !strings.HasSuffix(m.composeAIResponse.Value(), "here!plan") {
		t.Fatalf("typed into wrong location: %q", m.composeAIResponse.Value())
	}
}

func TestComposeAIReviewHintsMatchVisibleFields(t *testing.T) {
	m := newEditableReview(t, 80, 24)
	m.composeTo.SetValue("mark@example.test")
	m.composeSubject.SetValue("Meeting")
	view := stripANSI(m.View().Content)
	for _, line := range strings.Split(view, "\n") {
		if (strings.HasPrefix(line, "To:") || strings.HasPrefix(line, "Subject:") || strings.Contains(line, "Accept ctrl+enter")) && strings.Contains(line, "…") {
			t.Errorf("unexpected truncation: %q", line)
		}
	}
	for _, preserved := range []bool{false, true} {
		if preserved {
			m.composePreserved = &composePreservedContext{}
		}
		hints := stripANSI(m.renderKeyHints())
		if strings.Contains(hints, ": tabs") || strings.Contains(hints, ": send") || !strings.Contains(hints, "F12: help") || !strings.Contains(hints, "ctrl+enter: accept") || !strings.Contains(hints, "esc: discard") {
			t.Errorf("wrong review hints (preserved=%v): %q", preserved, hints)
		}
	}
}
