package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/ai"
)

const titleTabGap = " "

func (m *Model) topSyncStripSegments() (string, string) {
	message, failed := m.syncProgressText()
	if failed {
		return "Sync failed", message
	}
	if message == "" {
		return "Live sync in progress", "waiting for IMAP updates"
	}

	if strings.HasPrefix(message, "Opening ") {
		folder := strings.TrimSuffix(strings.TrimPrefix(message, "Opening "), "...")
		if folder == "" {
			folder = displayFolderName(m.currentFolder)
		}
		return "IMAP connected", fmt.Sprintf("opening %s — another mail client may be busy", folder)
	}

	if strings.HasPrefix(message, "Checking sync state in ") {
		rest := strings.TrimSuffix(strings.TrimPrefix(message, "Checking sync state in "), "...")
		folder := rest
		detail := "reading mailbox state"
		if idx := strings.Index(rest, " ("); idx >= 0 {
			folder = rest[:idx]
			detail = strings.Trim(rest[idx+1:], "()")
		}
		if folder == "" {
			folder = displayFolderName(m.currentFolder)
		}
		return fmt.Sprintf("Syncing %s", folder), detail
	}

	if strings.HasPrefix(message, "Checking for new mail in ") {
		folder := strings.TrimSuffix(strings.TrimPrefix(message, "Checking for new mail in "), "...")
		if folder == "" {
			folder = displayFolderName(m.currentFolder)
		}
		return fmt.Sprintf("Syncing %s", folder), "comparing cache with live mailbox"
	}

	if strings.HasPrefix(message, "Refreshing ") {
		folder := strings.TrimSuffix(strings.TrimPrefix(message, "Refreshing "), " from the server...")
		if folder == "" {
			folder = displayFolderName(m.currentFolder)
		}
		return fmt.Sprintf("Refreshing %s", folder), "rebuilding local view from the server"
	}

	if strings.HasPrefix(message, "Fetching ") && strings.Contains(message, " new emails for ") {
		rest := strings.TrimSuffix(strings.TrimPrefix(message, "Fetching "), "...")
		parts := strings.SplitN(rest, " new emails for ", 2)
		if len(parts) == 2 {
			return fmt.Sprintf("Syncing %s", parts[1]), fmt.Sprintf("preparing %s new rows", parts[0])
		}
	}

	if strings.HasPrefix(message, "Fetched ") && m.progressInfo.Total > 0 {
		return fmt.Sprintf("Syncing %s", displayFolderName(m.currentFolder)), fmt.Sprintf("%d/%d new rows cached", m.progressInfo.Current, m.progressInfo.Total)
	}

	if strings.HasPrefix(message, "No new mail in ") {
		return fmt.Sprintf("%s is current", displayFolderName(m.currentFolder)), "nothing new to load"
	}

	if strings.HasPrefix(message, "Generating statistics") {
		return fmt.Sprintf("Finalizing %s", displayFolderName(m.currentFolder)), "refreshing sender stats and counts"
	}

	if strings.HasPrefix(message, "Found ") && strings.Contains(message, " senders") {
		if !m.syncCountsSettled {
			return fmt.Sprintf("Refreshing %s", displayFolderName(m.currentFolder)), strings.ToLower(message)
		}
		return fmt.Sprintf("%s synced", displayFolderName(m.currentFolder)), strings.ToLower(message)
	}

	return "Live sync in progress", message
}

func (m *Model) schedulerStatus() ai.SchedulerStatus {
	if m.classifier == nil {
		return ai.SchedulerStatus{}
	}
	reporter, ok := m.classifier.(ai.StatusReporter)
	if !ok {
		return ai.SchedulerStatus{}
	}
	return reporter.AIStatus()
}

func (m *Model) renderAIStatusChip() string {
	if m.chatWaiting {
		return m.theme.Severity.Info.Style().Render("Chat working")
	}
	if m.aiModelWarning != nil && m.aiModelWarning.Err() != nil {
		return m.theme.Severity.Error.Style().Render(fmt.Sprintf("%-10s", "AI down"))
	}
	if m.classifier == nil {
		if m.demoMode {
			return ""
		}
		if m.aiMissingCredential() {
			return m.theme.Text.Dim.Style().Render(fmt.Sprintf("%-10s", "AI no key"))
		}
		return m.theme.Text.Dim.Style().Render("AI: off")
	}
	status := m.schedulerStatus()
	label := "idle"
	switch status.DisplayKind() {
	case ai.TaskKindEmbedding:
		label = "embed"
	case ai.TaskKindClassification:
		label = "tag"
	case ai.TaskKindQuickReply:
		label = "reply"
	case ai.TaskKindSemanticSearch:
		label = "search"
	case ai.TaskKindChat:
		label = "chat"
	case ai.TaskKindMemoryExtraction:
		label = "memory"
	case "deferred":
		label = "defer"
	case "unavailable":
		label = "down"
	}
	chip := fmt.Sprintf("%-10s", "AI "+label)
	style := m.theme.Severity.Info.Style()
	switch label {
	case "idle":
		style = m.theme.Text.Dim.Style()
	case "defer":
		style = m.theme.Badges.Demo.Style()
	case "down":
		style = m.theme.Severity.Error.Style()
	}
	return style.Render(chip)
}

func (m *Model) aiMissingCredential() bool {
	if m.cfg == nil {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(m.cfg.AI.Provider)) {
	case "claude":
		return strings.TrimSpace(m.cfg.Claude.APIKey) == ""
	case "openai":
		return strings.TrimSpace(m.cfg.OpenAI.APIKey) == ""
	default:
		return false
	}
}

func (m *Model) renderTitleBar(width int) string {
	if width <= 0 {
		width = 80
	}
	prefix, tabs := m.titleBarParts(width)
	line := truncateVisual(prefix+strings.Join(tabs, ""), width)
	if missing := width - ansi.StringWidth(line); missing > 0 {
		line += strings.Repeat(" ", missing)
	}
	return line
}

func (m *Model) renderTabBar() string {
	_, tabs := m.titleBarParts(m.windowWidth)
	return strings.Join(tabs, "")
}

// The mouse uses these same rendered spans, including any remapped keys.
// Reduce padding before shortening an account name or clipping a tab.
func (m *Model) titleBarParts(width int) (string, []string) {
	if width <= 0 {
		width = 80
	}
	prefix := m.headerStyle.Render("Herald") + titleTabGap
	account := m.activeAccountLabel()
	tabs := m.visibleTopLevelTabNavigation()
	labels := make([]string, len(tabs))
	free := width - ansi.StringWidth(prefix)
	for i, item := range tabs {
		labels[i] = m.tabBarLabel(item)
		free -= ansi.StringWidth(labels[i]) + 4
	}
	left, right := 2, 2
	if free < 0 || (account != "" && free < ansi.StringWidth(account)+3) {
		left, right = 1, 1
		for i, label := range labels {
			labels[i] = strings.Replace(label, "  ", " ", 1)
			free += 3
		}
		if free < 0 || (account != "" && free < 7) {
			left = 0
			free += len(tabs)
		}
	}
	if account != "" && free >= 5 {
		prefix += m.theme.Chrome.TabInactive.Style().Padding(0, 1).Render(truncateVisual(account, free-3)) + titleTabGap
	}
	for i, item := range tabs {
		role := m.theme.Chrome.TabInactive
		if m.activeTab == item.tab {
			role = m.theme.Chrome.TabActive
		}
		labels[i] = role.Style().Padding(0, right, 0, left).Render(labels[i])
	}
	return prefix, labels
}

func (m *Model) renderTopSyncStrip() string {
	if !m.hasTopSyncStrip() {
		return ""
	}

	w := m.windowWidth
	if w <= 0 {
		w = 80
	}

	title, detail := m.topSyncStripSegments()
	line := fmt.Sprintf(" %s  │  %s", title, detail)

	return m.theme.Chrome.TopSyncStrip.Style().
		Width(w).
		Padding(0, 1).
		Render(safeChromeLine(line, w-2))
}

// renderStatusBar renders the persistent bottom status bar
func (m *Model) renderStatusBar() string {
	if m.quitConfirmationActive() {
		return m.renderQuitWarning()
	}
	// Reply/forward Compose exit confirmation asks before creating or removing drafts.
	if m.pendingComposeExitPrompt {
		w := m.windowWidth
		if w <= 0 {
			w = 80
		}
		line := strings.TrimSuffix(m.pendingComposeExitDesc, "?") + " or discard it?"
		return m.theme.Severity.Caution.Style().
			Width(w).
			Padding(0, 1).
			Render(safeChromeLine(line, w-2))
	}
	// Deletion/archive confirmation prompt overrides everything
	if m.pendingDeleteConfirm {
		w := m.windowWidth
		if w <= 0 {
			w = 80
		}
		line := m.pendingDeleteDesc
		space := max(12, w-5-ansi.StringWidth(line))
		if accounts := accountCountSummary(m.pendingDeleteAccounts, space); accounts != "" {
			line = accounts + " · " + line
		} else if account := m.activeAccountLabel(); account != "" {
			line = truncateVisual(account, min(24, space)) + " · " + line
		}
		return m.theme.Severity.Destructive.Style().
			Width(w).
			Padding(0, 1).
			Render(safeChromeLine(line, w-2))
	}
	// Unsubscribe confirmation prompt overrides everything
	if m.pendingUnsubscribe {
		w := m.windowWidth
		if w <= 0 {
			w = 80
		}
		line := m.pendingUnsubscribeDesc
		if ansi.StringWidth(line) > w-2 {
			line = "Unsubscribe · " + senderAddress(m.unsubscribeReview.sender)
		}
		return m.theme.Severity.Caution.Style().
			Width(w).
			Padding(0, 1).
			Render(safeChromeLine(line, w-2))
	}

	filterPrefix := m.timelineFilterPrefix()
	w := m.windowWidth
	if w <= 0 {
		w = 80
	}
	compactChrome := w <= 80

	if m.activeTab == tabCalendar && !m.showLogs {
		line := m.calendarStatusLine()
		if hover := m.terminalLinkHoverStatus(); hover != "" {
			line = joinHintSegments(hover, line)
		}
		return m.theme.Chrome.StatusBar.Style().
			Width(w).
			Padding(0, 1).
			Render(truncateVisual(line, w-2))
	}

	// Folder breadcrumb
	folderParts := strings.Split(displayFolderName(m.currentFolder), "/")
	breadcrumb := strings.Join(folderParts, " › ")
	statusRole := m.theme.Chrome.StatusBar
	if m.accountSignInWarning() != "" {
		statusRole = m.theme.Severity.Destructive
	}

	var parts []string
	if m.activeTab == tabCompose && !m.showLogs {
		title := "New message"
		switch m.composeExitDraftKind() {
		case "reply":
			title = "Reply"
		case "forward":
			title = "Forward"
		}
		if m.composeDraftRef.MessageID != "" {
			title = "Draft"
			if !m.composeAccountPickerVisible() {
				if from := mailHeaderText(m.composeFromAddress()); from != "" {
					title += " · From " + from
				}
			}
		}
		parts = append(parts, title)
	}
	msg := strings.TrimSpace(m.statusMessageForActiveTab())
	if m.activeTab == tabTimeline && !m.showLogs {
		searchWidth := w - 2
		if selected := m.timelineSelectionStatus(w / 2); selected != "" {
			parts = append(parts, selected)
			searchWidth -= ansi.StringWidth(selected) + 5
			if msg == moveSelectionNotice || msg == labelSelectionNotice {
				parts = append(parts, msg)
				msg = ""
			}
		}
		if m.timeline.searchMode {
			parts = append(parts, m.timelineSearchStatus(searchWidth))
		}
	}
	if hover := m.terminalLinkHoverStatus(); hover != "" {
		parts = append(parts, chromeBarPart(statusRole, m.theme.Severity.Info.Style().Render(hover)))
	}
	messagePart := len(parts)
	savedPath, saved := strings.CutPrefix(msg, attachmentSavedPrefix)
	if msg != "" && !(m.demoMode && msg == "Demo data loaded") {
		parts = append(parts, chromeBarPart(statusRole, m.theme.Severity.Info.Style().Render(msg)))
	}
	var badges []string
	if m.demoMode {
		badges = append(badges, chromeBarPart(statusRole, m.theme.Badges.Demo.Style().Render("[DEMO]")))
	}
	if m.dryRun {
		badges = append(badges, chromeBarPart(statusRole, m.theme.Badges.DryRun.Style().Render("[DRY RUN]")))
	}
	// Timeline badges must survive a narrow window even when the reader
	// has room for expanded metadata. Fit optional details as whole items.
	compact := m.activeTab == tabTimeline || m.compactLayout(m.windowHeight) || saved
	if compact {
		parts = append(parts, badges...)
	}
	primary := len(parts)
	if account := m.activeAccountLabel(); account != "" {
		parts = append(parts, account)
	}
	if m.activeTab != tabTimeline || !m.timeline.searchMode {
		parts = append(parts, breadcrumb)
	}
	if chip := m.renderAIStatusChip(); chip != "" {
		parts = append(parts, chromeBarPart(statusRole, chip))
	}
	if m.classifying {
		parts = append(parts, fmt.Sprintf("tag %d/%d", m.classifyDone, m.classifyTotal))
	}
	if m.embeddingTotal > 0 && m.embeddingDone < m.embeddingTotal {
		parts = append(parts, fmt.Sprintf("embed %d/%d", m.embeddingDone, m.embeddingTotal))
	}
	if m.loading {
		if message, _ := m.syncProgressText(); message != "" {
			parts = append(parts, message)
		}
	}

	// Folder counts
	if st, ok := m.folderStatus[m.currentFolder]; ok && !m.timelineSearchesAllFolders() {
		parts = append(parts, formatFolderCountsStatus(st.Unseen, st.Total, m.loading && !m.syncCountsSettled, compactChrome))
	}

	// Deletion/archive progress
	if m.deleting {
		completed := m.deletionsTotal - m.deletionsPending
		status := "Deleting"
		if m.deletionIsArchive {
			status = "Archiving"
		}
		if m.connectionLost {
			status += " (reconnecting…)"
		}
		if m.deletionProgress.Sender != "" {
			parts = append(parts, fmt.Sprintf("%s %s  %d/%d", status, m.deletionProgress.Sender, completed, m.deletionsTotal))
		} else {
			parts = append(parts, fmt.Sprintf("%s…  %d/%d", status, completed, m.deletionsTotal))
		}
	}

	parts = m.appendTimelineStatusParts(parts)

	// Sync status
	switch m.syncStatusMode {
	case "idle":
		parts = append(parts, "↻ live")
	case "polling-accounts":
		parts = append(parts, "↻ inboxes")
	case "polling":
		if m.syncCountdown > 0 {
			parts = append(parts, fmt.Sprintf("↻ %ds", m.syncCountdown))
		}
	}

	if !compact {
		parts = append(parts, badges...)
	}

	if m.vimFieldProfileActive() && m.activeTab == tabCompose {
		mode := strings.ToUpper(m.fieldKeyMode)
		if mode == "" {
			mode = "NORMAL"
		}
		parts = append(parts, mode)
		parts = append(parts, "Keys: "+m.keyboardProfileLabel())
	} else if label := previewSelectionStatusLabel(m.previewSelection); label != "" {
		parts = append(parts, label)
	} else if profile := m.keyboardProfileLabel(); profile != "Default" {
		parts = append(parts, "Keys: "+profile)
	}

	// Logs indicator
	if m.showLogs {
		parts = append(parts, "Logs ON")
	}

	// Sidebar auto-hidden indicator
	if m.sidebarTooWide {
		parts = append(parts, sidebarHiddenStatusNotice(compactChrome))
	}

	line := filterPrefix + strings.Join(parts, "  │  ")
	if compact && ansi.StringWidth(line) > w-2 {
		// Keep messages and mode badges first, then fit whole details.
		// appendTimelineStatusParts prepends the mouse-mode notice.
		if m.timeline.mouseMode {
			primary++
			messagePart++
		}
		line = filterPrefix + strings.Join(parts[:primary], " │ ")
		// Shorten the directory first so the extension and mode badges stay
		// visible. Allow a cell for the ellipsis and one for a wide glyph.
		if excess := ansi.StringWidth(line) - (w - 2); saved && excess > 0 && excess+2 < ansi.StringWidth(savedPath) {
			short := attachmentSavedPrefix + ansi.TruncateLeft(savedPath, excess+2, "…")
			parts[messagePart] = chromeBarPart(statusRole, m.theme.Severity.Info.Style().Render(short))
			line = filterPrefix + strings.Join(parts[:primary], " │ ")
		}
		for _, part := range parts[primary:] {
			next := line
			if line != "" && line != filterPrefix {
				next += " │ "
			}
			next += strings.TrimSpace(part)
			if ansi.StringWidth(next) <= w-2 || line == filterPrefix {
				line = next
			}
		}
	}
	return statusRole.Style().
		Width(w).
		Padding(0, 1).
		Render(truncateVisual(line, w-2))
}

func chromeBarPart(barRole ThemeStyle, rendered string) string {
	if barRole.Reverse || barRole.Background != nil {
		return ansi.Strip(rendered)
	}
	return rendered
}

func formatFolderCountsStatus(unseen, total int, unsettled, compact bool) string {
	if compact {
		if unsettled {
			return fmt.Sprintf("%du/%dt…", unseen, total)
		}
		return fmt.Sprintf("%du/%dt", unseen, total)
	}
	if unsettled {
		return fmt.Sprintf("%d unread / %d total…", unseen, total)
	}
	return fmt.Sprintf("%d unread / %d total", unseen, total)
}

func sidebarHiddenStatusNotice(compact bool) string {
	if compact {
		return "sidebar hidden"
	}
	return "sidebar hidden (too narrow - widen terminal or press B)"
}

func wrapChromeSegments(text string, width, maxLines int) []string {
	if width <= 0 {
		width = 1
	}
	if maxLines < 1 {
		maxLines = 1
	}
	parts := strings.Split(text, "  │  ")
	if len(parts) == 0 {
		return []string{""}
	}

	lines := []string{}
	current := ""
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		candidate := part
		if current != "" {
			candidate = current + "  │  " + part
		}
		if ansi.StringWidth(candidate) <= width {
			current = candidate
			continue
		}
		if current != "" {
			lines = append(lines, current)
			if len(lines) == maxLines {
				lines[len(lines)-1] = truncateVisual(lines[len(lines)-1], width)
				return lines
			}
		}
		current = truncateVisual(part, width)
	}
	if current != "" {
		lines = append(lines, current)
	}
	if len(lines) == 0 {
		lines = append(lines, truncateVisual(text, width))
	}
	if len(lines) > maxLines {
		lines = lines[:maxLines]
		lines[len(lines)-1] = truncateVisual(lines[len(lines)-1], width)
	}
	return lines
}

func renderChromeLines(lines []string, width int, role ThemeStyle) string {
	if width <= 0 {
		width = 80
	}
	style := role.Style().
		Width(width).
		Padding(0, 1)
	rendered := make([]string, 0, len(lines))
	for _, line := range lines {
		rendered = append(rendered, style.Render(safeChromeLine(line, width-2)))
	}
	return strings.Join(rendered, "\n")
}

func (m *Model) statusMessageForActiveTab() string {
	if warning := m.accountSignInWarning(); warning != "" {
		return warning
	}
	if m.chatResize == chatHiddenByResize && m.chatReview == nil {
		return chatHiddenWarning
	}
	if m.activeTab == tabContacts && strings.TrimSpace(m.contactStatusMessage) != "" {
		return m.contactStatusMessage
	}
	if m.activeTab == tabMemories && strings.TrimSpace(m.memories.status) != "" {
		return m.memories.status
	}
	return m.statusMessage
}

func (m *Model) renderStatusHintDivider() string {
	w := m.windowWidth
	if w <= 0 {
		w = 80
	}
	return m.theme.Chrome.HintBar.Style().
		Width(w).
		Render(safeChromeLine(strings.Repeat("─", w), w))
}

// renderKeyHints renders the context-sensitive key hint line
func (m *Model) renderKeyHints() string {
	plan := m.buildLayoutPlan(m.windowWidth, m.windowHeight)
	return renderChromeLines(plan.HintRows, plan.Width, m.theme.Chrome.HintBar)
}

func (m *Model) rawKeyHints(chrome ChromeState) string {
	return m.rawKeyHintsForWidth(m.windowWidth, chrome)
}

func (m *Model) keyHintRows(width int, chrome ChromeState, compact bool) []string {
	if m.quitConfirmationActive() {
		return []string{"Esc: cancel"}
	}
	if m.mailLabels != nil {
		return wrapChromeSegments(m.mailLabels.hints(), max(1, width-2), 2)
	}
	if m.mailMove != nil {
		return wrapChromeSegments(m.mailMove.hints(), max(1, width-2), 2)
	}
	if width <= 0 {
		width = 80
	}
	if m.showHelp {
		return wrapChromeSegments(m.shortcutHelpHintBarText(), width-2, 2)
	}
	if m.chatReview != nil {
		return wrapChromeSegments("Enter: send  │  Esc: cancel  │  "+m.dialogHelpHint(), width-2, 2)
	}
	if m.showAccountSwitcher {
		return wrapChromeSegments("up/down: move  │  enter: switch account  │  "+m.commandHelpKey("accounts", CommandAccountSignIn)+": sign in / credentials  │  esc: close", width-2, 2)
	}
	hints := m.rawKeyHintsForWidth(width, chrome)
	// Search has a dedicated input row. Editors and confirmations must keep a
	// visible way to open Help without intercepting punctuation.
	inSearch := m.activeTab == tabTimeline && m.timeline.searchMode && m.timeline.searchFocus == timelineSearchFocusInput
	confirmation := m.pendingComposeExitPrompt || m.pendingDeleteConfirm || m.pendingUnsubscribe || m.activeTab == tabCalendar && m.calendarDelete.Active
	if !m.showSettings && !m.showProblemReport && !m.previewPrintChooser && !chrome.ShowLogs &&
		(confirmation || !inSearch && m.questionMarkBelongsToTextInput() && !m.composeAIReviewActive()) {
		help := m.functionHelpHint()
		if files := m.activeReaderAttachments(); files.attachmentSavePrompt && files.detail != "" {
			help += "/details"
		}
		hints = joinHintSegments(help, hints)
	}
	// Dialogs and text fields own their keys. A transient Shift from opening
	// Settings or typing uppercase must never replace their instructions.
	if m.showSettings || m.showProblemReport || m.previewPrintChooser || m.pendingComposeExitPrompt ||
		m.pendingDeleteConfirm || m.pendingUnsubscribe || m.activeReaderAttachments().attachmentSavePrompt ||
		m.activeTab == tabCompose && m.attachmentInputActive ||
		m.activeTab == tabContacts && m.contactSearchMode != "" && !chrome.ShowLogs ||
		m.activeTab == tabCalendar && m.calendarDelete.Active ||
		chrome.FocusedPanel == panelChat && chrome.ShowChat {
		return wrapChromeSegments(hints, width-2, 2)
	}
	if inSearch && !chrome.ShowLogs {
		if m.activeModifierHintLayer() != modifierHintCtrl {
			return m.timelineSearchRows(width - 2)
		}
	} else if m.questionMarkBelongsToTextInput() && m.activeTab != tabCompose && m.activeHintMods == 0 {
		return wrapChromeSegments(hints, width-2, 2)
	}
	if m.shouldAdvertiseShortcutHelp() {
		hints = joinHintSegments(m.modifierHelpHint(), hints)
	}
	if layer := m.activeModifierHintLayer(); layer != modifierHintNone {
		hints = m.modifierHintText(layer, chrome, hints)
		return wrapModifierSegments(hints, width-2, 2)
	}
	if chrome.ActiveTab == tabTimeline && !chrome.ShowLogs {
		if line := m.fitTimelineHints(hints, width-2, chrome.FocusedPanel, compact); line != "" {
			return []string{line}
		}
	}
	return wrapChromeSegments(hints, width-2, 2)
}

// Tighter separators can keep Search on the same line even in a tall
// window. Only condense individual controls when height is also scarce.
func (m *Model) fitTimelineHints(hints string, width, focus int, compact bool) string {
	separator := "  │  "
	line := hints
	if ansi.StringWidth(line) > width {
		separator = "  "
		line = strings.ReplaceAll(hints, "  │  ", separator)
	}
	if compact && ansi.StringWidth(line) > width && m.timeline.selectedEmail != nil && !m.timeline.searchMode {
		if focus == panelPreview {
			line = strings.Replace(line, m.timelineAction(CommandPreviewFullScreen, "full-screen"), m.timelineAction(CommandPreviewFullScreen, "full"), 1)
		} else if focus == panelTimeline {
			// With a reader open, prioritize moving to it and closing it.
			if action := m.timelineAction(CommandComposeNew, "new"); action != "" {
				line = strings.Replace(line, separator+action+separator, separator, 1)
			}
		}
	}
	if ansi.StringWidth(line) > width {
		return "" // retain the regular two rows for longer sets of controls
	}
	if key := m.commandHelpKey(keyboardScopeGlobal, CommandLayoutToggle); compact && key != "" && !m.timeline.searchMode {
		if extra := separator + key + ": layout"; ansi.StringWidth(line+extra) <= width {
			line += extra
		}
	}
	return line
}

func (m *Model) rawKeyHintsForWidth(w int, chrome ChromeState) string {
	if w <= 0 {
		w = 80
	}
	var hints string
	timelineHints, hasTimelineHints := m.timelineKeyHints(chrome)
	if m.showSettings && m.settingsPanel != nil {
		hints = m.settingsPanel.keyHints()
	} else if m.showProblemReport {
		hints = joinHintSegments("e: email support", "c: copy report/logs", "s: save report", "f: copy feedback link", "esc: close")
	} else if m.previewPrintChooser {
		return m.previewPrintHints()
	} else if m.pendingComposeExitPrompt {
		return "[k/y] keep draft  │  [d/n] discard  │  esc: cancel"
	} else if m.pendingUnsubscribe && m.pendingUnsubscribeAction == nil {
		return "Esc: back to mail"
	} else if m.pendingDeleteConfirm || m.pendingUnsubscribe {
		hints = "[y] confirm  │  [n/Esc] cancel"
	} else if chrome.FocusedPanel == panelChat && chrome.ShowChat {
		return m.chatHints()
	} else if m.activeTab == tabCompose && m.attachmentInputActive {
		return m.composeAttachmentHints()
	} else if m.activeReaderAttachments().attachmentSavePrompt {
		hints := "Enter: save attachment  │  Esc: cancel"
		if m.savePathHasEmojiMarker() {
			hints = joinHintSegments(hints, "[] = emoji")
		}
		return hints
	} else if chrome.ShowLogs {
		hints = joinHintSegments(
			fmt.Sprintf("%s/esc: close logs", displayShortcutKey(m.commandKey(keyboardScopeGlobal, CommandLogsToggle), keyDisplayHint)),
			m.movementHint("timeline", "scroll"),
			m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"),
		)
	} else if hasTimelineHints {
		hints = timelineHints
	} else if m.activeTab == tabCompose {
		if m.composeAIReviewActive() {
			if m.composeAIShowOriginal {
				return joinHintSegments(m.modifierHelpHint(), "Tab: edit suggestion", "Esc: discard")
			}
			hints = joinHintSegments(m.modifierHelpHint(), "ctrl+l: accept", "ctrl+enter: accept", "esc: discard", "tab: original/suggestion", "ctrl+alt+c/b: CC/BCC")
		} else if m.composeAIJustAccepted {
			return joinHintSegments("Accepted", "Ctrl+Z: Undo", "Ctrl+S: send", "Esc: back")
		} else if m.usesDefaultKeyboardProfile() && !m.composeAIFocusOwnsHints() {
			hints = joinHintSegments("Ctrl+Enter: send", "Ctrl+S: send fallback", "Ctrl+A: attach", "Ctrl+P: preview", "Esc: back")
		} else if m.composeAIPanel {
			if m.classifier == nil {
				hints = joinHintSegments(m.primaryTabShortcutHint(), "tab: next field", "ctrl+alt+c/b: CC/BCC", "ctrl+x: editor", "ctrl+s: send", "ctrl+p: preview", "AI disabled", "esc: back", "ctrl+c: quit")
			} else {
				hints = joinHintSegments(m.primaryTabShortcutHint(), "tab: next field", "ctrl+alt+c/b: CC/BCC", "ctrl+x: editor", "ctrl+k: AI prompt", "ctrl+t: translate", "ctrl+y: style", "ctrl+f: fix", "ctrl+n/e: length", "ctrl+z: "+m.composeAIHistoryLabel(), "esc: AI/back")
			}
		} else {
			if m.usesDefaultKeyboardProfile() {
				hints = joinHintSegments("Ctrl+Enter: send", "Ctrl+S: send fallback", "Ctrl+A: attach", "Ctrl+P: preview", "Esc: back")
			} else {
				hints = joinHintSegments(m.primaryTabShortcutHint(), "tab: next field", "ctrl+alt+c/b: CC/BCC", "ctrl+x: editor", "ctrl+s: send", "ctrl+p: preview", "ctrl+a: attach", "ctrl+k: AI prompt", "esc: back", "ctrl+c: quit")
			}
		}
		if m.composePreserved != nil && !m.composeAIReviewActive() {
			if m.usesDefaultKeyboardProfile() {
				hints = joinHintSegments("Ctrl+Enter: send", "Ctrl+S: send fallback", "Ctrl+A: attach", "Ctrl+P: preview", "Esc: back")
			} else {
				hints = joinHintSegments(m.primaryTabShortcutHint(), "tab: next field", "ctrl+x: editor", "ctrl+o: preserve mode", "ctrl+s: send", "ctrl+p: preview", "esc: back", "ctrl+c: quit")
			}
			if m.composeField == composeFieldOriginalMessage {
				if selectionHints := previewSelectionHintSegments(m.previewSelection, previewSelectionComposeOriginal); len(selectionHints) > 0 {
					segments := append([]string{m.primaryTabShortcutHint()}, selectionHints...)
					segments = append(segments, "ctrl+c: quit")
					hints = joinHintSegments(segments...)
				} else {
					hints = joinHintSegments(m.primaryTabShortcutHint(), m.movementHint("timeline", "scroll original"), "v: cursor", "yy: copy line", "Y: copy all", "tab: next field", "ctrl+x: editor", "ctrl+o: preserve mode", "ctrl+s: send", "esc: back", "ctrl+c: quit")
				}
			}
			if m.hasForwardedAttachments() {
				hints = joinHintSegments("Tab: next field", "Esc: back", "Ctrl+S: send", "Ctrl+O: preserve mode", "Ctrl+P: preview", "Ctrl+X: editor")
				if m.composeField == composeFieldForwardedAttachments {
					hints = joinHintSegments("↑↓: choose file", "x: toggle", "Esc: back", "Tab: next field", "Ctrl+S: send", "Ctrl+O: preserve mode", "Ctrl+P: preview")
				} else if m.composeField == composeFieldOriginalMessage {
					if selectionHints := previewSelectionHintSegments(m.previewSelection, previewSelectionComposeOriginal); len(selectionHints) > 0 {
						segments := append([]string{m.primaryTabShortcutHint()}, selectionHints...)
						segments = append(segments, "ctrl+c: quit")
						hints = joinHintSegments(segments...)
					} else {
						hints = joinHintSegments(m.primaryTabShortcutHint(), m.movementHint("timeline", "scroll original"), "v: cursor", "yy: copy line", "Y: copy all", "tab: attachments", "ctrl+x: editor", "ctrl+o: preserve mode", "ctrl+s: send", "esc: back", "ctrl+c: quit")
					}
				}
			}
		}
	} else if m.activeTab == tabContacts {
		if m.contactSearchMode != "" {
			hints = joinHintSegments("enter: filter", "esc: clear")
			if m.contactSearch == "" && m.contactSearchMode == "keyword" {
				hints = joinHintSegments(hints, "? first: semantic")
			}
		} else if m.contactPreviewEmail != nil {
			if m.mouseSelectionMode {
				hints = joinHintSegments("[mouse] select mode - m: restore TUI", m.commandHint("contacts", CommandBrowseBack, "back to contact"), "q: quit")
			} else if selectionHints := previewSelectionHintSegments(m.previewSelection, previewSelectionContacts); len(selectionHints) > 0 {
				segments := append(selectionHints, "q: quit")
				hints = joinHintSegments(segments...)
			} else {
				segments := []string{m.commandHint("contacts", CommandBrowseBack, "back to contact")}
				if m.contactsHasAttachments() {
					segments = append(segments, m.commandHelpKey("contacts", CommandAttachmentsToggle)+": files", m.commandHint("contacts", CommandAttachmentSave, "save attachment"))
				}
				segments = append(segments, "v: cursor", m.movementHint("contacts", "scroll"), "drag: select", "y: copy selection", "yy: copy line", "Y: copy all")
				if m.contactsPrintablePreviewLoaded() {
					if printHint := m.previewPrintHint("contacts"); printHint != "" {
						segments = append(segments, printHint)
					}
				}
				segments = append(segments, problemReportShortcutHint, "m: mouse mode", "q: quit")
				hints = joinHintSegments(segments...)
			}
		} else if m.contactFocusPanel == 1 {
			if m.mouseSelectionMode {
				hints = joinHintSegments("[mouse] select mode - m: restore TUI", m.contactsPaneKeys(CommandPaneNext, keyDisplayHint)+": contacts", m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
			} else if m.previewSelection.activeOn(previewSelectionContacts) {
				hints = joinHintSegments("drag: extend selection", "y: copy selection", "esc: clear selection", "m: mouse mode", "q: quit")
			} else {
				open, move := "", ""
				if len(m.contactDetailEmails) > 0 {
					open = m.commandHint("contacts", CommandContactsActivate, "open email")
					move = m.movementHint("contacts", "emails")
				}
				hints = joinHintSegments(open, m.contactsPaneKeys(CommandPaneNext, keyDisplayHint)+": contacts", m.commandHint("contacts", CommandBrowseBack, "close detail"), move, m.primaryTabShortcutHint(), "drag: select", "e: enrich", "m: mouse mode", m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
			}
		} else if len(m.contactsFiltered) == 0 && m.contactDetail == nil {
			hints = joinHintSegments(m.commandHint("contacts", CommandHelpSearch, "search"), m.primaryTabShortcutHint())
			if m.contactFilterMode != "" {
				hints = joinHintSegments(m.commandHint("contacts", CommandBrowseBack, "clear filter"), m.commandHint("contacts", CommandHelpSearch, "new search"))
			}
		} else {
			action := m.commandHint("contacts", CommandContactsActivate, "detail")
			back := m.commandHint("contacts", CommandBrowseBack, "clear")
			if m.contactFilterMode != "" {
				back = m.commandHint("contacts", CommandBrowseBack, "clear filter")
			}
			if m.contactDetail != nil {
				action = m.contactsPaneKeys(CommandPaneNext, keyDisplayHint) + ": recent emails"
				back = m.commandHint("contacts", CommandBrowseBack, "close detail")
			}
			hints = joinHintSegments(action, m.commandHint("contacts", CommandHelpSearch, "search"), back, m.movementHint("contacts", "nav"), m.primaryTabShortcutHint(), "e: enrich", m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		}
	} else if m.activeTab == tabMemories {
		if m.memories.searchMode {
			hints = joinHintSegments("enter: run", "esc: clear search", "tab: next panel", "read-only")
		} else {
			undo := ""
			if len(m.memories.hideHistory) > 0 {
				undo = m.commandHint("memories", CommandMemoryRestore, "undo hide")
			}
			enter := m.commandHelpKey("memories", CommandSourceOpen) + ": " + m.memorySourceAction()
			if m.memories.sourceOpen {
				enter = joinHintSegments(enter, "Esc: close source")
			}
			hints = joinHintSegments(enter, undo, m.commandHint("memories", CommandHelpSearch, "search"), "←/→ or tab/shift+tab: panels", "o: show note path", "x: hide this session", "r: refresh")
		}
	} else if m.activeTab == tabCalendar {
		crossSearchHint := ""
		if m.crossSourceSearchAvailable() {
			crossSearchHint = "x: all search"
		}
		settingsHint := m.commandHint(keyboardScopeGlobal, CommandAppSettings, "settings")
		agendaPastHint := ""
		if m.calendarAgendaHiddenPastCount() > 0 {
			agendaPastHint = "p: show past"
			if m.calendarAgendaShowPast {
				agendaPastHint = "p: hide past"
			}
		}
		if m.calendarEdit.Active {
			hints = m.calendarEditorHints()
		} else if m.calendarDelete.Active {
			return joinHintSegments("y: delete", "n/esc: cancel")
		} else if m.calendarMeetingPrepOpen {
			hints = joinHintSegments(m.primaryTabShortcutHint(), settingsHint, "esc: event detail", m.commandHint("calendar", CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		} else if m.calendarTravelBufferOpen {
			hints = joinHintSegments(m.primaryTabShortcutHint(), settingsHint, "esc: event detail", m.commandHint("calendar", CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		} else if m.calendarAISummaryOpen {
			hints = joinHintSegments(m.primaryTabShortcutHint(), settingsHint, "esc: event detail", m.commandHint("calendar", CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		} else if m.calendarDetailOpen {
			backLabel := m.commandHint("calendar", CommandBrowseBack, "agenda")
			if m.calendarView == calendarViewDay {
				backLabel = m.commandHint("calendar", CommandBrowseBack, "day")
			} else if m.calendarView == calendarViewWeek {
				backLabel = m.commandHint("calendar", CommandBrowseBack, "week")
			} else if m.calendarView == calendarViewThreeDay {
				backLabel = m.commandHint("calendar", CommandBrowseBack, "3-day")
			} else if m.calendarView == calendarViewSearch || m.calendarView == calendarViewCrossSearch {
				backLabel = m.commandHint("calendar", CommandBrowseBack, "search")
			}
			hints = joinHintSegments(
				m.commandHelpPair("calendar", CommandPaneUp, CommandPaneDown)+": scroll",
				m.commandHelpPair("calendar", CommandCalendarPageUp, CommandCalendarPageDown)+": page",
				m.commandHelpPair("calendar", CommandCalendarDetailHome, CommandCalendarDetailEnd)+": jump",
				backLabel, m.calendarCreateHint(), m.calendarMutationHint(CommandBrowseEdit, "edit"), m.calendarMutationHint(CommandBrowseDelete, "delete"),
				m.primaryTabShortcutHint(), settingsHint, m.commandHint("calendar", CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		} else if m.calendarView == calendarViewSearch {
			query := strings.TrimSpace(m.calendarSearchQuery)
			if query == "" {
				query = "type query"
			} else {
				query = m.commandHelpKey("calendar", CommandHelpSearch) + " " + query
			}
			return joinHintSegments(truncateVisual(query, w/2), "enter: detail", "esc: clear search", m.movementHint("calendar", "results"), "backspace: edit", "read-only")
		} else if m.calendarView == calendarViewCrossSearch {
			query := strings.TrimSpace(m.crossSourceSearchQuery)
			if query == "" {
				query = "type query"
			} else {
				query = "x " + query
			}
			return joinHintSegments(truncateVisual(query, w/2), "enter: event detail", "esc: clear search", m.movementHint("calendar", "results"), "backspace: edit", "read-only")
		} else {
			label := "events"
			if m.calendarFocus == calendarFocusRail {
				label = "calendars"
			}
			if m.calendarView != "" && m.calendarView != calendarViewAgenda {
				agendaPastHint = ""
			}
			// Keep detail, creation and search visible even when the terminal
			// can only fit a fraction of the shortcuts listed in Help.
			hints = joinHintSegments("enter: detail", m.calendarCreateHint(), m.commandHint("calendar", CommandHelpSearch, "search"),
				m.commandHint("calendar", CommandCalendarToday, "Today"), m.calendarRangeNavigationHint(),
				m.movementHint("calendar", label), agendaPastHint, "a: Agenda", "d: Day", "w: Week", "t: 3-Day",
				m.commandHint("calendar", CommandPaneNext, "panels"), crossSearchHint,
				m.calendarMutationHint(CommandBrowseEdit, "edit"), "ctrl+u/d: page")
		}
	} else {
		switch chrome.FocusedPanel {
		case panelSidebar:
			open := "open"
			if m.activeTab == tabTimeline && m.timelineSelectedCount() > 0 {
				open = "switching mailbox clears checks"
			}
			hints = joinHintSegments(m.timelineAction(CommandTimelineActivate, open), m.readerFocusKey()+": next panel", m.primaryTabShortcutHint(), m.movementHint("timeline", "nav"), "space: expand", m.commandHint(m.activeKeyboardScope(), CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandSidebarToggle, "hide"), m.commandHint(keyboardScopeGlobal, CommandChatToggle, "chat"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		default:
			hints = joinHintSegments(m.primaryTabShortcutHint(), m.commandHint(m.activeKeyboardScope(), CommandAppRefresh, "refresh"), m.commandHint(keyboardScopeGlobal, CommandSidebarToggle, "sidebar"), m.commandHint(keyboardScopeGlobal, CommandChatToggle, "chat"), m.commandHint(keyboardScopeGlobal, CommandAppQuit, "quit"))
		}
	}
	if !m.showSettings &&
		!m.questionMarkBelongsToTextInput() &&
		!m.showHelp &&
		!m.showAccountSwitcher &&
		!m.showProblemReport &&
		!m.pendingDeleteConfirm &&
		!m.pendingUnsubscribe &&
		!m.problemReportShortcutTextEntryActive() &&
		!m.suppressProblemReportHintForTimeline() &&
		!strings.Contains(hints, problemReportShortcutHint) {
		hints = joinHintSegments(hints, problemReportShortcutHint)
	}
	if m.activeTab == tabCalendar &&
		!m.showSettings &&
		!m.showHelp &&
		!m.showAccountSwitcher &&
		!m.pendingDeleteConfirm &&
		!m.pendingUnsubscribe &&
		!chrome.ShowLogs &&
		!(chrome.FocusedPanel == panelChat && chrome.ShowChat) {
		if !m.calendarDetailOpen && !m.calendarEdit.Active && !m.calendarDelete.Active && !m.calendarMeetingPrepOpen && !m.calendarTravelBufferOpen && !m.calendarAISummaryOpen && m.calendarFocus != calendarFocusMain && m.calendarView != calendarViewSearch && m.calendarView != calendarViewCrossSearch {
			settingsHint := m.commandHint(keyboardScopeGlobal, CommandAppSettings, "settings")
			hints = strings.Replace(hints, settingsHint+"  │  ", "", 1)
			hints = joinHintSegments(m.commandHint("calendar", CommandBrowseBack, "schedule"), settingsHint, hints)
		}
		if m.calendarEdit.Active || m.questionMarkBelongsToTextInput() {
			return hints
		}
		mouseHint := "m: mouse mode"
		if m.mouseSelectionMode {
			mouseHint = "[mouse] select mode - m: restore TUI"
		}
		hints = joinHintSegments(hints, mouseHint)
	}
	return hints
}

func (m *Model) composeAIFocusOwnsHints() bool {
	return m.composeAIPanel && (m.composeAIResponse.Focused() || m.composeAILoading || m.composeAIDiff != "")
}

func (m *Model) suppressProblemReportHintForTimeline() bool {
	return m.activeTab == tabTimeline && (m.usesDefaultKeyboardProfile() || m.timeline.selectedEmail != nil)
}

func (m *Model) calendarEditorHints() string {
	state := m.calendarEdit
	if state.PickerMode != calendarEditPickerNone {
		move := "↑/↓: move"
		if state.PickerMode == calendarEditPickerDate {
			move = "arrows: change date"
		}
		return joinHintSegments(move, "enter: choose", "esc: close picker")
	}
	if state.Field == calendarEditFieldAttendees && len(state.ContactSuggestions) > 0 {
		return joinHintSegments("↑/↓: choose contact", "enter: add", "esc: dismiss", "tab: next field", "ctrl+s: save")
	}
	edit := "backspace: edit  │  ctrl+u: clear"
	switch state.Field {
	case calendarEditFieldAllDay:
		edit = "space: all day"
	case calendarEditFieldCalendar:
		edit = m.calendarEditFocusedFieldHint()
	}
	deleteHint := ""
	if !state.Create {
		deleteHint = "ctrl+d: delete"
	}
	return joinHintSegments("ctrl+s: save", "esc: cancel", "tab: next field", "shift+tab: previous", edit, deleteHint)
}

func (m *Model) calendarCreateHint() string {
	return m.commandHint("calendar", CommandBrowseNew, "new")
}

func previewActionHintText(hasUnsubscribe bool) string {
	if hasUnsubscribe {
		return "u: unsubscribe  │  U: unsubscribe now  │  H: hide future mail"
	}
	return "H: hide future mail"
}

func (m *Model) previewActionHintText(scope string, hasUnsubscribe bool) string {
	hide := m.commandHint(scope, CommandMailHideFuture, "hide future mail")
	if hasUnsubscribe {
		unsub := m.commandHint(scope, CommandMailUnsubscribeConfirm, "unsubscribe")
		unsubNow := m.commandHint(scope, CommandMailUnsubscribeImmediate, "unsubscribe now")
		return joinHintSegments(unsub, unsubNow, hide)
	}
	return hide
}

func (m *Model) setFocusedPanel(panel int) {
	m.focusedPanel = panel
	m.updateTableFocusStyles()
}

func (m *Model) updateTableFocusStyles() {
	switch m.focusedPanel {
	case panelTimeline:
		m.timelineTable.Focus()
		m.timelineTable.SetStyles(m.activeTableStyle)
		m.chatInput.Blur()
	case panelChat:
		m.chatResize = chatNormal
		m.chatInput.Focus()
		m.timelineTable.Blur()
		m.timelineTable.SetStyles(m.inactiveTableStyle)
	default:
		// panelSidebar, panelPreview, or any other non-table panel
		m.timelineTable.Blur()
		m.timelineTable.SetStyles(m.inactiveTableStyle)
		m.chatInput.Blur()
	}
}

// cyclePanel advances (forward=true) or retreats (forward=false) focus through visible panels
func (m *Model) cyclePanel(forward bool) {
	var panels []int
	plan := m.buildLayoutPlan(m.windowWidth, m.windowHeight)
	if m.activeTab == tabTimeline {
		if plan.SidebarVisible {
			panels = append(panels, panelSidebar)
		}
		panels = append(panels, panelTimeline)
		if m.timeline.selectedEmail != nil {
			panels = append(panels, panelPreview)
		}
		if plan.ChatVisible {
			panels = append(panels, panelChat)
		}
	} else {
		if plan.ChatVisible {
			panels = append(panels, panelChat)
		}
	}
	if len(panels) == 0 {
		return
	}
	// Find current index
	cur := 0
	for i, p := range panels {
		if p == m.focusedPanel {
			cur = i
			break
		}
	}
	// Step forward or backward with wrap
	var next int
	if forward {
		next = (cur + 1) % len(panels)
	} else {
		next = (cur - 1 + len(panels)) % len(panels)
	}
	m.setFocusedPanel(panels[next])
}
