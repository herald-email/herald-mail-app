package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/agent"
)

// Review the exact request. In particular, a retry must not silently include
// a later follow-up draft, the failure text or a newly selected folder.
type chatQuestionReview struct {
	input  agent.ChatInput
	suffix string // Empty when retrying, otherwise a command appended to text.
	offset int
}

func (m *Model) chatCommandWithTick(cmd tea.Cmd) tea.Cmd {
	m.syncChatTimelineHeight()
	if cmd != nil && m.chatWaiting && !m.chatStartedAt.IsZero() {
		return tea.Batch(cmd, chatElapsedTickCmd(m.chatStartedAt))
	}
	return cmd
}

// Function-key Help takes precedence in a text field. Keep the second
// binding discoverable if a profile uses the same key for both actions.
func (m *Model) chatActionKey(command string) string {
	key := m.commandKey("chat", command)
	global, _ := m.scopedCommand(keyboardScopeGlobal, key)
	if key != "" && !(isFunctionHelpKey(key) && global == CommandHelpOpen) && (strings.Contains(key, "+") || len([]rune(key)) > 1) {
		return displayShortcutKey(key, keyDisplayHelp)
	}
	if alt, ok := m.scopedCommand("chat", "ctrl+o"); ok && alt == command {
		return "Ctrl+O"
	}
	return "/" + strings.TrimPrefix(command, "chat.")
}

func (m *Model) handleChatAction(command string) {
	m.chatNotice = ""
	switch command {
	case CommandChatSources:
		if len(m.chatCitations) == 0 {
			m.chatNotice = "No sources for this answer"
			return
		}
		m.openChatSources()
	case CommandChatRetry:
		if m.chatWaiting || m.chatRequest == nil || m.chatAgent == nil {
			m.chatNotice = "No failed request to retry"
			return
		}
		m.chatReview = &chatQuestionReview{input: *m.chatRequest}
	case CommandChatStop:
		if !m.chatWaiting {
			m.chatNotice = "No running request"
			return
		}
		m.chatGeneration++ // A runner can still return after cancellation.
		m.finishChatRequest()
		m.chatNotice = "Stopped"
		if m.chatInput.Value() != "" {
			m.chatNotice += " · draft kept"
		}
	}
}

func chatScopeLabel(folder string, total, selected, width int) string {
	counts := fmt.Sprintf(" · %s · %d selected", countLabel(total, "message", "messages"), selected)
	return truncateVisual(firstNonEmptyString(folder, "Mail"), max(1, width-ansi.StringWidth(counts))) + counts
}

func (m *Model) chatReviewLines() (compactOverlayLayout, []string, int) {
	w, h := m.compactOverlayViewportSize()
	layout := newCompactOverlayLayoutWithMax(w, h, 76, 19)
	lines := strings.Split(ansi.Wrap(ansi.Strip(m.chatReview.input.UserMessage), layout.contentWidth, ""), "\n")
	return layout, lines, max(1, layout.contentHeight-5)
}

func (m *Model) handleChatReviewKey(msg tea.KeyPressMsg) tea.Cmd {
	v := m.chatReview
	switch shortcutKey(msg) {
	case "esc":
		m.chatReview = nil
		m.syncChatTimelineHeight()
	case "enter":
		m.chatReview = nil
		if m.chatAgent == nil || m.chatWaiting || v.input.ScopeCurrent != nil && !v.input.ScopeCurrent() {
			m.chatNotice = "Chat scope changed · review again"
			return nil
		}
		if v.suffix != "" {
			m.chatInput.Reset()
		}
		return m.chatCommandWithTick(m.startChatRequest(v.input))
	default:
		_, lines, visible := m.chatReviewLines()
		switch shortcutKey(msg) {
		case "up":
			v.offset--
		case "down":
			v.offset++
		case "pgup":
			v.offset -= visible
		case "pgdown":
			v.offset += visible
		case "home":
			v.offset = 0
		case "end":
			v.offset = len(lines)
		}
		v.offset = max(0, min(v.offset, len(lines)-visible))
	}
	return nil
}

func (m *Model) renderChatQuestionReview() string {
	layout, lines, visible := m.chatReviewLines()
	v := m.chatReview
	title, detail := "Retry this question?", "Original context · current Chat draft stays here"
	if v.suffix != "" {
		title = "Send as a question?"
		detail = v.suffix + " is part of the text. Esc to edit."
		if v.suffix == "/sources" {
			detail = "Esc to edit · " + m.chatActionKey(CommandChatSources) + " opens Sources from Chat"
		}
	}
	scope := chatScopeLabel(v.input.CurrentFolder, len(v.input.VisibleIDs), len(v.input.SelectedIDs), layout.contentWidth)
	if v.input.ComposeSnapshot != nil {
		detail = "Includes the original Compose draft"
	}
	rows := []string{
		m.theme.Chrome.TitleBar.Style().Bold(true).Render(title + " · " + truncateVisual(m.chatProviderLabel(), layout.contentWidth-26)),
		m.theme.Metadata.Label.Style().Render(scope),
		m.theme.Text.Muted.Style().Render(truncateVisual(detail, layout.contentWidth)),
	}
	start := max(0, min(v.offset, len(lines)-visible))
	end := min(start+visible, len(lines))
	rows = append(rows, lines[start:end]...)
	scroll := ""
	if len(lines) > visible {
		scroll = fmt.Sprintf("↑/↓ scroll · %d–%d of %d", start+1, end, len(lines))
	}
	rows = append(rows, scroll, m.theme.Severity.Info.Style().Bold(true).Render("Enter Send    Esc Cancel    "+m.dialogHelpHint()))
	return m.renderCompactOverlayView(renderCompactOverlayBox(strings.Join(rows, "\n"), layout))
}
