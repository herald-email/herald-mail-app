package app

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/agent"
)

func citedChat(t *testing.T) (*Model, *fakeChatAgentRunner) {
	t.Helper()
	r := &fakeChatAgentRunner{result: agent.ChatResult{Reply: "Mina sends the link", Summary: &agent.EmailSummary{CitedIDs: []string{"msg-001", "msg-002"}}}}
	m := openUXChat(t, 120, 40, r)
	m.chatInput.SetValue("Who sends it?")
	m.Update(m.submitChat()())
	return m, r
}

func TestChatLocalCommandsNeverBecomeQuestions(t *testing.T) {
	for _, c := range []string{"/sources", " /SOURCES ", "/matches", "/retry", "/stop", "/clear", "/clean"} {
		t.Run(c, func(t *testing.T) {
			r := &fakeChatAgentRunner{}
			m := openUXChat(t, 120, 40, r)
			m.chatInput.SetValue(c)
			if cmd := m.submitChat(); cmd != nil {
				cmd()
			}
			if r.calls != 0 || m.chatWaiting || len(m.chatMessages) > 0 || m.chatInput.Value() != "" {
				t.Fatal("sent or retained a local command")
			}
			if c != "/clear" && c != "/clean" && !strings.Contains(strings.ToLower(stripANSI(m.renderChatPanel())), "no ") {
				t.Error("missing unavailable explanation")
			}
		})
	}
}

func TestChatSourcesPreserveDraftAndPriorAnswer(t *testing.T) {
	m, r := citedChat(t)
	r.err = errors.New("failure for test")
	m.chatInput.SetValue("try again")
	m.Update(m.submitChat()())
	m.chatInput.SetValue("Unfinished thought?")
	m.Update(keyCode(tea.KeyLeft))
	for _, key := range []tea.KeyPressMsg{keyCode(tea.KeyF9), keyCtrl('o')} {
		m.Update(key)
		if m.chatSourceView == nil {
			t.Fatal("draft-safe Sources unavailable after a model error")
		}
		if !strings.Contains(m.chatSourceView.text, "Mina sends the link") || strings.Contains(m.chatSourceView.text, "failure for test") {
			t.Fatal("error replaced the original claim")
		}
		m.Update(keyCode(tea.KeyEscape))
	}
	m.Update(keyRunes("!"))
	if m.chatInput.Value() != "Unfinished thought!?" || r.calls != 2 || m.chatWaiting {
		t.Fatal("source action changed draft, cursor or call count")
	}
	m.chatInput.SetValue("/sources")
	if cmd := m.submitChat(); cmd != nil || m.chatSourceView == nil {
		t.Fatal("lost /sources after error")
	}
}

func TestChatSourcesAndPromptSuffix(t *testing.T) {
	m, r := citedChat(t)
	m.chatInput.SetValue("Unfinished thought/sources")
	m.Update(keyCode(tea.KeyEnter))
	if m.chatWaiting || m.chatInput.Value() != "Unfinished thought/sources" || m.topDialog() == dialogNone {
		t.Fatal("submitted the draft as part of a command")
	}
	m.Update(keyCode(tea.KeyEscape))
	if !m.showChat || r.calls != 1 || m.chatWaiting {
		t.Fatal("Esc must return to editing")
	}
	m.chatInput.SetValue("How does /sources work?")
	m.Update(m.submitChat()())
	if r.input.UserMessage != "How does /sources work?" {
		t.Fatal("ordinary question misrouted")
	}
}

func TestChatRetryReviewsOriginalWithoutSendingDraft(t *testing.T) {
	m, r := citedChat(t)
	r.err = errors.New("model unavailable")
	failed := strings.Repeat("Question ", 46) + "last words?"
	m.chatInput.SetValue(failed)
	m.Update(m.submitChat()())
	m.chatInput.SetValue("other draft")
	m.currentFolder = "Sent"
	m.Update(keyCode(tea.KeyF10))
	if m.topDialog() == dialogNone || m.chatWaiting || r.calls != 2 {
		t.Fatal("Retry needs a review step")
	}
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 15})
	m.Update(keyCode(tea.KeyEnd))
	v := stripANSI(m.View().Content)
	for _, want := range []string{"INBOX", "last words?", "Esc", "Retry"} {
		if !strings.Contains(v, want) {
			t.Errorf("review missing %q", want)
		}
	}
	assertFitsWidth(t, 60, v)
	if strings.Contains(v, "Chat hidden") {
		t.Error("visible prompt has a stale resize warning")
	}
	m.Update(keyRunes("?"))
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyEscape))
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	m.Update(keyCode(tea.KeyEnter))
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.Update(keyCode(tea.KeyEscape))
	if m.chatWaiting || m.topDialog() != dialogNone || m.chatInput.Value() != "other draft" || r.calls != 2 {
		t.Fatal("Help, resize or cancellation affected draft")
	}
	m.Update(keyCode(tea.KeyF10))
	r.err = nil
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if !m.chatWaiting || cmd == nil {
		t.Fatal("explicit retry did not run")
	}
	m.Update(keyCode(tea.KeyEnter))
	msgs := collectCommandMessagesForTest(cmd)
	for _, msg := range msgs {
		if res, ok := msg.(ChatAgentResponseMsg); ok {
			m.Update(res)
		}
	}
	if r.calls != 3 || r.input.UserMessage != failed || r.input.CurrentFolder != "INBOX" || len(r.input.History) != 2 || m.chatInput.Value() != "other draft" || m.chatWaiting {
		t.Fatalf("wrong retry scope, calls=%d, folder=%q history=%d", r.calls, r.input.CurrentFolder, len(r.input.History))
	}
}

type blockingChatRunner struct {
	started chan context.Context
	release chan struct{}
}

func (r *blockingChatRunner) Run(ctx context.Context, _ agent.ChatInput) (agent.ChatResult, error) {
	r.started <- ctx
	<-r.release
	return agent.ChatResult{Reply: "stale reply"}, nil
}
func TestChatStopOnceCloseAndLateResult(t *testing.T) {
	r := &blockingChatRunner{make(chan context.Context, 1), make(chan struct{})}
	m := openUXChat(t, 120, 40, r)
	m.chatInput.SetValue("slow")
	cmd := m.submitChat()
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	ctx := <-r.started
	m.chatInput.SetValue("keep me")
	m.Update(keyCode(tea.KeyEscape))
	if ctx.Err() != nil || !m.chatWaiting || m.showChat {
		t.Error("Close should leave request running")
	}
	m.Update(keyRunes("g"))
	m.Update(keyCode(tea.KeyF11))
	gen := m.chatGeneration
	m.Update(keyCode(tea.KeyF11))
	close(r.release)
	select {
	case <-ctx.Done():
	case <-time.After(200 * time.Millisecond):
		t.Error("Stop did not cancel the request context")
	}
	m.Update(<-done)
	if gen != m.chatGeneration || m.chatWaiting || !m.showChat || m.chatInput.Value() != "keep me" || strings.Contains(stripANSI(m.renderChatPanel()), "stale reply") {
		t.Fatal("Stop repeated, closed chat or accepted a late response")
	}
}

func TestChatRecoveryProfileAndScope(t *testing.T) {
	m, r := citedChat(t)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  chat:\n    normal:\n      f3: chat.sources\n      f7: chat.retry\n      f8: chat.stop\n")); err != nil {
		t.Fatal(err)
	}
	m.chatInput.SetValue("fail")
	r.err = errors.New("test error")
	cmd := m.submitChat()
	if !strings.Contains(stripANSI(m.renderKeyHints()), "F8") {
		t.Error("missing custom Stop")
	}
	m.Update(cmd())
	for _, size := range [][2]int{{220, 50}, {120, 40}, {87, 18}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		v := stripANSI(m.View().Content)
		assertFitsWidth(t, size[0], v)
		for _, want := range []string{"F3", "F7", "messages", "selected"} {
			if !strings.Contains(v, want) {
				t.Errorf("%v missing %s", size, want)
			}
		}
	}
	m.Update(keyCode(tea.KeyF3))
	if m.chatSourceView == nil || m.activeTab != tabTimeline {
		t.Error("workspace stole source action")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyF7))
	if m.topDialog() == dialogNone {
		t.Error("retry remap failed")
	}
}

func TestChatRecoveryHelpAndSharedFunctionKey(t *testing.T) {
	m, _ := citedChat(t)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f9: help.open\n")); err != nil {
		t.Fatal(err)
	}
	if hints := stripANSI(m.renderKeyHints()); !strings.Contains(hints, "Ctrl+O") || strings.Contains(hints, "F9: sources") {
		t.Fatalf("conflicting Help and Sources shortcuts: %s", hints)
	}
	m.Update(keyCode(tea.KeyF9))
	help := stripANSI(m.renderShortcutHelpPanel())
	if !m.showHelp || !strings.Contains(help, "Ctrl+O") || strings.Contains(help, "switch tabs") || !strings.Contains(help, "Sources") {
		t.Error("Help should start with usable Chat actions")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCtrl('o'))
	if m.chatSourceView == nil {
		t.Fatal("source alternative not routed")
	}
}

func TestChatSourcesStayWithAnswerDuringDelayedFollowup(t *testing.T) {
	m, r := citedChat(t)
	m.chatInput.SetValue("follow-up")
	r.result = agent.ChatResult{Reply: "different answer"}
	cmd := m.submitChat()
	m.chatInput.SetValue("unfinished")
	m.Update(keyCode(tea.KeyF9))
	if m.chatSourceView == nil {
		t.Fatal("prior answer inaccessible")
	}
	m.Update(cmd())
	m.Update(keyCode(tea.KeyDown))
	view := stripANSI(m.renderChatPanel())
	if !strings.Contains(view, "Sources 2/2") || !strings.Contains(view, "Mina sends the link") || strings.Contains(view, "different answer") {
		t.Fatal("a late answer replaced the open evidence")
	}
	m.Update(keyCode(tea.KeyEscape))
	if m.chatInput.Value() != "unfinished" || len(m.chatCitations) != 0 || r.calls != 2 {
		t.Fatal("late follow-up changed draft or retained stale links")
	}
}

func TestChatRecoveryCommandStatusAndScope(t *testing.T) {
	m := openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	m.chatInput.SetValue("/sources")
	m.Update(keyCode(tea.KeyEnter))
	if p := stripANSI(m.renderChatPanel()); !strings.Contains(p, "No sources") || !strings.Contains(p, "messages") || !strings.Contains(p, "threads") {
		t.Error("missing source feedback or scope units")
	}
	m.Update(tea.PasteMsg{Content: "new question"})
	if strings.Contains(stripANSI(m.renderChatPanel()), "No sources") {
		t.Error("old error covers the new draft")
	}
	m.Update(keyCode(tea.KeyEnter))
	m.chatInput.SetValue("/sources")
	m.Update(keyCode(tea.KeyEnter))
	if !strings.Contains(stripANSI(m.renderChatPanel()), "No sources") || !m.chatWaiting || len(m.chatMessages) != 1 {
		t.Error("local feedback should not disappear during a request")
	}
	m.chatInput.SetValue("/stop")
	m.Update(keyCode(tea.KeyEnter))
	if m.chatWaiting || !strings.Contains(stripANSI(m.renderChatPanel()), "Stopped") {
		t.Error("slash Stop was not local")
	}
	m.chatInput.SetValue("/retry")
	m.Update(keyCode(tea.KeyEnter))
	if m.topDialog() == dialogNone {
		t.Fatal("slash Retry skipped preview")
	}
}

func TestChatRecoveryOnlyShowsAvailableHelp(t *testing.T) {
	for _, runner := range []agent.Runner{nil, &fakeChatAgentRunner{}} {
		m := openUXChat(t, 120, 40, runner)
		m.Update(keyCode(tea.KeyF12))
		help := stripANSI(m.renderShortcutHelpPanel())
		if strings.Contains(help, "Legacy Aliases") || strings.Contains(help, "switch tabs") {
			t.Error("Chat advertises text-entry keys as browse actions")
		}
		if runner == nil && (!strings.Contains(help, "Settings") || strings.Contains(help, "send when ready") || strings.Contains(help, "/sources")) {
			t.Error("setup help offers commands without a provider")
		}
	}
}
