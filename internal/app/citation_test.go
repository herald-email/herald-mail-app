package app

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type citationTestBackend struct {
	stubBackend
	mail            *models.EmailData
	requested, read models.MessageRef
	ctx             context.Context
}

func (b *citationTestBackend) GetEmailByRef(ref models.MessageRef) (*models.EmailData, error) {
	b.requested = ref
	return b.mail, nil
}

func (b *citationTestBackend) GetMessage(ctx context.Context, ref models.MessageRef) (backend.MessageReadResult, error) {
	b.read = ref
	b.ctx = ctx
	return backend.MessageReadResult{Body: &models.EmailBody{TextPlain: "Private evidence\n" + strings.Repeat("More text\n", 30) + "Last paragraph"}}, nil
}

func citationTestModel(t *testing.T) (*Model, *citationTestBackend) {
	t.Helper()
	m, _ := newMemoriesTestModel(t, 80, 18)
	b := &citationTestBackend{mail: &models.EmailData{MessageID: "same", AccountID: "work", SourceID: "work-mail", UID: 22, Folder: "Sent", Sender: "Mina", Subject: "Assessment"}}
	m.backend = b
	m.memories.result.Rows = []memory.ExploreRow{{Title: "Hiring", Summary: "Rae sends the link", Sources: []memory.SourceSummary{
		{Label: "missing", SourceType: memory.SourceEmail, Folder: "INBOX", Snippet: "An earlier claim"},
		{Label: "same", SourceType: memory.SourceSentEmail, Folder: "Sent", AccountID: "work", SourceID: "work-mail", Snippet: strings.Repeat("a long sentence ", 15)},
	}}}
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyDown))
	return m, b
}

func TestCitationMemoryRoundTrip(t *testing.T) {
	m, b := citationTestModel(t)
	if got := stripANSI(m.renderMemoriesSources(45, 3)); !strings.Contains(got, "…") {
		t.Errorf("no truncation marker: %s", got)
	}
	if !strings.Contains(strings.ToLower(stripANSI(m.renderKeyHints())), "locate") {
		t.Error("missing Locate affordance")
	}
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if cmd == nil || !strings.Contains(stripANSI(m.View().Content), "Looking up") {
		t.Fatal("source did not start a cancellable lookup")
	}
	m.Update(cmd())
	if b.requested.MessageID != "same" || b.requested.AccountID != "work" || b.requested.SourceID != "work-mail" || b.read != b.mail.MessageRef() {
		t.Fatalf("wrong scoped fetch: %#v %#v", b.requested, b.read)
	}
	view := stripANSI(m.View().Content)
	for _, s := range []string{"Source 2/2", "Assessment", "Mina", "Private evidence", "feedback"} {
		if !strings.Contains(view, s) {
			t.Errorf("missing %q in %s", s, view)
		}
	}
	m.Update(keyCode(tea.KeyEnd))
	m.Update(keyRunes("?"))
	if !m.showHelp || !strings.Contains(m.shortcutHelpContextTitle(), "Source") {
		t.Fatal("missing contextual help")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyRunes("1"))
	if !strings.Contains(stripANSI(m.View().Content), "Last paragraph") {
		t.Error("lost reader or scroll position")
	}
	m.Update(keyCode(tea.KeyEscape))
	if m.activeTab != tabMemories || !m.memories.sourceOpen || m.memories.sourceIdx != 1 || m.memories.focusPanel != memoriesFocusSources {
		t.Fatal("lost original evidence")
	}
}

func TestCitationCancelAndMismatchedAccount(t *testing.T) {
	m, b := citationTestModel(t)
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("no lookup")
	}
	stale := cmd()
	m.Update(keyCode(tea.KeyEscape))
	if b.ctx == nil || b.ctx.Err() == nil {
		t.Fatal("lookup was not cancelled")
	}
	b.read = models.MessageRef{}
	b.mail.AccountID = "home"
	_, cmd = m.Update(keyCode(tea.KeyEnter))
	m.Update(stale)
	m.Update(cmd())
	got := stripANSI(m.View().Content)
	if b.read.MessageID != "" || !strings.Contains(got, "Unavailable") || !strings.Contains(got, "Rae sends the link") || strings.Contains(got, "Private evidence") {
		t.Fatalf("unsafe fallback: %s", got)
	}
}

func TestCitationChatMissingAndAmbiguous(t *testing.T) {
	m := openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	m.chatMessages = []ai.ChatMessage{{Role: "assistant", Content: "Rae sends the link"}}
	m.chatCitations = []string{"same", "missing"}
	m.timeline.emails = []*models.EmailData{{AccountID: "work", MessageID: "same", Sender: "Work sender"}, {AccountID: "home", MessageID: "same", Sender: "Home sender"}}
	b := &citationTestBackend{}
	m.backend = b
	m.openChatSources()
	if got := stripANSI(m.renderChatPanel()); strings.Contains(got, "Work sender") || !strings.Contains(got, "Ambiguous") {
		t.Errorf("guessed sender: %s", got)
	}
	m.Update(keyRunes("?"))
	if !m.showHelp || !strings.Contains(m.shortcutHelpContextTitle(), "Sources") {
		t.Fatal("missing source help")
	}
	m.Update(keyCode(tea.KeyEscape))
	m.Update(keyCode(tea.KeyDown))
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("no Chat lookup")
	}
	m.Update(cmd())
	got := stripANSI(m.View().Content)
	if !strings.Contains(got, "Source 2/2") || !strings.Contains(got, "Unavailable") || !strings.Contains(got, "Rae sends the link") {
		t.Fatal(got)
	}
	m.Update(keyCode(tea.KeyEscape))
	if !strings.Contains(stripANSI(m.renderChatPanel()), "2/2") {
		t.Error("lost second source")
	}
	m.Update(keyCode(tea.KeyEscape))
	if m.chatSourceView != nil || !m.showChat || len(m.chatMessages) != 1 || b.fetchBodyCalls != 0 {
		t.Fatal("source inspection changed transcript or loaded wrong body")
	}
}

func TestCitationResizeKeepsChatSourceFocus(t *testing.T) {
	m := openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	m.chatMessages = []ai.ChatMessage{{Role: "assistant", Content: "Rae sends the link\n\nSources:\n[1] one\n[2] two"}}
	m.chatCitations = []string{"one", "two"}
	m.openChatSources()
	for i := 0; i < 2; i++ {
		_, cmd := m.Update(keyCode(tea.KeyEnter))
		if cmd == nil {
			t.Fatal("no lookup")
		}
		m.Update(cmd())
		if got := stripANSI(m.View().Content); strings.Contains(got, "Sources:") {
			t.Errorf("duplicated source list in claim: %s", got)
		}
		m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
		m.Update(keyCode(tea.KeyEnd))
		m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
		m.Update(keyCode(tea.KeyEscape))
		m.Update(tea.WindowSizeMsg{Width: 87, Height: 18})
		m.Update(keyCode(tea.KeyEscape))
		if m.focusedPanel != panelChat || m.chatSourceView == nil || m.chatResize != chatNormal {
			t.Fatal("reader navigation paused Chat")
		}
		m.Update(keyCode(tea.KeyDown))
		if m.chatSourceView.index != 1 {
			t.Fatal("Down escaped Sources")
		}
	}
}

func TestCitationCustomOpenAndBack(t *testing.T) {
	m, _ := citationTestModel(t)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  memories:\n    normal:\n      v: source.open\n  sources:\n    normal:\n      b: browse.back\n      w: source.end\n")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(stripANSI(m.renderKeyHints()), "v: Locate mail") {
		t.Fatal("custom open hint missing")
	}
	_, cmd := m.Update(keyRunes("v"))
	if cmd == nil {
		t.Fatal("no custom lookup")
	}
	m.Update(cmd())
	m.Update(keyRunes("w"))
	view := stripANSI(m.View().Content)
	if !strings.Contains(view, "b back") || !strings.Contains(view, "Last paragraph") {
		t.Fatal(view)
	}
	m.Update(keyRunes("b"))
	if m.citation != nil || m.memories.sourceIdx != 1 {
		t.Fatal("custom Back did not restore source")
	}
}

func TestCitationScopedLocalID(t *testing.T) {
	m, b := citationTestModel(t)
	m.accounts = []backend.AccountInfo{{SourceID: "work-mail", AccountID: "work"}, {SourceID: "personal-mail", AccountID: "personal"}}
	m.memories.result.Rows[0].Sources[1] = memory.SourceSummary{SourceType: memory.SourceEmail, Label: b.mail.MessageRef().LocalID}
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	m.Update(cmd())
	if b.read != b.mail.MessageRef() {
		t.Fatalf("wrong local ID lookup: %#v", b.read)
	}
}

func TestCitationHelpFollowsCustomControls(t *testing.T) {
	m := openUXChat(t, 120, 40, &fakeChatAgentRunner{})
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  memories:\n    normal:\n      v: source.open\n  sources:\n    normal:\n      b: browse.back\n      w: source.open\n")); err != nil {
		t.Fatal(err)
	}
	m.chatMessages = []ai.ChatMessage{{Role: "assistant", Content: "Rae sends the link"}}
	m.chatCitations = []string{"one"}
	m.openChatSources()
	m.Update(keyRunes("?"))
	if got := stripANSI(m.renderShortcutHelpPanel()); strings.Contains(got, "switch tabs") || !strings.Contains(got, "Esc back to Chat Sources") {
		t.Errorf("misleading Chat help: %s", got)
	}
	if route := m.helpReturnRoute("Timeline"); !strings.Contains(route, "b to return to Chat") {
		t.Error(route)
	}
	m.Update(keyCode(tea.KeyEscape))
	_, cmd := m.Update(keyRunes("w"))
	if cmd == nil || m.citation == nil {
		t.Fatal("custom open failed")
	}
	if route := m.helpReturnRoute("Timeline"); !strings.Contains(route, "b to return to the source") {
		t.Error(route)
	}
	m.Update(keyRunes("b"))
	for _, entry := range m.shortcutHelpRoutes("Chat").Entries {
		if entry.Key == "Memory sources" && !strings.Contains(entry.Desc, "press v") {
			t.Error("source route hard-codes Enter")
		}
	}
}

func TestCitationReaderReservesLastColumn(t *testing.T) {
	// Drawing through the final cell left a dangling rule to the right of Chat
	// after the reader grew from 80 to 120 columns and closed.
	m, _ := citationTestModel(t)
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	m.Update(cmd())
	for _, w := range []int{80, 120, 220} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		for _, line := range strings.Split(stripANSI(m.renderCitation()), "\n") {
			if ansi.StringWidth(line) >= w {
				t.Fatalf("reader fills final cell at %d: %q", w, line)
			}
		}
	}
}
