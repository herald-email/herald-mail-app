package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// These dialogs share one order for rendering, keyboard, paste and mouse
// dispatch. Help temporarily covers its parent without resetting its choices.
type dialogKind string

const (
	dialogNone     dialogKind = ""
	dialogHelp     dialogKind = "Shortcut Help"
	dialogAccounts dialogKind = "Accounts"
	dialogProblem  dialogKind = "Report Problem"
	dialogPrint    dialogKind = "Print Preview"
	dialogCitation dialogKind = "Source Mail"
)

func (m *Model) topDialog() dialogKind {
	if m.showHelp {
		return dialogHelp
	}
	return m.dialogBelowHelp()
}

func (m *Model) dialogBelowHelp() dialogKind {
	switch {
	case m.citation != nil:
		return dialogCitation
	case m.showAccountSwitcher:
		return dialogAccounts
	case m.showProblemReport:
		return dialogProblem
	case m.previewPrintChooser:
		return dialogPrint
	default:
		return dialogNone
	}
}

func (m *Model) handleOverlayKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	switch m.topDialog() {
	case dialogHelp:
		return m.handleShortcutHelpKey(msg)
	case dialogCitation:
		m.handleCitationKey(msg)
		return m, nil, true
	case dialogAccounts:
		return m.handleAccountSwitcherKey(msg)
	case dialogPrint:
		return m.handlePreviewPrintChooserKey(msg)
	case dialogProblem:
		switch shortcutKey(msg) {
		case "esc", "q":
			m.showProblemReport = false
			return m, nil, true
		case "e":
			m.showProblemReport = false
			m.openProblemReportSupportCompose()
			return m, nil, true
		case "s":
			m.showProblemReport = false
			m.statusMessage = "Writing problem report..."
			return m, m.writeProblemReportCmd(), true
		case "c":
			report := formatProblemReport(m.problemReportSnapshot(time.Now()))
			m.statusMessage = "Problem report copied. Paste it into email or the feedback form."
			return m, copyToClipboard(report), true
		case "f":
			m.statusMessage = "Feedback link copied. Open https://herald-mail.app/feedback/ if your terminal does not support links."
			return m, copyToClipboard(problemReportFeedbackURL), true
		}
		return m, nil, true
	}

	if model, cmd, handled := m.handleCalendarInvitationPromptKey(msg); handled {
		return model, cmd, true
	}

	if m.pendingComposeExitPrompt {
		switch shortcutKey(msg) {
		case "k", "K", "y", "Y":
			return m, m.keepComposeExitDraft(), true
		case "d", "D", "n", "N", "delete", "backspace":
			return m, m.discardComposeExitDraft(), true
		case "esc":
			m.clearComposeExitPrompt()
		}
		return m, nil, true
	}

	if m.pendingDeleteConfirm {
		switch shortcutKey(msg) {
		case "y", "Y":
			m.pendingDeleteConfirm = false
			action := m.pendingDeleteAction
			m.pendingDeleteAction = nil
			m.pendingDeleteDesc = ""
			m.pendingDeleteAccounts = nil
			if action != nil {
				return m, action(), true
			}
		case "n", "N", "esc":
			m.pendingDeleteConfirm = false
			m.pendingDeleteAction = nil
			m.pendingDeleteDesc = ""
			m.pendingDeleteAccounts = nil
		}
		return m, nil, true
	}

	if m.pendingUnsubscribe {
		switch shortcutKey(msg) {
		case "y", "Y":
			m.pendingUnsubscribe = false
			action := m.pendingUnsubscribeAction
			m.pendingUnsubscribeAction = nil
			m.pendingUnsubscribeDesc = ""
			if action != nil {
				return m, action(), true
			}
		case "n", "N", "esc":
			m.pendingUnsubscribe = false
			m.pendingUnsubscribeAction = nil
			m.pendingUnsubscribeDesc = ""
		}
		return m, nil, true
	}

	if m.timeline.attachmentSavePrompt {
		switch msg.String() {
		case "enter":
			if m.timeline.body != nil && m.timeline.selectedAttachment < len(m.timeline.body.Attachments) {
				att := &m.timeline.body.Attachments[m.timeline.selectedAttachment]
				path := expandTilde(m.timeline.attachmentSaveInput.Value())
				if suggested, warning, blocked := attachmentSaveCollision(path); blocked {
					m.timeline.attachmentSaveInput.SetValue(suggested)
					m.timeline.attachmentSaveWarning = warning
					m.timeline.attachmentSaveInput.Focus()
					return m, nil, true
				}
				m.timeline.attachmentSavePrompt = false
				m.timeline.attachmentSaveWarning = ""
				m.timeline.attachmentSaveInput.Blur()
				messageID := ""
				if m.timeline.selectedEmail != nil {
					messageID = m.timeline.selectedEmail.MessageID
				}
				return m, saveAttachmentCmd(m.backend, messageID, att, path), true
			}
			m.timeline.attachmentSavePrompt = false
			m.timeline.attachmentSaveWarning = ""
			m.timeline.attachmentSaveInput.Blur()
		case "esc":
			m.timeline.attachmentSavePrompt = false
			m.timeline.attachmentSaveWarning = ""
			m.timeline.attachmentSaveInput.Blur()
		default:
			var cmd tea.Cmd
			m.timeline.attachmentSaveInput, cmd = m.timeline.attachmentSaveInput.Update(msg)
			return m, cmd, true
		}
		return m, nil, true
	}

	if m.timeline.searchMode && m.activeTab == tabTimeline && m.timeline.searchFocus == timelineSearchFocusInput {
		switch msg.String() {
		case "esc":
			m.clearTimelineSearch()
			return m, m.finishChatMatches(), true
		case "enter":
			query := strings.TrimSpace(m.timeline.searchInput.Value())
			if query != "" && query == strings.TrimSpace(m.timeline.searchResultsQuery) && len(m.timeline.searchResults) > 0 {
				m.timeline.searchFocus = timelineSearchFocusResults
				m.timeline.searchInput.Blur()
				m.setFocusedPanel(panelTimeline)
				return m, nil, true
			}
			if query == "" {
				return m, nil, true
			}
			m.timeline.searchToken++
			m.timeline.searchAutoFocusResults = true
			return m, m.performSearchWithToken(m.timeline.searchInput.Value(), m.timeline.searchToken), true
		case "ctrl+i", "tab":
			if strings.TrimSpace(m.timeline.searchInput.Value()) == "" {
				return m, nil, true
			}
			m.timeline.searchToken++
			m.timeline.searchAutoFocusResults = false
			return m, m.performIMAPSearchWithToken(m.timeline.searchInput.Value(), m.timeline.searchToken), true
		case "ctrl+s":
			return m, nil, true
		case "ctrl+c":
			m.cleanup()
			return m, tea.Quit, true
		default:
			var cmd tea.Cmd
			m.timeline.searchInput, cmd = m.timeline.searchInput.Update(msg)
			m.timeline.searchError = ""
			m.timeline.searchAutoFocusResults = false
			m.timeline.searchResultsQuery = ""
			m.timeline.searchToken++
			return m, tea.Batch(cmd, scheduleTimelineSearchDebounce(m.timeline.searchToken, m.timeline.searchInput.Value())), true
		}
	}

	if m.focusedPanel == panelChat && m.showChat {
		if m.chatSourceView != nil {
			command, _ := m.scopedCommand("sources", shortcutKey(msg))
			switch command {
			case CommandSourceOpen:
				v := m.chatSourceView
				return m, m.openCitation("Chat", v.index, len(m.chatCitations), m.lastChatClaim(), v.source), true
			case CommandPaneUp, CommandPaneDown:
				delta := 1
				if command == CommandPaneUp {
					delta = -1
				}
				m.selectChatSource(m.chatSourceView.index + delta)
				return m, nil, true
			case CommandBrowseBack:
				m.chatAnchor = m.chatSourceView.returnTo
				m.chatSourceView = nil
				m.chatWrappedLines = nil
				m.syncChatTimelineHeight()
				return m, nil, true
			case CommandSourcePageUp:
				m.scrollChatHistory(m.chatHistoryPageStep())
			case CommandSourcePageDown:
				m.scrollChatHistory(-m.chatHistoryPageStep())
			case CommandSourceHome, CommandSourceEnd:
				m.jumpChatHistory(command == CommandSourceHome)
			default:
				switch shortcutKey(msg) {
				case "tab", "ctrl+i":
					m.cyclePanel(true)
				case "shift+tab":
					m.cyclePanel(false)
				}
			}
			return m, nil, true
		}
		switch shortcutKey(msg) {
		case "enter":
			if !m.chatWaiting && m.chatAgent != nil {
				cmd := m.submitChat()
				m.syncChatTimelineHeight()
				if cmd == nil {
					return m, nil, true
				}
				if !m.chatStartedAt.IsZero() {
					cmd = tea.Batch(cmd, chatElapsedTickCmd(m.chatStartedAt))
				}
				return m, cmd, true
			}
			return m, nil, true
		case "esc":
			m.showChat = false
			m.chatInput.Blur()
			if m.windowWidth > 0 {
				m.updateTableDimensions(m.windowWidth, m.windowHeight)
			}
			m.setFocusedPanel(m.defaultFocusPanel())
			return m, nil, true
		case "tab", "ctrl+i":
			m.cyclePanel(true)
			return m, nil, true
		case "shift+tab":
			m.cyclePanel(false)
			return m, nil, true
		case "up":
			m.scrollChatHistory(1)
			return m, nil, true
		case "down":
			m.scrollChatHistory(-1)
			return m, nil, true
		case "pgup":
			m.scrollChatHistory(m.chatHistoryPageStep())
			return m, nil, true
		case "pgdown":
			m.scrollChatHistory(-m.chatHistoryPageStep())
			return m, nil, true
		case "home":
			m.jumpChatHistory(true)
			return m, nil, true
		case "end":
			m.jumpChatHistory(false)
			return m, nil, true
		}
		if m.chatAgent == nil {
			return m, nil, true
		}
		var cmd tea.Cmd
		m.chatInput, cmd = m.chatInput.Update(msg)
		return m, cmd, true
	}

	return m, nil, false
}

func (m *Model) handleLogsOverlayKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if !m.showLogs {
		return m, nil, false
	}
	key := shortcutKey(msg)
	command, hasCommand := m.scopedCommand(keyboardScopeGlobal, key)
	switch {
	case key == "L" || key == "esc" || hasCommand && command == CommandLogsToggle:
		m.showLogs = false
		return m, nil, true
	case key == "q":
		return m, m.requestQuit(shortcutKey(msg) == "ctrl+c"), true
	}
	var cmd tea.Cmd
	_, cmd = m.logViewer.Update(msg)
	return m, cmd, true
}

func (m *Model) handleGlobalCommandKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if m.pendingComposeExitPrompt && shortcutKey(msg) != "ctrl+c" {
		return m, nil, false
	}
	if m.shouldHandleProblemReportShortcut(msg) {
		m.showProblemReport = true
		return m, nil, true
	}
	if model, cmd, handled := m.handleAccountSwitcherKey(msg); handled {
		return model, cmd, true
	}
	switch shortcutKey(msg) {
	case "ctrl+c":
		return m, m.requestQuit(shortcutKey(msg) == "ctrl+c"), true
	case "f1":
		if m.canInteractWithVisibleData() && m.activeTab != tabTimeline {
			return m, m.switchToTimeline(), true
		}
		return m, nil, true
	case "f2":
		if m.canInteractWithVisibleData() && m.activeTab != tabContacts {
			return m, m.switchToContacts(), true
		}
		if m.canInteractWithVisibleData() {
			return m, m.loadContacts(), true
		}
		return m, nil, true
	case "f3":
		if m.canInteractWithVisibleData() && m.activeTab != tabContacts {
			return m, m.switchToContacts(), true
		}
		if m.canInteractWithVisibleData() {
			return m, m.loadContacts(), true
		}
		return m, nil, true
	case "f4":
		if m.calendarAvailable && m.canInteractWithVisibleData() && m.activeTab != tabCalendar {
			return m, m.switchToCalendar(), true
		}
		return m, nil, m.calendarAvailable
	case "f5":
		if m.canInteractWithVisibleData() && m.activeTab != tabMemories {
			return m, m.switchToMemories(), true
		}
		if m.canInteractWithVisibleData() {
			return m, m.loadMemoriesExplore(), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) handleBrowseGlobalProfileCommand(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	if !m.shouldRouteBrowseProfileCommands() {
		return m, nil, false
	}
	key := shortcutKey(msg)
	scope := m.activeKeyboardScope()
	if scope != keyboardScopeGlobal {
		if _, ok := m.scopedCommand(scope, key); ok {
			return m, nil, false
		}
	}
	command, ok := m.scopedCommand(keyboardScopeGlobal, key)
	if !ok {
		return m, nil, false
	}
	switch command {
	case CommandAppQuit:
		return m, m.requestQuit(shortcutKey(msg) == "ctrl+c"), true
	case CommandAppRefresh:
		return m, m.refreshActiveBrowseSurface(), true
	case CommandAppSettings:
		return m, m.openSettingsPanel(), true
	case CommandLayoutToggle:
		if m.questionMarkBelongsToTextInput() {
			return m, nil, false
		}
		return m, m.toggleLayout(), true
	case CommandHelpOpen:
		m.showHelp = true
		m.helpScrollOffset = 0
		m.helpSearchActive = false
		m.helpSearch = ""
		return m, nil, true
	case CommandTabTimeline, CommandTabContacts, CommandTabCalendar, CommandTabMemories:
		return m.performTabCommand(command)
	case CommandSidebarToggle:
		return m, m.toggleSidebar(), true
	case CommandLogsToggle:
		return m, m.toggleLogs(), true
	case CommandChatToggle:
		return m, m.toggleChat(), true
	case CommandPaneNext:
		if m.canInteractWithVisibleData() {
			m.cycleBrowsePanel(true)
		}
		return m, nil, true
	case CommandPanePrev:
		if m.canInteractWithVisibleData() {
			m.cycleBrowsePanel(false)
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) shouldRouteBrowseProfileCommands() bool {
	if m.activeTab == tabCompose {
		return false
	}
	if m.contactSearchMode != "" {
		return false
	}
	if m.activeTab == tabMemories && m.memories.searchMode {
		return false
	}
	if m.activeTab == tabCalendar {
		if m.calendarEdit.Active || m.calendarDelete.Active {
			return false
		}
		if (m.calendarView == calendarViewSearch || m.calendarView == calendarViewCrossSearch) && !m.calendarDetailOpen {
			return false
		}
	}
	return true
}

func (m *Model) activeKeyboardScope() string {
	switch m.activeTab {
	case tabTimeline:
		return "timeline"
	case tabContacts:
		return "contacts"
	case tabCalendar:
		return "calendar"
	case tabMemories:
		return "memories"
	default:
		return keyboardScopeGlobal
	}
}

func (m *Model) scopedCommand(scope, key string) (string, bool) {
	if m == nil || m.keyboard == nil {
		return "", false
	}
	return m.keyboard.ResolveScoped(scope, keyboardModeNormal, key)
}

func (m *Model) toggleSidebar() tea.Cmd {
	if m.canInteractWithVisibleData() {
		m.showSidebar = !m.showSidebar
		if m.windowWidth > 0 {
			m.updateTableDimensions(m.windowWidth, m.windowHeight)
		}
		if !m.showSidebar && m.focusedPanel == panelSidebar {
			m.setFocusedPanel(m.defaultFocusPanel())
		}
	}
	return nil
}

func (m *Model) toggleLogs() tea.Cmd {
	if m.canInteractWithVisibleData() {
		m.showLogs = !m.showLogs
	}
	return nil
}

func (m *Model) refreshCurrentFolder() tea.Cmd {
	if !m.loading {
		m.finishTimelineRangeSelection()
		m.revokeImagePreviews()
		m.loading = true
		m.startTime = time.Now()
		m.clearTimelineChatFilter()
		return m.activateCurrentFolder()
	}
	return nil
}

func (m *Model) toggleChat() tea.Cmd {
	if !m.loading {
		if m.windowWidth > 0 && !m.canRenderChat(m.windowWidth) {
			m.statusMessage = chatHiddenWarning
			return nil
		}
		m.showChat = !m.showChat || m.chatResize == chatPaused
		if m.windowWidth > 0 {
			m.updateTableDimensions(m.windowWidth, m.windowHeight)
		}
		if m.showChat {
			m.setFocusedPanel(panelChat)
			m.syncChatTimelineHeight()
		} else {
			m.chatInput.Blur()
			m.setFocusedPanel(m.defaultFocusPanel())
		}
	}
	return nil
}

func (m *Model) handleTabKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	key := shortcutKey(msg)
	switch key {
	case "1", "alt+1":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 0 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[0])
			return model, cmd, true
		}
	case "2", "alt+2":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 1 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[1])
			return model, cmd, true
		}
	case "3", "alt+3":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 2 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[2])
			return model, cmd, true
		}
	case "4":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 3 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[3])
			return model, cmd, true
		}
		return m, nil, false
	case "5":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 4 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[4])
			return model, cmd, true
		}
		return m, nil, true
	case "6":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 5 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[5])
			return model, cmd, true
		}
		return m, nil, true
	case "7":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 6 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[6])
			return model, cmd, true
		}
		return m, nil, true
	case "8":
		if m.timeline.quickReplyOpen && len(m.timeline.quickReplies) > 7 {
			model, cmd := m.openQuickReply(m.timeline.quickReplies[7])
			return model, cmd, true
		}
		return m, nil, true
	}
	if command, ok := m.scopedCommand(keyboardScopeGlobal, key); ok {
		return m.performTabCommand(command)
	}
	return m, nil, false
}

func (m *Model) performTabCommand(command string) (tea.Model, tea.Cmd, bool) {
	switch command {
	case CommandTabTimeline:
		if m.canInteractWithVisibleData() && m.activeTab != tabTimeline {
			return m, m.switchToTimeline(), true
		}
		return m, nil, true
	case CommandTabContacts:
		if m.canInteractWithVisibleData() && m.activeTab != tabContacts {
			return m, m.switchToContacts(), true
		}
		if m.canInteractWithVisibleData() {
			return m, m.loadContacts(), true
		}
		return m, nil, true
	case CommandTabCalendar:
		if m.calendarAvailable && m.canInteractWithVisibleData() && m.activeTab != tabCalendar {
			return m, m.switchToCalendar(), true
		}
		if m.calendarAvailable {
			return m, m.loadCalendarAgenda(), true
		}
		return m, nil, false
	case CommandTabMemories:
		if m.canInteractWithVisibleData() && m.activeTab != tabMemories {
			return m, m.switchToMemories(), true
		}
		if m.canInteractWithVisibleData() {
			return m, m.loadMemoriesExplore(), true
		}
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) handleEscKey() (tea.Model, tea.Cmd) {
	if m.timeline.quickReplyOpen {
		m.clearTimelineQuickReply()
		return m, nil
	}
	if m.previewSelection.Active {
		m.clearPreviewSelection()
		return m, nil
	}
	if m.timeline.visualMode {
		m.clearPreviewSelection()
		return m, nil
	}
	if m.timeline.fullScreen {
		cmd := m.timelineIterm2NativeImageRepaintCmd()
		m.clearTimelineFullScreen()
		return m, cmd
	}
	if m.activeTab == tabTimeline && m.timeline.selectedEmail != nil {
		cmd := m.timelineNativeImageClearCmd()
		m.clearTimelinePreview()
		return m, cmd
	}
	if m.activeTab == tabTimeline && m.timeline.chatFilterMode {
		return m, m.finishChatMatches()
	}
	if m.activeTab == tabTimeline && m.timeline.searchMode {
		if m.timeline.searchFocus == timelineSearchFocusResults {
			m.timeline.searchFocus = timelineSearchFocusInput
			m.timeline.searchInput.Focus()
			m.setFocusedPanel(panelTimeline)
			return m, nil
		}
		cmd := m.timelineNativeImageClearCmd()
		m.clearTimelineSearch()
		return m, tea.Batch(cmd, m.finishChatMatches())
	}
	if m.activeTab == tabTimeline && m.timelineSelectedCount() > 0 {
		m.clearTimelineSelection()
		m.statusMessage = "Selection cleared"
		m.updateTimelineTable()
		return m, nil
	}
	if m.activeTab == tabTimeline && m.timeline.rangeMode {
		m.finishTimelineRangeSelection()
		return m, nil
	}
	if m.activeTab == tabCompose {
		if m.composeAISubjectHint != "" {
			m.composeAISubjectHint = ""
			m.refreshComposeLayout()
		} else if m.composeAIMenu != "" {
			m.composeAIMenu = ""
			m.refreshComposeLayout()
		} else if m.composeAIReviewActive() {
			m.dismissComposeAIReview()
		} else if m.composeAIPanel && (m.composeAIInput.Focused() || m.composeAIResponse.Focused() || m.composeAILoading || m.composeAIDiff != "") {
			m.composeAIPanel = false
			m.composeAIMenu = ""
			m.composeAIDiff = ""
			m.composeAIOriginal = ""
			m.composeAIShowOriginal = false
			m.composeAIInput.Blur()
			m.composeAIResponse.Blur()
			m.refreshComposeLayout()
		} else if m.composeStatus != "" {
			m.composeStatus = ""
		} else if m.composeAIPanel && !m.composeReturnSet && composeHasContent(m) {
			m.composeAIPanel = false
			m.composeAIMenu = ""
			m.composeAIInput.Blur()
			m.composeAIResponse.Blur()
			m.refreshComposeLayout()
		} else {
			return m, m.returnFromCompose()
		}
		return m, nil
	}
	return m, nil
}

func (m *Model) isComposeReplyForwardSubject(subject string, prefix string) string {
	if !strings.HasPrefix(strings.ToLower(subject), prefix) {
		return strings.Title(prefix) + " " + subject
	}
	return subject
}

// Shared browse commands operate on the active workspace, never a hidden mail pane.
func (m *Model) refreshActiveBrowseSurface() tea.Cmd {
	if m.activeTab == tabCalendar {
		m.calendarLoading = true
		m.calendarStatus = "Refreshing calendar agenda..."
		return m.loadCalendarAgenda()
	}
	return m.refreshCurrentFolder()
}

func (m *Model) cycleBrowsePanel(forward bool) {
	if m.activeTab == tabMemories {
		m.cycleMemoriesFocus(forward)
		return
	}
	if m.activeTab == tabContacts && m.contactDetail != nil && m.contactPreviewEmail == nil {
		// There are only two contact panes, so both directions switch panes.
		m.focusContactPane(1 - m.contactFocusPanel)
		return
	}
	if m.activeTab == tabCalendar {
		if !m.calendarDetailOpen {
			delta := 1
			if !forward {
				delta = -1
			}
			m.cycleCalendarFocus(delta)
		}
		return
	}
	m.cyclePanel(forward)
}
