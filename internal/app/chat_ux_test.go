package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/agent"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/config"
)

func openUXChat(t *testing.T, width, height int, runner agent.Runner) *Model {
	t.Helper()
	m := makeSizedModel(t, width, height)
	m.activeTab = tabTimeline
	m.currentFolder = "INBOX"
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()
	m.chatAgent = runner
	m.Update(keyRunes("g"))
	if !m.showChat || m.focusedPanel != panelChat {
		t.Fatal("expected a focused chat drawer")
	}
	return m
}

func TestChatUXAvailability(t *testing.T) {
	m := openUXChat(t, 220, 50, nil)
	m.demoMode = true
	panel := stripANSI(m.renderChatPanel())
	if !strings.Contains(panel, "unavailable") || !strings.Contains(panel, "Settings") || !strings.Contains(panel, "demo") || strings.Contains(panel, "Ask about") {
		t.Errorf("need availability and recovery before typing, got %q", strings.TrimSpace(panel))
	}
	m.Update(keyRunes("x"))
	m.Update(tea.PasteMsg{Content: "invoice"})
	m.Update(keyCode(tea.KeyEnter))
	if m.chatWaiting || len(m.chatMessages) != 0 || m.chatInput.Value() != "" || strings.Contains(stripANSI(m.renderKeyHints()), "enter: send") {
		t.Fatal("unavailable chat should not accept typing, paste or submission")
	}
}

func TestChatUXWaitingAndMatches(t *testing.T) {
	runner := &fakeChatAgentRunner{}
	m := openUXChat(t, 220, 50, runner)
	m.cfg = &config.Config{}
	m.cfg.AI.Provider = "ollama"
	m.cfg.AI.Agent.Provider = "openai"
	panel := stripANSI(m.renderChatPanel())
	for _, want := range []string{"openai", "INBOX", "Timeline", "selected"} {
		if !strings.Contains(panel, want) {
			t.Errorf("missing provider or scope %q", want)
		}
	}
	m.chatInput.SetValue("question")
	m.Update(keyCode(tea.KeyEnter))
	for _, r := range "next draft" {
		m.Update(keyRune(r))
	}
	m.Update(keyCode(tea.KeyEnter))
	panel = stripANSI(m.renderChatPanel())
	if !strings.Contains(panel, "next draft") || !strings.Contains(panel, "Wait to send") || len(m.chatMessages) != 1 {
		t.Error("follow-up must stay visible, editable and unsent")
	}
	if hints := stripANSI(m.renderKeyHints()); strings.Contains(hints, "enter: send") {
		t.Error("busy chat advertised send")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.activeTab = tabContacts
	m.Update(ChatAgentResponseMsg{Result: agent.ChatResult{Reply: "Found mail", Timeline: &agent.TimelineIntent{Mode: agent.TimelineModeExplicitIDs, MessageIDs: []string{"msg-002"}}}})
	if m.timeline.chatFilterMode || m.activeTab != tabContacts || m.chatWaiting || len(m.chatMessages) != 2 {
		t.Fatal("answer should not change the current view or submit the draft")
	}
	m.Update(keyRunes("g"))
	if m.chatInput.Value() != "next draft" || !strings.Contains(stripANSI(m.renderChatPanel()), "/matches") {
		t.Fatal("expected preserved draft and optional match action after reopening")
	}
	m.chatInput.SetValue("/matches")
	m.Update(keyCode(tea.KeyEnter))
	if !m.timeline.chatFilterMode || m.activeTab != tabTimeline || m.focusedPanel == panelChat {
		t.Fatal("explicit match request should open Timeline results")
	}
	m.Update(keyCode(tea.KeyEscape))
	if m.timeline.chatFilterMode || m.activeTab != tabContacts {
		t.Fatal("leaving matches should return to original context")
	}
}

func TestChatUXTranscript(t *testing.T) {
	m := openUXChat(t, 220, 50, &fakeChatAgentRunner{})
	m.chatMessages = []ai.ChatMessage{
		{Role: "user", Content: "First question"},
		{Role: "assistant", Content: "First response"},
		{Role: "user", Content: "Second question"},
	}
	ids := []string{strings.Repeat("界", 70), strings.Repeat("a", 100), strings.Repeat("é", 110), "last-source"}
	m.Update(ChatAgentResponseMsg{Result: agent.ChatResult{Reply: "Start of answer\n" + strings.Repeat("Check the result\n", 56), Summary: &agent.EmailSummary{CitedIDs: ids}}})
	if !strings.Contains(stripANSI(m.renderChatPanel()), "Start of answer") {
		t.Error("long reply should open at its first line")
	}
	for _, size := range [][2]int{{220, 50}, {120, 40}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		m.Update(keyCode(tea.KeyHome))
		top := stripANSI(m.renderChatPanel())
		if !strings.Contains(top, "First question") || !strings.Contains(top, "Second question") {
			t.Errorf("Home did not reach the questions at %d columns", size[0])
		}
		m.Update(keyCode(tea.KeyPgUp))
		if top != stripANSI(m.renderChatPanel()) {
			t.Error("PgUp beyond Home moved the transcript")
		}
		all := top
		for i := 0; i < 8 && m.chatScrollOffset > 0; i++ {
			m.Update(keyCode(tea.KeyPgDown))
			page := stripANSI(m.renderChatPanel())
			assertFitsWidth(t, m.effectiveChatPanelWidth(size[0]), page)
			all += page
		}
		for _, want := range []string{"Sources", "界界", "aaaa", "ééé", "last-source"} {
			if !strings.Contains(all, want) {
				t.Errorf("paging skipped source %q at %d columns", want, size[0])
			}
		}
		m.Update(keyCode(tea.KeyEnd))
		if !strings.Contains(stripANSI(m.renderChatPanel()), "last-source") {
			t.Error("End did not reach latest source")
		}
		m.Update(keyCode(tea.KeyHome))
	}
	m.chatInput.SetValue("follow-up 日本語")
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	if !strings.Contains(stripANSI(m.renderChatPanel()), "First question") {
		t.Error("resize lost the top of the transcript")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(tea.WindowSizeMsg{Width: 86, Height: 24})
	m.Update(keyRunes("g"))
	if !strings.Contains(m.statusMessage, "Chat hidden") {
		t.Fatal("need a narrow terminal explanation")
	}
	m.Update(tea.WindowSizeMsg{Width: 87, Height: 24})
	m.Update(keyRunes("g"))
	if strings.Contains(m.statusMessage, "Chat hidden") || !m.showChat || m.chatInput.Value() != "follow-up 日本語" {
		t.Fatal("obsolete width warning or lost draft after recovery")
	}
}

func TestChatUXSourceInspection(t *testing.T) {
	m := openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	m.chatTools = "mail and memories"
	ready := stripANSI(m.renderChatPanel())
	if !strings.Contains(ready, "Available tools") || strings.Contains(ready, "Sources:") {
		t.Fatal("tools were presented as citations")
	}
	m.chatMessages = []ai.ChatMessage{{Role: "user", Content: "Original question"}}
	m.Update(ChatAgentResponseMsg{Result: agent.ChatResult{
		Reply:   strings.Repeat("A long response\n", 48),
		Summary: &agent.EmailSummary{CitedIDs: []string{"msg-001"}},
	}})
	m.Update(keyCode(tea.KeyHome))
	m.chatInput.SetValue("/sources")
	m.Update(keyCode(tea.KeyEnter))
	inspection := stripANSI(m.renderChatPanel())
	checkBorders := func() {
		t.Helper()
		for _, line := range strings.Split(stripANSI(m.renderMainView()), "\n") {
			if strings.Count(line, "└") >= 2 {
				return
			}
		}
		t.Error("Timeline and Chat should end on the same row")
	}
	checkBorders()
	if !strings.Contains(inspection, "alice@example.com") || !strings.Contains(inspection, "2026-04-01") || !strings.Contains(inspection, "msg-001") {
		t.Fatal("source details missing local sender, date or identifier")
	}
	m.Update(keyCode(tea.KeyEscape))
	checkBorders()
	if !m.showChat || !strings.Contains(stripANSI(m.renderChatPanel()), "Original question") {
		t.Fatal("source inspection lost the earlier reading position")
	}
}
