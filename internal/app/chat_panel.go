package app

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/agent"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
)

const (
	chatAgentMaxVisibleIDs         = 50
	chatAgentMaxSelectedIDs        = 50
	chatAgentMaxHistoryTurns       = 20
	chatAgentMaxUserMessageChars   = 4000
	chatAgentMaxHistoryChars       = 2000
	chatAgentMaxComposeHeaderChars = 1000
	chatAgentMaxComposeBodyChars   = 8000
)

var errChatAgentUnavailable = errors.New("Chat agent unavailable: AI provider is disabled or misconfigured")

// submitChat sends the current chat input to the configured Gollem agent runner.
func (m *Model) submitChat() tea.Cmd {
	question := strings.TrimSpace(m.chatInput.Value())
	if question == "" {
		return nil
	}
	if isChatResetCommand(question) {
		m.chatInput.SetValue("")
		m.resetChatConversation()
		return nil
	}
	if m.chatWaiting {
		return nil
	}
	if question == "/sources" && len(m.chatCitations) > 0 {
		m.chatInput.SetValue("")
		m.openChatSources()
		return nil
	}
	if question == "/matches" && m.chatProposal != nil {
		m.chatInput.SetValue("")
		return m.viewChatMatches()
	}
	m.chatInput.SetValue("")
	m.chatCitations = nil
	m.chatProposal = nil
	m.chatAnchor = nil
	m.chatSourceID = m.activeSourceID
	m.chatWaiting = true
	startedAt := time.Now()
	m.chatStartedAt = startedAt
	m.chatScrollOffset = 0

	currentFolder := m.currentFolder // snapshot before goroutine
	previousMessages := append([]ai.ChatMessage(nil), m.chatMessages...)
	generation := m.chatGeneration

	// Append user message to history
	m.ensureChatMessageTiming()
	m.chatMessages = append(m.chatMessages, ai.ChatMessage{
		Role:    "user",
		Content: question,
	})
	m.chatMessageTimes = append(m.chatMessageTimes, chatMessageTiming{})
	m.chatWrappedLines = nil // invalidate wrap cache

	if runner := m.chatAgent; runner != nil {
		input := m.buildChatAgentInput(question, currentFolder, previousMessages)
		logger.Debug("Chat submit: tab=%s question_chars=%d history_turns=%d visible_ids=%d selected_ids=%d compose_snapshot=%t", input.ActiveTab, len([]rune(input.UserMessage)), len(input.History), len(input.VisibleIDs), len(input.SelectedIDs), input.ComposeSnapshot != nil)
		return func() tea.Msg {
			started := time.Now()
			result, err := runner.Run(context.Background(), input)
			logger.Debug("Chat response received: duration=%s error=%t reply_chars=%d timeline_intent=%t summary=%t compose_intent=%t", time.Since(started).Round(time.Millisecond), err != nil, len([]rune(result.Reply)), result.Timeline != nil, result.Summary != nil, result.Compose != nil)
			return ChatAgentResponseMsg{Result: result, Err: err, Generation: generation, StartedAt: startedAt, Elapsed: time.Since(startedAt)}
		}
	}

	return func() tea.Msg {
		return ChatAgentResponseMsg{Err: errChatAgentUnavailable, Generation: generation, StartedAt: startedAt, Elapsed: time.Since(startedAt)}
	}
}

func isChatResetCommand(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "/clear", "/clean":
		return true
	default:
		return false
	}
}

func (m *Model) resetChatConversation() {
	m.chatMatchReturn = nil
	m.chatGeneration++
	m.chatCitations = nil
	m.chatSourceView = nil
	m.chatAnchor = nil
	m.chatProposal = nil
	m.chatWaiting = false
	m.chatMessages = nil
	m.chatMessageTimes = nil
	m.chatWrappedLines = nil
	m.chatWrappedWidth = 0
	m.chatScrollOffset = 0
	m.chatStartedAt = time.Time{}
}

func (m *Model) buildChatAgentInput(question, currentFolder string, history []ai.ChatMessage) agent.ChatInput {
	input := agent.ChatInput{
		UserMessage:     chatAgentBoundedText(question, chatAgentMaxUserMessageChars),
		CurrentFolder:   currentFolder,
		ActiveTab:       chatAgentTabName(m.activeTab),
		VisibleIDs:      m.chatVisibleMessageIDs(chatAgentMaxVisibleIDs),
		SelectedIDs:     m.chatSelectedMessageIDs(chatAgentMaxSelectedIDs),
		ComposeSnapshot: m.chatComposeSnapshot(),
		History:         chatAgentHistory(history, chatAgentMaxHistoryTurns),
	}
	if accounts, ok := m.backend.(backend.AccountAwareBackend); ok {
		active := accounts.ActiveAccount()
		input.ScopeCurrent = func() bool {
			now := accounts.ActiveAccount()
			return active.SourceID == now.SourceID && active.AccountID == now.AccountID
		}
	}
	// Only attach local references for IDs sent as current UI context.
	input.MessageRefs = make(map[string]models.MessageRef)
	allowed := make(map[string]bool)
	for _, id := range input.VisibleIDs {
		allowed[id] = true
	}
	for _, id := range input.SelectedIDs {
		allowed[id] = true
	}
	for _, row := range m.timelineDisplayEmails() {
		if row == nil || !allowed[row.MessageID] {
			continue
		}
		ref := row.MessageRef()
		if prior, ok := input.MessageRefs[row.MessageID]; ok && prior != ref {
			ref = models.MessageRef{}
		}
		input.MessageRefs[row.MessageID] = ref
	}
	return input
}

func chatAgentTabName(tab int) string {
	switch tab {
	case tabTimeline:
		return "timeline"
	case tabCompose:
		return "compose"
	case tabContacts:
		return "contacts"
	case tabCalendar:
		return "calendar"
	case tabMemories:
		return "memories"
	default:
		return ""
	}
}

func (m *Model) chatVisibleMessageIDs(limit int) []string {
	if limit <= 0 {
		return nil
	}
	displayEmails := m.timelineDisplayEmails()
	ids := make([]string, 0, min(len(displayEmails), limit))
	for _, email := range displayEmails {
		if email == nil || strings.TrimSpace(email.MessageID) == "" {
			continue
		}
		ids = append(ids, email.MessageID)
		if len(ids) >= limit {
			break
		}
	}
	return ids
}

func (m *Model) chatSelectedMessageIDs(limit int) []string {
	if limit <= 0 || len(m.timeline.selectedMessageIDs) == 0 {
		return nil
	}
	ids := make([]string, 0, len(m.timeline.selectedMessageIDs))
	for id, selected := range m.timeline.selectedMessageIDs {
		if selected && strings.TrimSpace(id) != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids
}

func (m *Model) chatComposeSnapshot() *agent.ComposeSnapshot {
	if m.activeTab != tabCompose {
		return nil
	}
	return &agent.ComposeSnapshot{
		To:      chatAgentBoundedText(m.composeTo.Value(), chatAgentMaxComposeHeaderChars),
		CC:      chatAgentBoundedText(m.composeCC.Value(), chatAgentMaxComposeHeaderChars),
		BCC:     chatAgentBoundedText(m.composeBCC.Value(), chatAgentMaxComposeHeaderChars),
		Subject: chatAgentBoundedText(m.composeSubject.Value(), chatAgentMaxComposeHeaderChars),
		Body:    chatAgentBoundedText(m.composeBody.Value(), chatAgentMaxComposeBodyChars),
	}
}

func chatAgentHistory(messages []ai.ChatMessage, limit int) []agent.ChatTurn {
	if limit <= 0 || len(messages) == 0 {
		return nil
	}
	if len(messages) > limit {
		messages = messages[len(messages)-limit:]
	}
	turns := make([]agent.ChatTurn, 0, len(messages))
	for _, msg := range messages {
		content := strings.TrimSpace(msg.Content)
		if content == "" {
			continue
		}
		turns = append(turns, agent.ChatTurn{
			Role:    msg.Role,
			Content: chatAgentBoundedText(content, chatAgentMaxHistoryChars),
		})
	}
	return turns
}

func chatAgentBoundedText(value string, limit int) string {
	value = strings.TrimSpace(value)
	if limit <= 0 || value == "" {
		return ""
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "...[truncated]"
}

func (m *Model) ensureChatMessageTiming() {
	for len(m.chatMessageTimes) < len(m.chatMessages) {
		m.chatMessageTimes = append(m.chatMessageTimes, chatMessageTiming{})
	}
	if len(m.chatMessageTimes) > len(m.chatMessages) {
		m.chatMessageTimes = m.chatMessageTimes[:len(m.chatMessages)]
	}
}

func chatElapsedTickCmd(startedAt time.Time) tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg {
		return ChatElapsedTickMsg{StartedAt: startedAt}
	})
}

func chatElapsedLabel(elapsed time.Duration) string {
	if elapsed < 0 {
		elapsed = 0
	}
	return fmtDurationSeconds(elapsed)
}

func fmtDurationSeconds(elapsed time.Duration) string {
	return strconv.FormatInt(int64(elapsed/time.Second), 10) + "s"
}

func (m *Model) chatMessagePrefix(index int, msg ai.ChatMessage) string {
	if msg.Role == "user" {
		return "You: "
	}
	if msg.Role == "assistant" && index >= 0 && index < len(m.chatMessageTimes) && m.chatMessageTimes[index].Set {
		return "AI (" + chatElapsedLabel(m.chatMessageTimes[index].Elapsed) + "): "
	}
	return "AI: "
}

func (m *Model) chatWaitingLabel() string {
	elapsed := time.Duration(0)
	if !m.chatStartedAt.IsZero() {
		elapsed = time.Since(m.chatStartedAt)
	}
	return "Thinking... " + chatElapsedLabel(elapsed)
}

const chatHiddenWarning = "Chat hidden at this size — widen terminal to open it"

type chatResizeState uint8

const (
	chatNormal chatResizeState = iota
	chatHiddenByResize
	chatPaused
)

// A resize alone should not move the user's cursor. Only a deliberate action
// in the exposed workspace should keep focus there when the drawer returns.
func (m *Model) noteHiddenChatInteraction(msg tea.Msg) {
	switch msg := msg.(type) {
	case tea.KeyPressMsg:
		if _, modifier := modifierKeyMod(msg.Code); modifier {
			return
		}
	case tea.PasteMsg, tea.MouseClickMsg, tea.MouseWheelMsg:
	default:
		return
	}
	m.chatResize = chatPaused
}

func (m *Model) chatResumeHint() string {
	hint := m.commandHint(keyboardScopeGlobal, CommandChatToggle, "Resume Chat")
	if hint == "" || m.activeTab == tabCompose {
		return "Click to Resume Chat"
	}
	if m.questionMarkBelongsToTextInput() || !m.shouldRouteBrowseProfileCommands() || m.showLogs {
		return "Esc, then " + hint
	}
	return hint
}

// Reconcile the table with the drawer when status hints wrap to a new height.
// The chat panel reads the layout on every render, but the table caches it.
func (m *Model) syncChatTimelineHeight() {
	if m.activeTab == tabTimeline && m.showChat && m.focusedPanel == panelChat && m.windowWidth > 0 {
		// The table viewport excludes its single rendered header row.
		if height := m.chatPanelContentHeight(); height != m.timelineTable.Height()+1 {
			m.timelineTable.SetHeight(height + 1)
		}
	}
}

func (m *Model) chatHints() string {
	if m.chatSourceView != nil {
		return joinHintSegments(
			m.commandHint("sources", CommandSourceOpen, m.chatSourceView.source.action()),
			m.commandHint("sources", CommandBrowseBack, "back to chat"),
			m.commandHelpPair("sources", CommandPaneUp, CommandPaneDown)+": source",
			"?: help",
		)
	}
	action := "enter: send"
	if m.chatWaiting {
		return joinHintSegments("Wait to send · draft only, no queue", "esc: close chat", "pgup/pgdn: scroll", "tab: next panel")
	} else if m.chatAgent == nil {
		return joinHintSegments("esc: close chat", m.commandHint(keyboardScopeGlobal, CommandAppSettings, "settings after closing"), "tab: next panel")
	} else if m.chatProposal != nil {
		action = joinHintSegments("/matches: view matches", action)
	}
	if len(m.chatCitations) > 0 {
		action = joinHintSegments(action, "/sources: inspect")
	}
	return joinHintSegments(action, "esc: close chat", "pgup/pgdn: scroll", "home/end: jump", "/clear: reset", "tab: next panel", "shift+tab: prev panel")
}

func (m *Model) chatProviderLabel() string {
	if m.chatAgent == nil {
		return "unavailable"
	}
	if m.cfg != nil && !strings.EqualFold(m.cfg.AI.Provider, "disabled") {
		return chatAgentProviderConfig(m.cfg).Provider
	}
	return "test runner"
}

func (m *Model) chatIntroduction() []string {
	if m.chatAgent == nil {
		steps := []string{"Set up Chat", ""}
		if m.demoMode {
			steps = append(steps, "Start Herald without --demo to connect your own mail.", "")
		}
		return append(steps, "Press Esc, then "+m.commandHelpKey(keyboardScopeGlobal, CommandAppSettings)+" to open Settings.", "Choose AI to set up a provider and review sharing.")
	}
	lines := []string{"Ask about your mail", "", "Herald shares the folder, active tab, Timeline IDs and recent conversation with the provider."}
	switch m.activeTab {
	case tabCompose:
		lines = append(lines, "The current draft is included.")
	case tabContacts, tabCalendar, tabMemories:
		lines = append(lines, "The highlighted item is not attached.")
	}
	if m.chatTools != "" {
		lines = append(lines, "", "Available tools · "+m.chatTools, "Citations appear with the answer.")
	}
	return lines
}

// renderChatPanel draws just the visible rows. The same visual lines supply
// Home, End, paging, mouse scrolling and the location indicator.
func (m *Model) renderChatPanel() string {
	w := m.effectiveChatPanelWidth(m.windowWidth)
	h := m.chatPanelContentHeight()
	visible := chatHistoryLineCapacity(h)
	start, end := m.chatRange(w, visible)
	titleStyle := lipgloss.NewStyle().Foreground(m.theme.Severity.Info.ForegroundColor()).Bold(true)
	body := m.theme.Text.Primary.Style()
	muted := m.theme.Text.Muted.Style()
	title := "Chat · " + m.chatProviderLabel()
	if m.chatSourceView != nil {
		title = fmt.Sprintf("Sources %d/%d", m.chatSourceView.index+1, len(m.chatCitations))
	}
	if len(m.chatWrappedLines) > visible {
		title += fmt.Sprintf("  %d–%d/%d", start+1, end, len(m.chatWrappedLines))
	}
	scope := "No provider connected"
	if m.demoMode {
		scope = "Demo mode · Sample mail only"
	}
	if m.chatAgent != nil {
		counts := fmt.Sprintf(" · %d emails · %d selected", len(m.chatVisibleMessageIDs(chatAgentMaxVisibleIDs)), len(m.chatSelectedMessageIDs(chatAgentMaxSelectedIDs)))
		scope = truncateVisual(firstNonEmptyString(m.currentFolder, "Mail"), max(1, w-ansi.StringWidth(counts))) + counts
	}
	if v := m.chatSourceView; v != nil {
		scope = m.commandHelpKey("sources", CommandSourceOpen) + " · " + v.source.action()
	}
	rows := []string{titleStyle.Render(title), muted.Render(scope), strings.Repeat("─", w)}
	if len(m.chatMessages) == 0 {
		for i, line := range m.chatIntroduction() {
			style := body
			if i == 0 {
				style = titleStyle
			}
			for _, part := range strings.Split(ansi.Wrap(line, w, ""), "\n") {
				rows = append(rows, style.Render(part))
			}
		}
	} else {
		for _, line := range m.chatWrappedLines[start:end] {
			if line.offset == 0 && m.chatSourceView == nil {
				prefix := m.chatMessagePrefix(line.message, m.chatMessages[line.message])
				rows = append(rows, titleStyle.Render(prefix)+body.Render(strings.TrimPrefix(line.text, prefix)))
			} else {
				rows = append(rows, body.Render(line.text))
			}
		}
	}
	rows = chatPanelFitRows(rows, h-2)
	status := strings.Repeat("─", w)
	if m.chatWaiting {
		status = titleStyle.Render(m.chatWaitingLabel() + " · Wait to send")
	} else if m.chatSourceView != nil {
		status = titleStyle.Render(m.commandHelpPair("sources", CommandPaneUp, CommandPaneDown) + " · Select source   ? Help")
	} else if m.chatProposal != nil {
		status = titleStyle.Render("/matches · View matches in Timeline")
	}
	rows = append(rows, status)
	input := "Esc · Close Chat"
	if m.chatSourceView != nil {
		input = m.commandHelpKey("sources", CommandBrowseBack) + " · Back to Chat"
	} else if m.chatAgent != nil {
		m.chatInput.SetWidth(max(1, w-lipgloss.Width(m.chatInput.Prompt)))
		field := m.chatInput
		if m.chatWaiting {
			field.Placeholder = "Draft only · no queue"
		}
		input = field.View()
	}
	if m.chatResize == chatPaused {
		input = titleStyle.Render("Paused · " + m.chatResumeHint())
	}
	rows = append(rows, input)
	for i, line := range rows {
		rows[i] = chatPanelFitRow(line, w)
	}
	return strings.Join(rows, "\n")
}

func chatPanelFitRows(rows []string, target int) []string {
	if len(rows) > target {
		rows = rows[:target]
	}
	for len(rows) < target {
		rows = append(rows, "")
	}
	return rows
}

func chatPanelFitRow(row string, width int) string {
	if width <= 0 {
		return ""
	}
	row = strings.ReplaceAll(row, "\n", " ")
	return lipgloss.NewStyle().Width(width).Render(ansi.Truncate(row, width, ""))
}

func (m *Model) chatPanelContentHeight() int {
	contentHeight := m.buildLayoutPlan(m.windowWidth, m.windowHeight).ContentHeight
	if contentHeight < 5 {
		contentHeight = 5
	}
	return contentHeight
}

func chatHistoryLineCapacity(contentHeight int) int {
	// Title, scope, divider, action and draft.
	return max(1, contentHeight-5)
}

// A byte position in a message stays meaningful when the panel rewraps.
// The blank divider before each subsequent turn has offset -1.
type chatPosition struct {
	message int
	offset  int
}
type chatLine struct {
	chatPosition
	text string
}

func (m *Model) ensureChatWrappedLines(width int) {
	if m.chatWrappedLines != nil && m.chatWrappedWidth == width {
		return
	}
	m.ensureChatMessageTiming()
	m.chatWrappedLines = nil
	messages := m.chatMessages
	if m.chatSourceView != nil {
		messages = []ai.ChatMessage{{Content: m.chatSourceView.text}}
	}
	for i, msg := range messages {
		if i > 0 {
			m.chatWrappedLines = append(m.chatWrappedLines, chatLine{chatPosition: chatPosition{i, -1}})
		}
		text := strings.ReplaceAll(ansi.Strip(msg.Content), "\r", "")
		if m.chatSourceView == nil {
			text = m.chatMessagePrefix(i, msg) + text
		}
		offset := 0
		for _, line := range strings.Split(ansi.Wrap(text, width, ""), "\n") {
			if n := strings.Index(text[offset:], line); n >= 0 {
				offset += n
			}
			m.chatWrappedLines = append(m.chatWrappedLines, chatLine{chatPosition{i, offset}, line})
			offset = min(len(text), offset+len(line))
			if offset < len(text) && text[offset] == '\n' {
				offset++
			}
		}
	}
	m.chatWrappedWidth = width
}

func (m *Model) chatRange(width, visible int) (int, int) {
	m.ensureChatWrappedLines(width)
	lines := m.chatWrappedLines
	bottom := max(0, len(lines)-visible)
	start := bottom
	if anchor := m.chatAnchor; anchor != nil {
		next := sort.Search(len(lines), func(i int) bool {
			pos := lines[i].chatPosition
			return pos.message > anchor.message || (pos.message == anchor.message && pos.offset > anchor.offset)
		})
		start = clampInt(next-1, 0, bottom)
	}
	m.chatScrollOffset = bottom - start
	return start, min(len(lines), start+visible)
}

func (m *Model) chatHistoryPageStep() int {
	return max(1, chatHistoryLineCapacity(m.chatPanelContentHeight())-1)
}

func (m *Model) scrollChatHistory(delta int) {
	visible := chatHistoryLineCapacity(m.chatPanelContentHeight())
	start, _ := m.chatRange(m.effectiveChatPanelWidth(m.windowWidth), visible)
	bottom := max(0, len(m.chatWrappedLines)-visible)
	next := clampInt(start-delta, 0, bottom)
	m.chatScrollOffset = bottom - next
	m.chatAnchor = nil
	if next < bottom {
		anchor := m.chatWrappedLines[next].chatPosition
		m.chatAnchor = &anchor
	}
}

func (m *Model) jumpChatHistory(top bool) {
	m.chatAnchor = nil
	if top {
		m.chatAnchor = &chatPosition{}
	}
	m.chatRange(m.effectiveChatPanelWidth(m.windowWidth), chatHistoryLineCapacity(m.chatPanelContentHeight()))
}
