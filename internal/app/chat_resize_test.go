package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func resizeChatModel(t *testing.T, tab int) *Model {
	t.Helper()
	var m *Model
	if tab == tabMemories {
		m, _ = newMemoriesTestModel(t, 120, 40)
		applyMemoriesCmd(t, m, m.loadMemoriesExplore())
		m.chatAgent = &fakeChatAgentRunner{}
		m.Update(keyRunes("g"))
	} else {
		m = openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	}
	t.Cleanup(m.cleanup)
	m.Update(tea.PasteMsg{Content: "draft"})
	m.Update(keyCode(tea.KeyLeft))
	if m.chatInput.Value() != "draft" || !m.chatInput.Focused() {
		t.Fatal("expected an editable chat draft")
	}
	return m
}

func TestChatResizeRestoresDraftFocus(t *testing.T) {
	for name, tab := range map[string]int{"timeline": tabTimeline, "memories": tabMemories} {
		t.Run(name, func(t *testing.T) {
			m := resizeChatModel(t, tab)
			for cycle := 0; cycle < 2; cycle++ {
				m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				if m.chatInput.Focused() || !strings.Contains(stripANSI(m.View().Content), "Chat hidden") {
					t.Error("hidden drawer should blur and explain how to return")
				}
				m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
				m.Update(tea.MouseMotionMsg{X: 1, Y: 1})
				m.Update(tea.KeyPressMsg{Code: tea.KeyLeftShift})
				m.Update(tea.KeyReleaseMsg{Code: tea.KeyLeftShift})
				m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
				if !m.chatInput.Focused() || m.focusedPanel != panelChat || !strings.Contains(stripANSI(m.renderKeyHints()), "enter: send") {
					t.Errorf("cycle %d: Chat lost text focus on return", cycle)
				}
				m.Update(keyCode(tea.KeyDelete))
				m.Update(keyRunes("x"))
				if m.chatInput.Value() != "drafx" || m.pendingDeleteConfirm || len(m.memories.hideHistory) != 0 {
					t.Fatalf("cycle %d: edit reached workspace, draft=%q", cycle, m.chatInput.Value())
				}
				m.Update(keyCode(tea.KeyLeft))
			}
		})
	}
}

func TestChatResizePreservesDeliberateNavigation(t *testing.T) {
	for name, tab := range map[string]int{"timeline": tabTimeline, "memories": tabMemories} {
		t.Run(name, func(t *testing.T) {
			m := resizeChatModel(t, tab)
			if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      y: chat.toggle\n")); err != nil {
				t.Fatal(err)
			}
			for cycle := 0; cycle < 2; cycle++ {
				m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				m.Update(keyCode(tea.KeyDown))
				m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
				m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
				draft := m.chatInput.Value()
				panel := stripANSI(m.renderChatPanel())
				if m.chatInput.Focused() || m.focusedPanel == panelChat || !strings.Contains(panel, "y: Resume Chat") || !strings.Contains(panel, "Paused") {
					t.Fatalf("cycle %d: need a visibly paused drawer with the remapped Resume action", cycle)
				}
				m.Update(keyRunes("y"))
				m.Update(keyRunes("x"))
				if !m.chatInput.Focused() || m.chatInput.Value() != draft[:len(draft)-1]+"xt" || len(m.memories.hideHistory) != 0 {
					t.Fatalf("cycle %d: Resume should focus the draft at the same cursor, got %q", cycle, m.chatInput.Value())
				}
			}
		})
	}
}

func TestChatResizePointerAndPastePreventFocusSteal(t *testing.T) {
	for name, msg := range map[string]tea.Msg{"click": mousePress(4, 5), "wheel": mouseWheelDown(4, 5), "paste": tea.PasteMsg{Content: "note"}} {
		t.Run(name, func(t *testing.T) {
			m := resizeChatModel(t, tabTimeline)
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			m.Update(msg)
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			if m.chatInput.Focused() || !strings.Contains(stripANSI(m.View().Content), "g: Resume Chat") {
				t.Fatal("a deliberate interaction while Chat is hidden requires explicit resume")
			}
			m.Update(keyRunes("g"))
			if !m.chatInput.Focused() || m.chatInput.Value() != "draft" {
				t.Fatal("one press should resume the original question")
			}
		})
	}
}

func TestChatResizeSharingNoticeFitsMemories(t *testing.T) {
	m := resizeChatModel(t, tabMemories)
	m.chatTools = "mail and memories"
	m.Update(tea.WindowSizeMsg{Width: 87, Height: 18})
	var lines []string
	for _, line := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if ansi.StringWidth(line) > 87 {
			t.Errorf("chat exceeds available columns: %q", line)
			break
		}
		lines = append(lines, ansi.Cut(line, 50, 86))
	}
	notice := strings.Join(strings.Fields(strings.Join(lines, " ")), " ")
	if !strings.Contains(notice, "Herald shares the folder, active tab, Timeline IDs and recent conversation with the provider. The highlighted item is not attached.") {
		t.Fatalf("clipped sharing notice at 87x18: %q", notice)
	}
}

// Search owns ordinary letters until Escape, including the Chat shortcut.
func TestChatResizeResumeFromSearch(t *testing.T) {
	for name, tab := range map[string]int{"timeline": tabTimeline, "memories": tabMemories} {
		t.Run(name, func(t *testing.T) {
			m := resizeChatModel(t, tab)
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			m.Update(keyRunes("/"))
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			if !strings.Contains(stripANSI(m.renderChatPanel()), "Esc, then g: Resume Chat") {
				t.Fatal("the paused drawer should give a keyboard path out of search before resuming")
			}
			m.Update(keyCode(tea.KeyEsc))
			m.Update(keyRunes("g"))
			if !m.chatInput.Focused() || m.chatInput.Value() != "draft" {
				t.Fatal("following the resume hint should restore the question")
			}
		})
	}
}

func TestChatMatchesReturnWhileNarrow(t *testing.T) {
	for _, tc := range []struct {
		name     string
		tab      int
		navigate bool
	}{
		{"timeline", tabTimeline, false},
		{"memories", tabMemories, false},
		{"resume_after_navigation", tabTimeline, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := chatMatchesModel(t)
			if tc.tab == tabMemories {
				m.Update(keyRunes("4"))
			}
			showChatMatch(t, m, "msg-002")
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
			m.Update(keyCode(tea.KeyEsc))
			if m.activeTab != tc.tab || m.chatMatchReturn != nil || m.timeline.chatFilterMode {
				t.Fatal("Esc must restore the workspace and leave the match list")
			}
			if m.chatInput.Focused() || !strings.Contains(stripANSI(m.View().Content), "Chat hidden") {
				t.Error("the original workspace should explain why Chat is temporarily hidden")
			}
			if tc.navigate {
				m.Update(keyCode(tea.KeyDown))
			}
			m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			if tc.navigate {
				if m.chatInput.Focused() || !strings.Contains(stripANSI(m.View().Content), "g: Resume Chat") {
					t.Fatal("navigation while narrow should leave Chat paused with a resume hint")
				}
				m.Update(keyRunes("g"))
			}
			if !m.showChat || m.focusedPanel != panelChat || !m.chatInput.Focused() || !strings.Contains(stripANSI(m.renderChatPanel()), "Found one") {
				t.Fatal("widening or resuming should restore the same focused conversation")
			}
			m.Update(keyRunes("d"))
			if m.chatInput.Value() != "d" || m.pendingDeleteConfirm {
				t.Fatal("the restored conversation should receive the next key")
			}
		})
	}
}
