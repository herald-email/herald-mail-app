package app

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type shortcutHelpSection struct {
	Title   string
	Entries []shortcutHelpEntry
}

type shortcutHelpEntry struct {
	Key  string
	Desc string
}

type shortcutHelpLayout struct {
	panelWidth  int
	panelHeight int
	styleWidth  int
	contentW    int
	visibleRows int
}

const (
	shortcutHelpMaxWidth  = 88
	shortcutHelpMaxHeight = 25
)

func (m *Model) handleShortcutHelpKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd, bool) {
	rawKey := msg.String()
	key := shortcutKey(msg)
	command, boundHelp := m.scopedCommand(keyboardScopeGlobal, key)
	functionHelp := boundHelp && command == CommandHelpOpen && isFunctionHelpKey(key)
	if m.showHelp {
		if functionHelp {
			key = "esc"
		}
		if m.helpSearchActive {
			switch key {
			case "ctrl+c":
				return m, m.requestQuit(true), true
			case "esc":
				m.helpSearchActive = false
				m.helpSearch = ""
				m.helpScrollOffset = 0
				return m, nil, true
			case "enter":
				m.helpSearchActive = false
				return m, nil, true
			case "backspace", "ctrl+h":
				if len(m.helpSearch) > 0 {
					runes := []rune(m.helpSearch)
					m.helpSearch = string(runes[:len(runes)-1])
					m.helpScrollOffset = 0
				}
				return m, nil, true
			}
			if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta) == 0 {
				m.helpSearch += msg.Text
				m.helpScrollOffset = 0
			}
			return m, nil, true
		}
		switch key {
		case "ctrl+c":
			return m, m.requestQuit(true), true
		case "?", "esc", "q":
			m.showHelp = false
			m.helpScrollOffset = 0
			m.helpSearchActive = false
			m.helpSearch = ""
			m.resumeAttachmentSaveAfterHelp()
			return m, nil, true
		case "/":
			m.helpSearchActive = true
			m.helpSearch = ""
			m.helpScrollOffset = 0
			return m, nil, true
		case "up", "k":
			if m.helpScrollOffset > 0 {
				m.helpScrollOffset--
			}
			return m, nil, true
		case "down", "j":
			m.helpScrollOffset++
			return m, nil, true
		case "pgup":
			m.helpScrollOffset -= m.shortcutHelpPageStep()
			if m.helpScrollOffset < 0 {
				m.helpScrollOffset = 0
			}
			return m, nil, true
		case "pgdown":
			m.helpScrollOffset += m.shortcutHelpPageStep()
			return m, nil, true
		case "home":
			m.helpScrollOffset = 0
			return m, nil, true
		case "end":
			m.helpScrollOffset = 1 << 30
			return m, nil, true
		}
		return m, nil, true
	}

	dialogOpen := m.dialogBelowHelp() != dialogNone
	if !dialogOpen && rawKey != key && key == "?" && m.shortcutAliasBelongsToTextInput() {
		return m, nil, false
	}
	// Function-key Help remains available in editors without stealing printable text.
	if functionHelp || (key == "?" && (dialogOpen || !m.questionMarkBelongsToTextInput())) ||
		(dialogOpen && boundHelp && command == CommandHelpOpen) {
		m.showHelp = true
		m.helpScrollOffset = 0
		m.helpSearchActive = false
		m.helpSearch = ""
		return m, nil, true
	}
	return m, nil, false
}

func (m *Model) shortcutAliasBelongsToTextInput() bool {
	if m.questionMarkBelongsToTextInput() {
		return true
	}
	if m.activeTab != tabCompose {
		return false
	}
	if m.attachmentInputActive {
		return true
	}
	if m.composeAIPanel && m.composeAIInput.Focused() {
		return true
	}
	if m.composeField == composeFieldOriginalMessage || m.composeField == composeFieldForwardedAttachments {
		return false
	}
	return true
}

func (m *Model) questionMarkBelongsToTextInput() bool {
	if m.activeReaderAttachments().attachmentSavePrompt || m.showChat && m.focusedPanel == panelChat && m.chatSourceView == nil {
		return true
	}
	if (m.activeTab == tabTimeline &&
		m.timeline.searchMode &&
		m.timeline.searchFocus == timelineSearchFocusInput) ||
		(m.activeTab == tabContacts && m.contactSearchMode != "") ||
		(m.activeTab == tabMemories && m.memories.searchMode) {
		return true
	}
	if m.activeTab == tabCalendar {
		if m.calendarEdit.Active {
			return true
		}
		if !m.calendarDetailOpen && (m.calendarView == calendarViewSearch || m.calendarView == calendarViewCrossSearch) {
			return true
		}
	}
	if m.activeTab == tabCompose {
		return m.composeQuestionMarkBelongsToTextInput()
	}
	return false
}

func (m *Model) composeQuestionMarkBelongsToTextInput() bool {
	if m.attachmentInputActive {
		return true
	}
	if m.composeAIPanel && (m.composeAIInput.Focused() || m.composeAIResponse.Focused()) {
		return true
	}
	switch m.composeField {
	case composeFieldTo, composeFieldCC, composeFieldBCC, composeFieldSubject, composeFieldBody:
		return true
	default:
		return false
	}
}

func (m *Model) shouldAdvertiseShortcutHelp() bool {
	return !m.showHelp && !m.questionMarkBelongsToTextInput()
}

func (m *Model) shortcutHelpPageStep() int {
	layout := m.shortcutHelpLayout()
	if layout.visibleRows > 0 {
		return layout.visibleRows
	}
	return 6
}

func (m *Model) shortcutHelpLayout() shortcutHelpLayout {
	w := m.windowWidth
	if w <= 0 {
		w = 80
	}
	h := m.windowHeight
	if h <= 0 {
		h = 24
	}

	panelW := shortcutHelpMaxWidth
	if maxW := w - 4; maxW < panelW {
		panelW = maxW
	}
	if panelW < 30 {
		panelW = w
	}
	if panelW < 30 {
		panelW = 30
	}

	panelH := shortcutHelpMaxHeight
	if maxH := h - 4; maxH < panelH {
		panelH = maxH
	}
	if panelH < 10 {
		panelH = h
	}
	if panelH < 6 {
		panelH = 6
	}

	styleW := panelW - 2
	if styleW < 28 {
		styleW = 28
	}
	contentW := styleW - 4
	if contentW < 20 {
		contentW = 20
	}
	visibleRows := panelH - 6
	if visibleRows < 1 {
		visibleRows = 1
	}

	return shortcutHelpLayout{
		panelWidth:  panelW,
		panelHeight: panelH,
		styleWidth:  styleW,
		contentW:    contentW,
		visibleRows: visibleRows,
	}
}

func (m *Model) renderShortcutHelpView() string {
	w := m.windowWidth
	if w <= 0 {
		w = 80
	}
	h := m.windowHeight
	if h <= 0 {
		h = 24
	}

	backdrop := m.renderShortcutHelpBackdropView()
	panel := m.renderShortcutHelpPanel()
	return overlayCentered(backdrop, panel, w, h)
}

func (m *Model) renderSettingsOverlayView() string {
	w := m.windowWidth
	if w <= 0 {
		w = 80
	}
	h := m.windowHeight
	if h <= 0 {
		h = 24
	}

	backdrop := m.cachedSettingsBackdropView()
	panel := m.settingsPanel.renderPanel()
	return overlayCentered(backdrop, panel, w, h)
}

func (m *Model) cachedSettingsBackdropView() string {
	key := m.settingsBackdropKey() + "|" + m.settingsPanel.keyHints()
	if m.settingsBackdrop.Valid && m.settingsBackdrop.Key == key && m.settingsBackdrop.Content != "" {
		return m.settingsBackdrop.Content
	}
	content := m.renderShortcutHelpBackdropView()
	m.settingsBackdrop = settingsBackdropCache{
		Valid:   true,
		Key:     key,
		Content: content,
	}
	return content
}

func (m *Model) invalidateSettingsBackdrop() {
	m.settingsBackdrop = settingsBackdropCache{}
}

func (m *Model) settingsBackdropKey() string {
	var hints string
	if m.settingsPanel != nil {
		hints = m.settingsPanel.keyHints()
	}
	return fmt.Sprintf(
		"%dx%d|tab:%d|logs:%t|full:%t|loading:%t|events:%d|filters:%d|hints:%s",
		m.windowWidth,
		m.windowHeight,
		m.activeTab,
		m.showLogs,
		m.timeline.fullScreen,
		m.loading && !m.hasVisibleStartupData(),
		m.calendarEventsVersion,
		m.calendarFiltersVersion,
		hints,
	)
}

func (m *Model) renderCompactOverlayView(panel string) string {
	w, h := m.compactOverlayViewportSize()
	backdrop := m.renderShortcutHelpBackdropView()
	return overlayCentered(backdrop, panel, w, h)
}

func (m *Model) compactOverlayViewportSize() (int, int) {
	w := m.windowWidth
	if w <= 0 {
		w = 120
	}
	h := m.windowHeight
	if h <= 0 {
		h = 40
	}
	return w, h
}

func (m *Model) renderShortcutHelpBackdropView() string {
	if m.citation != nil {
		return m.renderCitation()
	}
	if m.loading && !m.hasVisibleStartupData() {
		return m.renderLoadingView()
	}
	if m.timeline.fullScreen {
		return m.renderFullScreenEmail()
	}
	return m.renderMainView()
}

func (m *Model) renderShortcutHelpPanel() string {
	layout := m.shortcutHelpLayout()
	title := fmt.Sprintf("Shortcut Help - %s (Profile: %s)", m.shortcutHelpContextTitle(), m.keyboardProfileLabel())
	lines := m.shortcutHelpLines(layout.contentW)
	m.helpScrollOffset = clampShortcutHelpOffset(m.helpScrollOffset, len(lines), layout.visibleRows)
	end := m.helpScrollOffset + layout.visibleRows
	if end > len(lines) {
		end = len(lines)
	}

	bodyLines := append([]string{}, lines[m.helpScrollOffset:end]...)
	for len(bodyLines) < layout.visibleRows {
		bodyLines = append(bodyLines, "")
	}

	scroll := m.primaryTabHelpKey() + "  switch tabs"
	if m.activeTab == tabCompose {
		scroll = "/ search   ·   Esc back to Compose"
	}
	if m.showChat && m.focusedPanel == panelChat {
		scroll = "/ search   ·   Esc back to Chat"
		if m.chatSourceView != nil {
			scroll += " Sources"
		}
	}
	if parent := m.dialogBelowHelp(); parent != dialogNone {
		scroll = "/ search   ·   Esc back to " + string(parent)
	}
	if m.activeReaderAttachments().attachmentSavePrompt {
		scroll = "/ search   ·   Esc back to Save"
	}
	if m.helpSearchActive || m.helpSearch != "" {
		scroll = fmt.Sprintf("Search shortcuts · %s", m.helpSearch)
	}
	if len(lines) > layout.visibleRows {
		scroll += fmt.Sprintf("   ·   %d–%d of %d", m.helpScrollOffset+1, end, len(lines))
	}

	headerStyle := lipgloss.NewStyle().Foreground(m.theme.Severity.Info.ForegroundColor()).Bold(true)
	footerStyle := lipgloss.NewStyle().Foreground(m.theme.Text.Dim.ForegroundColor())
	content := []string{
		headerStyle.Render(ansi.Truncate(title, layout.contentW, "")),
		strings.Repeat("─", layout.contentW),
	}
	content = append(content, bodyLines...)
	content = append(content, strings.Repeat("─", layout.contentW))
	content = append(content, footerStyle.Render(ansi.Truncate(scroll, layout.contentW, "")))

	return lipgloss.NewStyle().
		Width(layout.styleWidth).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(m.theme.Focus.PanelBorderFocused.ForegroundColor()).
		Padding(0, 1).
		Render(strings.Join(content, "\n"))
}

func (m *Model) dialogHelpHint() string {
	if key := m.commandHelpKey(keyboardScopeGlobal, CommandHelpOpen); key != "" {
		return key + ": help"
	}
	return "?: help"
}

func (m *Model) shortcutHelpHintBarText() string {
	layout := m.shortcutHelpLayout()
	lines := m.shortcutHelpLines(layout.contentW)
	offset := clampShortcutHelpOffset(m.helpScrollOffset, len(lines), layout.visibleRows)
	return m.shortcutHelpHintText(len(lines), layout.visibleRows, offset)
}

func (m *Model) shortcutHelpHintText(totalRows, visibleRows, offset int) string {
	segments := m.shortcutHelpHintSegments(totalRows, visibleRows, offset)
	return joinHintSegments(segments...)
}

func (m *Model) shortcutHelpHintSegments(totalRows, visibleRows, offset int) []string {
	if m.helpSearchActive {
		return []string{"type: search", "backspace: delete", "enter: done", "esc: clear"}
	}

	if parent := m.dialogBelowHelp(); parent != dialogNone && totalRows <= visibleRows {
		return []string{"/ search", "Esc: back to " + string(parent)}
	}
	if query := strings.TrimSpace(m.helpSearch); query != "" {
		segments := []string{fmt.Sprintf("filter: %s", query), "/ edit", "Esc/?/q close", "ctrl+c: quit"}
		if totalRows > visibleRows {
			segments = append([]string{fmt.Sprintf("j/k scroll %d/%d", offset+1, totalRows), "pgup/pgdn: page", "home/end: jump"}, segments...)
		}
		return segments
	}

	segments := []string{"/ search", "Esc/?/q close", "ctrl+c: quit"}
	if totalRows > visibleRows {
		segments = append([]string{fmt.Sprintf("j/k scroll %d/%d", offset+1, totalRows), "pgup/pgdn: page", "home/end: jump"}, segments...)
	}
	return segments
}

func clampShortcutHelpOffset(offset, totalRows, visibleRows int) int {
	maxOffset := totalRows - visibleRows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if offset > maxOffset {
		return maxOffset
	}
	if offset < 0 {
		return 0
	}
	return offset
}

func overlayCentered(backdrop, overlay string, width, height int) string {
	if width <= 0 {
		width = 80
	}
	if height <= 0 {
		height = 24
	}

	backdropLines := splitViewportLines(backdrop, height)
	overlayLines := strings.Split(strings.TrimRight(overlay, "\n"), "\n")
	if len(overlayLines) == 0 {
		return strings.Join(backdropLines, "\n")
	}

	overlayW := 0
	for _, line := range overlayLines {
		if w := ansi.StringWidth(line); w > overlayW {
			overlayW = w
		}
	}
	if overlayW > width {
		overlayW = width
	}
	overlayH := len(overlayLines)
	if overlayH > height {
		overlayH = height
		overlayLines = overlayLines[:height]
	}

	startX := (width - overlayW) / 2
	if startX < 0 {
		startX = 0
	}
	startY := (height - overlayH) / 2
	if startY < 0 {
		startY = 0
	}

	for i, overlayLine := range overlayLines {
		y := startY + i
		if y < 0 || y >= len(backdropLines) {
			continue
		}
		line := backdropLines[y]
		mid := padANSIToWidth(ansi.Cut(overlayLine, 0, overlayW), overlayW)
		left := padANSIToWidth(ansi.Cut(line, 0, startX), startX)
		right := ansi.Cut(line, startX+overlayW, width)
		backdropLines[y] = ansi.Cut(left+mid+right, 0, width)
	}

	return strings.Join(backdropLines, "\n")
}

func splitViewportLines(view string, height int) []string {
	lines := strings.Split(strings.TrimRight(view, "\n"), "\n")
	for len(lines) < height {
		lines = append(lines, "")
	}
	if len(lines) > height {
		lines = lines[:height]
	}
	return lines
}

func padANSIToWidth(s string, width int) string {
	if width <= 0 {
		return ""
	}
	if current := ansi.StringWidth(s); current < width {
		return s + strings.Repeat(" ", width-current)
	}
	return ansi.Cut(s, 0, width)
}

func (m *Model) shortcutHelpContextTitle() string {
	if parent := m.dialogBelowHelp(); parent != dialogNone {
		return string(parent)
	}
	switch {
	case m.pendingDeleteConfirm:
		if m.pendingArchive {
			return "Archive Confirmation"
		}
		return "Delete Confirmation"
	case m.showLogs:
		return "Logs"
	case m.focusedPanel == panelChat && m.showChat:
		if m.chatSourceView != nil {
			return "Chat Sources"
		}
		return "Chat"
	case m.activeTab == tabCalendar:
		if m.calendarDelete.Active {
			return "Calendar Delete Confirmation"
		}
		if m.calendarEdit.Active {
			return "Calendar Editor"
		}
		if m.calendarDetailOpen {
			return "Calendar Event Detail"
		}
		if m.calendarView == calendarViewSearch || m.calendarView == calendarViewCrossSearch {
			return "Calendar Search"
		}
		return "Calendar"
	case m.activeTab == tabMemories:
		return "Memories"
	case m.activeTab == tabCompose:
		return "Compose"
	case m.activeTab == tabContacts:
		if m.contactPreviewEmail != nil {
			return "Contacts Preview"
		}
		if m.contactFocusPanel == 1 {
			return "Contacts Detail"
		}
		return "Contacts"
	default:
		if m.timeline.fullScreen {
			return "Timeline Full-Screen Preview"
		}
		if m.timeline.quickReplyOpen {
			return "Timeline Quick Replies"
		}
		if m.timeline.selectedEmail != nil && m.focusedPanel == panelPreview {
			return "Timeline Preview"
		}
		if m.timeline.searchMode {
			return "Timeline Search"
		}
		return "Timeline"
	}
}

// Wrap the displayed path without cleaning separators or collapsing spaces.
// Only the last two rows need adjustment, so Help keeps its scroll range.
func wrapSaveHelpPath(path string, width int) []string {
	lines := strings.Split(ansi.Hardwrap(path, width, true), "\n")
	last := len(lines) - 1
	if last == 0 || strings.ContainsAny(lines[last], "/\\") {
		return lines // The whole filename already fits on the final row.
	}

	tail := lines[last-1] + lines[last]
	cut := strings.LastIndexAny(tail, "/\\") + 1
	if cut > 0 && ansi.StringWidth(tail[cut:]) <= width {
		// Keep the entire basename, including numbered suffixes, together.
		lines[last-1], lines[last] = tail[:cut], tail[cut:]
	} else if ansi.StringWidth(lines[last]) < width/2 {
		// A name wider than one row still needs a readable ending.
		left := ansi.Truncate(tail, (ansi.StringWidth(tail)+1)/2, "")
		lines[last-1], lines[last] = left, tail[len(left):]
	}
	return lines
}

func (m *Model) shortcutHelpLines(width int) []string {
	sections := m.shortcutHelpFilteredSections()
	lines := make([]string, 0, 40)
	for si, section := range sections {
		if si > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, lipgloss.NewStyle().Foreground(m.theme.Chrome.TitleBar.ForegroundColor()).Bold(true).Render(section.Title))
		for _, entry := range section.Entries {
			key := ansi.Truncate(entry.Key, 16, "")
			descWidth := width - 20
			if descWidth < 12 {
				descWidth = 12
			}
			var descLines []string
			if section.Title == "Save attachment" && entry.Key == "Path" {
				descLines = wrapSaveHelpPath(entry.Desc, descWidth)
			} else {
				descLines = wrapLines(entry.Desc, descWidth)
			}
			if len(descLines) == 0 {
				descLines = []string{""}
			}
			for i, desc := range descLines {
				prefix := ""
				if i == 0 {
					prefix = fmt.Sprintf("  %-16s  ", key)
				} else {
					prefix = strings.Repeat(" ", 20)
				}
				lines = append(lines, prefix+ansi.Truncate(desc, descWidth, ""))
			}
		}
	}
	return lines
}

// Map common task descriptions to the same entries as the command names.
// Only correct transpositions of known phrases, so raw shortcut searches stay literal.
var shortcutTaskAliases = map[string]string{
	"download": "save attachment", "downloads": "save attachment",
	"download file": "save attachment", "download files": "save attachment",
	"download attachment": "save attachment", "download attachments": "save attachment",
	"save file": "save attachment", "save files": "save attachment", "save attachments": "save attachment",
	"show file": "show attachments", "show files": "show attachments",
	"view files": "show attachments", "view attachments": "show attachments",
	"switch account": "change account", "switch accounts": "change account",
	"schedule send": "send later", "go back": "get back", "all mail": "all folders",
}

func shortcutTaskQuery(raw string) string {
	query := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	if task, ok := shortcutTaskAliases[query]; ok {
		return task
	}
	if len(query) >= 5 && len(query) <= 32 {
		chars := []rune(query)
		for i := 1; i < len(chars); i++ {
			chars[i-1], chars[i] = chars[i], chars[i-1]
			if task, ok := shortcutTaskAliases[string(chars)]; ok {
				return task
			}
			chars[i-1], chars[i] = chars[i], chars[i-1]
		}
	}
	return query
}

func (m *Model) pasteShortcutHelp(content string) {
	if m.helpSearchActive {
		m.helpSearch += strings.Join(strings.Fields(ansi.Strip(content)), " ")
		m.helpScrollOffset = 0
	}
}

func (m *Model) shortcutHelpFilteredSections() []shortcutHelpSection {
	sections := m.shortcutHelpSections()
	// Present the focused task first. Global shortcuts and aliases stay searchable.
	if len(sections) > 1 && sections[0].Title == "Global" {
		sections[0], sections[1] = sections[1], sections[0]
	}
	query := shortcutTaskQuery(m.helpSearch)
	if query == "" {
		return sections
	}
	sections = append(sections, m.shortcutHelpRoutes(sections[0].Title))
	filtered := make([]shortcutHelpSection, 0, len(sections))
	for _, section := range sections {
		entries := make([]shortcutHelpEntry, 0, len(section.Entries))
		for _, entry := range section.Entries {
			haystack := strings.ToLower(section.Title + " " + entry.Key + " " + entry.Desc)
			if strings.Contains(haystack, query) {
				entries = append(entries, entry)
			}
		}
		if len(entries) > 0 {
			section.Entries = entries
			filtered = append(filtered, section)
		}
	}
	if len(filtered) == 0 {
		return []shortcutHelpSection{{Title: "No Matches", Entries: []shortcutHelpEntry{{Key: query, Desc: "No shortcut entries match this search."}}}}
	}
	return filtered
}

// Routes explain prerequisites, without presenting a command in another
// workspace as something that can be executed in the current one.
func (m *Model) shortcutHelpRoutes(context string) shortcutHelpSection {
	global := func(command string) string { return m.commandHelpKey(keyboardScopeGlobal, command) }
	mail := func(command string) string { return m.commandHelpKey("timeline", command) }
	routes := shortcutHelpSection{Title: "How to get there"}
	add := func(task, steps string) { routes.Entries = append(routes.Entries, shortcutHelpEntry{task, steps}) }
	inbox := "Timeline (" + global(CommandTabTimeline) + ")"
	if m.activeTab != tabContacts || m.contactPreviewEmail == nil {
		add("Save attachment", inbox+": open a message with files using "+mail(CommandTimelineActivate)+", then "+m.readerFocusKey()+" to focus the reader. Choose with [ or ], then press s to save.")
		add("Show attachments", inbox+": open mail with files. "+mail(CommandAttachmentsToggle)+" shows or hides the list. Settings → Layout restores Auto.")
	} else if !m.contactsHasAttachments() {
		add("Save attachment", "No files available here. Return to recent emails with "+m.commandHelpKey("contacts", CommandBrowseBack)+" and open a message with attachments.")
	}
	add("All folders", "Open "+inbox+" and press "+mail(CommandHelpSearch)+". In the search field type /*Orchid and press Enter to find Orchid in all cached folders.")
	add("Send later", "Scheduled sending is unavailable. Leave a nonempty message with Esc. Choose k to keep the draft if asked. Send it manually from Drafts.")
	add("Undo", "Mail has no general undo. Ctrl+Z in Compose reverses the last accepted AI edit or Radar insertion. In Memories ("+global(CommandTabMemories)+"), "+m.commandHelpKey("memories", CommandMemoryRestore)+" restores the last hidden item.")
	add("Redo", "In the Compose body, press Ctrl+Z again after Undo to restore the last AI edit or Radar insertion.")
	if len(m.accounts) > 1 {
		add("Change account", "From "+inbox+" press "+global(CommandAccountSwitcher)+". Choose an account with ↑/↓ and press Enter.")
	} else {
		add("Change account", "No other mailbox is listed. From "+inbox+" open Settings ("+global(CommandAppSettings)+") → Accounts to manage mailboxes.")
	}
	add("Get back", m.helpReturnRoute(inbox))
	add("Switch folder", inbox+": close preview and widen to 100+ columns. If hidden, show folders with "+global(CommandSidebarToggle)+". Use "+m.readerFocusKey()+" to focus folders, then "+mail(CommandTimelineActivate)+" to open.")
	if context != "Timeline" && context != "Timeline Preview" {
		add("Group by sender", inbox+": press "+mail(CommandTimelineGroupCycle)+" until Sender appears.")
		add("Reply / forward", inbox+": select a received message. Use "+mail(CommandMailReplySender)+" to reply or "+mail(CommandMailForward)+" to forward.")
		add("Compose", inbox+": press "+mail(CommandComposeNew)+" for a new message.")
	}
	add("Attach a file", inbox+": open Compose with "+mail(CommandComposeNew)+", then Ctrl+A to choose a file.")
	add("Find a contact", "Contacts ("+global(CommandTabContacts)+"): use "+m.commandHelpKey("contacts", CommandHelpSearch)+" to search people. Open a contact for recent emails.")
	add("Calendar event", "Calendar ("+global(CommandTabCalendar)+"): select an event and press Enter for details.")
	add("Memory sources", "Memories ("+global(CommandTabMemories)+"): select a memory and press "+m.commandHelpKey("memories", CommandSourceOpen)+" to inspect the evidence.")
	add("Ask about mail", inbox+": open AI chat with "+global(CommandChatToggle)+". A configured chat provider is required.")
	return routes
}

func (m *Model) helpReturnRoute(inbox string) string {
	const closeHelp = "Esc clears a Help search. Esc closes Help. "
	if m.citation != nil {
		return closeHelp + "Then press " + m.commandHelpKey("sources", CommandBrowseBack) + " to return to the source."
	}
	if parent := m.dialogBelowHelp(); parent != dialogNone {
		return closeHelp + "Then press Esc to cancel " + string(parent) + "."
	}
	switch {
	case m.pendingDeleteConfirm || m.pendingUnsubscribe || m.pendingComposeExitPrompt || m.calendarDelete.Active || m.activeReaderAttachments().attachmentSavePrompt:
		return closeHelp + "Then press Esc to cancel the prompt."
	case m.showChat && m.focusedPanel == panelChat && m.chatSourceView != nil:
		return closeHelp + "Then press " + m.commandHelpKey("sources", CommandBrowseBack) + " to return to Chat."
	case m.showLogs || m.showChat && m.focusedPanel == panelChat:
		return closeHelp + "Then press Esc to close the panel."
	case m.activeTab == tabCompose && m.composeAIReviewActive():
		return closeHelp + "Esc discards the suggestion and returns to your draft."
	case m.activeTab == tabCompose:
		return closeHelp + "Use Esc to leave Compose. If asked, choose k to keep the draft or Esc to continue editing."
	case m.activeTab == tabContacts && m.contactPreviewEmail != nil:
		return closeHelp + "Then press " + m.commandHelpKey("contacts", CommandBrowseBack) + " to return to the same recent email."
	case m.activeTab == tabContacts && m.contactSearchMode != "":
		return closeHelp + "Press Esc again to clear the search."
	case m.activeTab == tabContacts && m.contactFilterMode != "" && m.contactDetail == nil:
		return closeHelp + "Then press " + m.commandHelpKey("contacts", CommandBrowseBack) + " to clear the filter."
	case m.activeTab == tabTimeline && m.timeline.fullScreen:
		key := m.commandHelpKey("timeline", CommandPreviewFullScreen)
		if key == "" {
			key = m.commandHelpKey("timeline", CommandBrowseBack)
		}
		return closeHelp + "Then press " + key + " to leave full screen."
	case m.activeTab == tabTimeline && m.timeline.selectedEmail != nil:
		return closeHelp + "Then press " + m.commandHelpKey("timeline", CommandBrowseBack) + " to close the reader."
	case m.activeTab == tabTimeline && m.timeline.searchMode:
		return closeHelp + "Use Esc to back out of search."
	default:
		return closeHelp + "From a workspace, return to " + inbox + "."
	}
}

func (m *Model) keyboardProfileLabel() string {
	profile := keyboardProfileDefault
	if m != nil && m.keyboard != nil {
		profile = m.keyboard.Profile()
	} else if m != nil && m.cfg != nil && strings.TrimSpace(m.cfg.Keyboard.Profile) != "" {
		profile = strings.TrimSpace(m.cfg.Keyboard.Profile)
	}
	switch strings.ToLower(profile) {
	case keyboardProfileVim:
		return "Vim"
	case keyboardProfileEmacs:
		return "Emacs"
	case keyboardProfileCustom:
		return "Custom"
	default:
		return "Default"
	}
}

func (m *Model) shortcutHelpSections() []shortcutHelpSection {
	if files := m.activeReaderAttachments(); files.attachmentSavePrompt {
		entries := []shortcutHelpEntry{
			{"Enter", "Save attachment to the displayed path"},
			{"Esc", "Cancel and return to the same file"},
		}
		marked := m.savePathHasEmojiMarker()
		if marked {
			entries = append(entries, shortcutHelpEntry{"[]", "Auto shows [] for emoji. The path below identifies each by its Unicode value. Save keeps the original name."})
		}
		if files.detail != "" {
			entries = append(entries, shortcutHelpEntry{"Problem", files.attachmentSaveWarning})
			if files.component != "" {
				entries = append(entries, shortcutHelpEntry{"Component", mailHeaderText(files.component)})
			}
			entries = append(entries, shortcutHelpEntry{"Details", mailHeaderText(files.detail)})
		}
		if marked || files.detail != "" {
			path := mailSingleLine(files.attachmentSaveInput.Value())
			if marked {
				// Distinguish filenames that look alike in the two-cell editor.
				path = replaceUncertainEmoji(path, func(cluster string) string {
					return fmt.Sprintf("%U", []rune(cluster))
				})
			}
			entries = append(entries, shortcutHelpEntry{"Path", path})
		}
		if !m.timelineWideEmoji() && (m.activeTab == tabContacts || !m.timeline.fullScreen) {
			for i := range entries {
				entries[i].Desc = m.splitReaderText(entries[i].Desc)
			}
		}
		return []shortcutHelpSection{{"Save attachment", entries}}
	}
	if m.dialogBelowHelp() == dialogNone && m.showChat && m.focusedPanel == panelChat && m.chatSourceView != nil {
		return m.sourceShortcutHelp(false)
	}
	// The parent dialog captures shortcuts until cancelled. Do not advertise
	// tab switching or other workspace commands while it is open.
	switch m.dialogBelowHelp() {
	case dialogChatReview:
		return []shortcutHelpSection{{"Chat question", []shortcutHelpEntry{
			{"Enter", "send the displayed question with the shown scope"},
			{"Esc", "cancel and return to the Chat draft"},
			{"↑/↓ · PgUp/PgDn", "scroll the question · Home/End jump"},
		}}}
	case dialogUnsubscribe:
		return m.unsubscribeHelp()
	case dialogRadar:
		return []shortcutHelpSection{{string(dialogRadar), []shortcutHelpEntry{
			{"Alt+I", "insert the displayed text into the draft"},
			{"Esc", "return without inserting"},
			{"↑/↓ · PgUp/PgDn", "scroll the preview · Home/End jump"},
		}}}
	case dialogCitation:
		return m.sourceShortcutHelp(true)
	case dialogPrint:
		return []shortcutHelpSection{{string(dialogPrint), []shortcutHelpEntry{
			{"Esc", "Back to Print. Esc cancels."},
			{"1", "Original Visual print dialog"},
			{"2–5", "Markdown print dialog"},
			{"i", "Remote Images (default off)"},
		}}}
	case dialogAccounts:
		return []shortcutHelpSection{{string(dialogAccounts), []shortcutHelpEntry{
			{"Esc", "Back to Accounts. Esc again cancels."},
			{"↑ / ↓", "Select an account."},
			{"Enter", "Switch to the selected account."},
			m.commandHelpEntry("accounts", CommandAccountSignIn, "Sign in or update credentials."),
		}}}
	case dialogProblem:
		return []shortcutHelpSection{{string(dialogProblem), []shortcutHelpEntry{
			{"Esc", "Back to Report Problem. Esc again cancels."},
			{"e", "Open a support email draft."},
			{"c / s", "Copy or save the problem report and logs."},
			{"f", "Copy the feedback link."},
		}}}
	}
	globalEntries := []shortcutHelpEntry{
		m.commandHelpEntry(keyboardScopeGlobal, CommandHelpOpen, "open or close this shortcut help"),
		{"/", "search this help overlay while it is open"},
		{m.primaryTabHelpKey(), m.primaryTabHelpDescription()},
	}
	if len(m.accounts) > 0 {
		globalEntries = append(globalEntries, m.commandHelpEntry(keyboardScopeGlobal, CommandAccountSwitcher, "open accounts ("+m.commandHelpKey("accounts", CommandAccountSignIn)+": sign in / credentials)"))
	}
	globalEntries = append(globalEntries,
		shortcutHelpEntry{m.commandHelpKey(keyboardScopeGlobal, CommandSidebarToggle) + " / " + m.commandHelpKey(keyboardScopeGlobal, CommandLogsToggle), "toggle sidebar or logs"},
		m.commandHelpEntry(keyboardScopeGlobal, CommandChatToggle, "toggle the AI chat panel"),
		m.commandHelpEntry(keyboardScopeGlobal, CommandAppSettings, "open settings"),
		m.commandHelpEntry(keyboardScopeGlobal, CommandLayoutToggle, "switch compact / comfortable while browsing · Settings → Layout restores Auto"),
		m.commandHelpEntry(m.activeKeyboardScope(), CommandAppRefresh, "refresh active workspace outside text fields"),
		m.commandHelpEntry(keyboardScopeGlobal, CommandAppQuit, "request exit; Ctrl+C confirms"),
	)
	sections := []shortcutHelpSection{{
		Title:   "Global",
		Entries: globalEntries,
	}}

	switch {
	case m.pendingDeleteConfirm:
		sections = append(sections, shortcutHelpSection{"Confirmation", []shortcutHelpEntry{
			{"y", "confirm the pending delete or archive action"},
			{"n / Esc", "cancel without changing mail"},
		}})
	case m.showLogs:
		sections = append(sections, shortcutHelpSection{"Logs", []shortcutHelpEntry{
			{"j/k or arrows", "scroll log output"},
			{"L / Esc", "close logs"},
			{"q", "request exit when help is closed"},
		}})
	case m.focusedPanel == panelChat && m.showChat:
		// Browse keys insert literal text here. Keep the global shortcuts
		// searchable without advertising them as actions in the editor.
		chat := m.chatShortcutHelpSection()
		if m.helpSearch == "" {
			return []shortcutHelpSection{chat}
		}
		sections = append(sections, chat)
	case m.activeTab == tabCompose:
		if m.composeAIReviewActive() {
			return []shortcutHelpSection{m.composeShortcutHelpSection()}
		}
		sections = append(sections, m.composeShortcutHelpSection())
	case m.activeTab == tabContacts:
		sections = append(sections, m.contactsShortcutHelpSection())
	case m.activeTab == tabCalendar && m.calendarEdit.Active:
		entries := []shortcutHelpEntry{{"Ctrl+S", "save event"}, {"Ctrl+U", "clear field"}, {"Tab / Shift+Tab", "next or previous field"}, {"Enter", "open field picker"}, {"Esc", "cancel edit"}}
		if !m.calendarEdit.Create {
			entries = append([]shortcutHelpEntry{{"Ctrl+D", "delete event after confirmation"}}, entries...)
		}
		if m.calendarEdit.PickerMode != calendarEditPickerNone {
			entries = []shortcutHelpEntry{{"Up / Down", "choose option"}, {"Enter", "apply option"}, {"Esc", "close picker"}}
		}
		sections = append(sections, shortcutHelpSection{"Event Editor", entries})
	case m.activeTab == tabCalendar && m.calendarDetailOpen && !m.calendarMeetingPrepOpen && !m.calendarTravelBufferOpen && !m.calendarAISummaryOpen:
		entries := []shortcutHelpEntry{
			{m.commandHelpPair("calendar", CommandPaneUp, CommandPaneDown), "scroll event details one line at a time"},
			{m.commandHelpPair("calendar", CommandCalendarPageUp, CommandCalendarPageDown), "scroll event details by one page"},
			{m.commandHelpPair("calendar", CommandCalendarDetailHome, CommandCalendarDetailEnd), "jump to the first or last line"},
			m.commandHelpEntry("calendar", CommandBrowseBack, "return to the selected result or schedule"),
			m.commandHelpEntry("calendar", CommandBrowseNew, "create an event"),
		}
		if m.calendarSelectedEventEditable() {
			entries = append(entries, m.commandHelpEntry("calendar", CommandBrowseEdit, "edit this event"), m.commandHelpEntry("calendar", CommandBrowseDelete, "delete this event after confirmation"))
		}
		sections = append(sections, shortcutHelpSection{"Calendar Event Detail", entries})
	case m.activeTab == tabCalendar:
		sections = append(sections, shortcutHelpSection{"Calendar", []shortcutHelpEntry{
			m.commandHelpEntry("calendar", CommandCalendarToday, "return to the current local date (browse views)"),
			m.commandHelpEntry("calendar", CommandHelpSearch, "search calendar events"),
			{"a / d / w / t", "Agenda / Day / Week / 3-Day"},
			{"Left / Right", "previous or next date range"},
			{"Enter", "open event detail"},
			m.commandHelpEntry("calendar", CommandBrowseBack, "close event detail"),
			m.commandHelpEntry("calendar", CommandBrowseNew, "create an event"),
			m.commandHelpEntry("calendar", CommandBrowseEdit, "edit the selected event (editable calendars)"),
			m.commandHelpEntry("calendar", CommandBrowseDelete, "delete the selected event after confirmation (editable calendars)"),
			m.commandHelpEntry("calendar", CommandPaneNext, "next calendar panel"),
			m.commandHelpEntry("calendar", CommandPanePrev, "previous calendar panel"),
			m.commandHelpEntry("calendar", CommandAppRefresh, "refresh events, keeping the browsed date"),
		}})
	case m.activeTab == tabMemories:
		sections = append(sections, m.memoriesShortcutHelpSection())
	default:
		section := m.timelineShortcutHelpSection()
		if m.timelineHasAttachments() && !m.timeline.quickReplyOpen {
			section.Entries = append(section.Entries, m.commandHelpEntry("timeline", CommandAttachmentInspect, "inspect selected file locally or hide its untrusted text"), m.commandHelpEntry("timeline", CommandAttachmentsToggle, "show attachments or fold the file list"))
		}
		sections = append(sections, section)
	}
	if m.usesDefaultKeyboardProfile() {
		sections = append(sections, m.defaultLegacyShortcutHelpSection())
	}
	return sections
}

func (m *Model) chatShortcutHelpSection() shortcutHelpSection {
	entries := []shortcutHelpEntry{
		{"Esc", "close the chat drawer and let a running request finish"},
		{"Tab / Shift+Tab", "move focus between visible panels"},
	}
	if m.chatAgent == nil {
		entries[0].Desc = "close the chat drawer"
		entries = append(entries, shortcutHelpEntry{m.commandHelpKey(keyboardScopeGlobal, CommandAppSettings), "after closing Chat, open Settings and choose AI"})
		return shortcutHelpSection{"Chat", entries}
	}
	sources := m.chatActionKey(CommandChatSources)
	if alternate, ok := m.scopedCommand("chat", "ctrl+o"); ok && alternate == CommandChatSources && sources != "Ctrl+O" {
		sources += " / Ctrl+O"
	}
	send := "send when ready, drafts are never queued"
	if m.chatWaiting {
		send = "keep editing while Chat works · drafts are never queued"
	}
	return shortcutHelpSection{"Chat", append([]shortcutHelpEntry{
		{"Enter", send},
		{sources, "open Sources without changing your draft"},
		{m.chatActionKey(CommandChatRetry), "review a failed or stopped question before retrying"},
		{m.chatActionKey(CommandChatStop), "stop the running request and keep the draft"},
		{"/sources", "inspect cited mail locally · type commands on their own line"},
		{"/matches", "view Timeline matches proposed by the last reply"},
		{"/retry / /stop", "review the last failure or stop a running request"},
		{"/clear / /clean", "reset the chat conversation"},
		{"Up / Down", "scroll the chat transcript by one line"},
		{"PgUp / PgDn", "scroll the chat transcript by one page"},
		{"Home / End", "jump to the oldest or newest chat transcript line"},
	}, entries...)}
}

func (m *Model) sourceShortcutHelp(reader bool) []shortcutHelpSection {
	action, back := "select source", "return to the Chat answer"
	entries := []shortcutHelpEntry{}
	if reader {
		action, back = "scroll mail", "return to the same source or cancel lookup"
	} else {
		entries = append(entries, m.commandHelpEntry("sources", CommandSourceOpen, "open or locate the selected source mail"))
	}
	entries = append(entries, m.commandHelpEntry("sources", CommandBrowseBack, back))
	entries = append(entries,
		shortcutHelpEntry{m.commandHelpPair("sources", CommandPaneUp, CommandPaneDown), action},
		shortcutHelpEntry{m.commandHelpPair("sources", CommandSourcePageUp, CommandSourcePageDown), "scroll by page"},
		shortcutHelpEntry{m.commandHelpPair("sources", CommandSourceHome, CommandSourceEnd), "jump to beginning or end"},
	)
	return []shortcutHelpSection{{m.shortcutHelpContextTitle(), entries}}
}

func (m *Model) memoriesShortcutHelpSection() shortcutHelpSection {
	return shortcutHelpSection{"Memories", []shortcutHelpEntry{
		{"h/j/k/l or arrows", "move within the focused memory pane"},
		{"Tab / Shift+Tab", "cycle filter, list, dossier, and source panes"},
		m.commandHelpEntry("memories", CommandHelpSearch, "focus memory search"),
		m.commandHelpEntry("memories", CommandSourceOpen, "inspect source evidence, then open or locate cited mail"),
		{"o", "show note path when recorded"},
		{"r", "refresh memory exploration"},
		{"x", "hide the selected row for this session"},
		m.commandHelpEntry("memories", CommandMemoryRestore, "undo the last hide"),
		{"Esc", "clear search or close source inspection"},
	}}
}

func (m *Model) composeShortcutHelpSection() shortcutHelpSection {
	if m.composeAIReviewActive() {
		if m.composeAIShowOriginal {
			return shortcutHelpSection{"Original draft · read only", []shortcutHelpEntry{
				{"Tab", "return to the editable suggestion"},
				{"Esc", "discard the suggestion and return to the draft"},
			}}
		}
		return shortcutHelpSection{"Edit AI suggestion", []shortcutHelpEntry{
			{"Ctrl+L", "accept the suggestion into the draft"},
			{"Ctrl+Enter", "accept if the terminal reports this chord"},
			{"Tab", "compare with the original, then press Tab to edit again"},
			{"Enter", "insert a line break"},
			{"0–9", "type numbers in the suggestion"},
			{"Esc", "discard the suggestion and return to the draft"},
			{"Ctrl+Alt+C/B", "show CC or BCC"},
		}}
	}
	entries := []shortcutHelpEntry{{"Tab", "move to the next Compose field"}}
	if m.composeAIJustAccepted {
		entries = append(entries, shortcutHelpEntry{"Ctrl+S", "send the current message"})
	} else {
		entries = append(entries,
			shortcutHelpEntry{"Ctrl+Enter", "send the current message"},
			shortcutHelpEntry{"Ctrl+S", "send fallback for terminals that do not report Ctrl+Enter"})
	}
	entries = append(entries, []shortcutHelpEntry{
		{"Ctrl+P", "toggle Markdown preview"},
		{"Ctrl+A", "attach a file"},
		{"Ctrl+X", "open the draft body in an external editor"},
		{"Ctrl+Alt+C/B", "show and focus CC or BCC"},
		{"Ctrl+K", "focus the inline AI instruction field"},
		{"Ctrl+J", "suggest a subject from the draft"},
		{"Esc", "dismiss Compose status, subject suggestion, or AI bar"},
	}...)
	if len(m.composeMemoryPrep.Nudges) > 0 {
		entries = append(entries,
			shortcutHelpEntry{"Alt+J/K", "choose the next or previous Radar reminder"},
			shortcutHelpEntry{"Alt+O", "review the source, reason and outgoing text"},
			shortcutHelpEntry{"Alt+I", "insert the selected phrase, previewing first if clipped"},
		)
	}
	if m.composeIdentitySearchEnabled() {
		entries = append(entries, shortcutHelpEntry{"From: type / ↑↓", "filter and choose a sending identity; Enter or Esc clears filter"})
	}
	if m.composeAIPanel {
		entries = append(entries,
			shortcutHelpEntry{"Ctrl+T", "open the Translate dropdown"},
			shortcutHelpEntry{"Ctrl+Y", "open the Style dropdown"},
			shortcutHelpEntry{"Ctrl+F", "fix typos in the current draft"},
			shortcutHelpEntry{"Ctrl+N", "shorten the current draft"},
			shortcutHelpEntry{"Ctrl+E", "expand the current draft"},
			shortcutHelpEntry{"Ctrl+Z", m.composeAIHistoryLabel() + " the last AI rewrite or Radar insertion. Appended text stays."},
		)
	}
	if m.composePreserved != nil {
		entries = append(entries, shortcutHelpEntry{"Ctrl+O", "cycle preservation mode for the original reply or forward context"})
		entries = append(entries, shortcutHelpEntry{"j / k", "scroll the focused original-message context"})
		if m.hasForwardedAttachments() {
			if m.composeField == composeFieldForwardedAttachments {
				entries = append(entries, shortcutHelpEntry{"↑ / ↓", "choose a forwarded file"}, shortcutHelpEntry{"x", "exclude or restore only the selected file"})
			} else {
				entries = append(entries, shortcutHelpEntry{"Tab", "move through fields to review forwarded files"})
			}
		}
	}
	return shortcutHelpSection{"Compose", entries}
}

func (m *Model) contactsShortcutHelpSection() shortcutHelpSection {
	if m.contactSearchMode != "" {
		return shortcutHelpSection{"Contacts Search", []shortcutHelpEntry{
			{"?", "first for semantic search, literal anywhere else"},
			{"Enter", "apply the filter"},
			{"Esc", "clear the search and show all contacts"},
		}}
	}
	if m.contactPreviewEmail != nil {
		entries := []shortcutHelpEntry{
			{"Mouse drag", "select visible header, address, and body text"},
			{"y", "copy the active preview text selection"},
			{"m", "release or restore terminal mouse capture"},
			m.commandHelpEntry("contacts", CommandBrowseBack, "back to the selected contact"),
		}
		if m.contactsHasAttachments() {
			files := []shortcutHelpEntry{
				m.commandHelpEntry("contacts", CommandAttachmentSave, "save attachment to a chosen path"),
				m.commandHelpEntry("contacts", CommandAttachmentsToggle, "show attachments or fold the file list"),
			}
			if len(m.contactPreviewBody.Attachments) > 1 {
				files = append(files, shortcutHelpEntry{m.commandHelpKey("contacts", CommandAttachmentPrev) + "/" + m.commandHelpKey("contacts", CommandAttachmentNext), "select previous or next attachment"})
			}
			entries = append(files, entries...)
		}
		if m.contactsPrintablePreviewLoaded() {
			if !m.previewPrinterUnsupported() {
				entries = append(entries, m.commandHelpEntry("contacts", CommandPreviewPrint, "print the loaded preview"))
			}
		}
		return shortcutHelpSection{"Contacts Preview", entries}
	}
	if len(m.contactsFiltered) == 0 && m.contactDetail == nil {
		entries := []shortcutHelpEntry{}
		if m.contactFilterMode != "" {
			entries = append(entries, m.commandHelpEntry("contacts", CommandBrowseBack, "clear filter and show all contacts"))
		}
		entries = append(entries, m.commandHelpEntry("contacts", CommandHelpSearch, "start a new search, type ? first for semantic search"))
		return shortcutHelpSection{"Contacts", entries}
	}
	next := shortcutHelpEntry{m.contactsPaneKeys(CommandPaneNext, keyDisplayHelp), "switch between the list and recent emails after opening a contact"}
	prev := shortcutHelpEntry{m.contactsPaneKeys(CommandPanePrev, keyDisplayHelp), "switch panes in reverse"}
	upDown := m.commandHelpKey("contacts", CommandPaneUp) + "/" + m.commandHelpKey("contacts", CommandPaneDown)
	if m.contactFocusPanel == 1 && m.contactDetail != nil {
		return shortcutHelpSection{"Contacts Detail", []shortcutHelpEntry{
			{upDown, "navigate recent emails"},
			m.commandHelpEntry("contacts", CommandContactsActivate, "open selected email preview"),
			next, prev,
			m.commandHelpEntry("contacts", CommandPaneLeft, "focus the contact list"),
			m.commandHelpEntry("contacts", CommandBrowseBack, "close contact detail"),
			{"Mouse drag", "select visible contact detail or recent-email text"},
			{"y", "copy the active detail text selection"},
			{"m", "release or restore terminal mouse capture"},
		}}
	}
	return shortcutHelpSection{"Contacts", []shortcutHelpEntry{
		{upDown, "navigate contacts"},
		m.commandHelpEntry("contacts", CommandContactsActivate, "open contact detail"),
		next, prev,
		m.commandHelpEntry("contacts", CommandPaneRight, "focus recent emails in an open contact"),
		m.commandHelpEntry("contacts", CommandHelpSearch, "start contact search and type ? first for semantic search"),
		{"e", "enrich the selected contact"},
		m.commandHelpEntry("contacts", CommandBrowseBack, "close detail or clear search"),
	}}
}

func (m *Model) timelineShortcutHelpSection() shortcutHelpSection {
	if m.timeline.quickReplyOpen {
		return shortcutHelpSection{"Timeline Quick Replies", []shortcutHelpEntry{
			{"j/k or arrows", "navigate suggested replies"},
			{"1-8", "choose a reply by number"},
			{"Enter", "open selected reply in Compose"},
			{"Esc", "close quick replies"},
		}}
	}
	if !m.timelineIsReadOnlyDiagnostic() && m.currentTimelineFocusedDraftEmail() != nil && (!m.timeline.searchMode || m.timeline.searchFocus == timelineSearchFocusResults) {
		return shortcutHelpSection{"Resume Draft", []shortcutHelpEntry{
			m.commandHelpEntry("timeline", CommandTimelineActivate, "Resume draft in Compose"),
			m.commandHelpEntry("timeline", CommandDraftResume, "Resume draft (alternate shortcut)"),
			m.commandHelpEntry("timeline", CommandPaneRight, "Preview draft from the list"),
			m.commandHelpEntry("timeline", CommandPaneNext, "switch between list and preview"),
			{"j/k or arrows", "navigate list or scroll preview"},
			{"[ / ]", "navigate attachments in preview"},
			m.commandHelpEntry("timeline", CommandPreviewFullScreen, "toggle full-screen preview"),
			{"v / y / Y", "visual selection and copy in preview"},
			m.commandHelpEntry("timeline", CommandComposeNew, "open a blank Compose screen"),
			m.commandHelpEntry("timeline", CommandMailDeleteConfirm, "discard draft after confirmation"),
			m.commandHelpEntry("timeline", CommandMailDeleteImmediate, "delete draft immediately"),
			{"Ctrl+S", "send draft after confirmation"},
			m.commandHelpEntry("timeline", CommandBrowseBack, "close preview or return to search"),
		}}
	}
	readerFocused := m.timeline.selectedEmail != nil && (m.focusedPanel == panelPreview || m.timeline.fullScreen)
	if m.timeline.searchMode && !readerFocused {
		if m.timelineIsReadOnlyDiagnostic() {
			return shortcutHelpSection{"Timeline Search", []shortcutHelpEntry{
				{"Type", "Search this read-only view locally."},
				{"Enter", "run search or move to results"},
				{"Esc", "back out of search"},
			}}
		}
		entries := []shortcutHelpEntry{
			{"Type", "Search this folder. Type /*term in the field for all folders or ? query for semantic search."},
			{"Enter", "run search or move to results"},
			{"Ctrl+I", "run server search"},
			{"Esc", "Return to search, then clear it. Only messages in the restored list stay selected."},
		}
		if m.timeline.searchFocus == timelineSearchFocusResults {
			entries = append(entries,
				shortcutHelpEntry{"Space", "toggle selection for all messages in this row"},
				m.commandHelpEntry("timeline", CommandMailDeleteConfirm, "delete highlighted or selected mail after confirmation"),
				m.commandHelpEntry("timeline", CommandMailDeleteImmediate, "delete highlighted or selected mail immediately"),
				m.commandHelpEntry("timeline", CommandMailArchiveCurrent, "archive highlighted or selected mail immediately"),
				m.commandHelpEntry("timeline", CommandMailMove, "move messages from one account to a folder"),
				m.commandHelpEntry("timeline", CommandMailLabels, "clear checks to edit provider labels on one message"),
			)
		}
		return shortcutHelpSection{"Timeline Search", entries}
	}
	if readerFocused {
		if m.timeline.selectedEmail.IsDraft {
			return shortcutHelpSection{"Timeline Draft", []shortcutHelpEntry{
				{"j/k or arrows", "scroll preview"},
				m.commandHelpEntry("timeline", CommandPaneNext, "switch between list and preview"),
				{"h / Left arrow", "return focus to the Timeline list without closing preview"},
				{"[ / ]", "navigate attachments when preview focus has attachments"},
				{"l / Right / ]", "open preview, or focus an already-open preview from list focus"},
				m.commandHelpEntry("timeline", CommandComposeNew, "open a blank Compose screen"),
				{"U", "mark unread"},
				m.commandHelpEntry("timeline", CommandBrowseEdit, "edit draft in Compose"),
				{"Ctrl+S", "send draft after confirmation"},
				m.commandHelpEntry("timeline", CommandMailDeleteConfirm, "discard draft after confirmation"),
				m.commandHelpEntry("timeline", CommandMailDeleteImmediate, "delete draft immediately"),
				m.commandHelpEntry("timeline", CommandPreviewFullScreen, "toggle full-screen preview"),
				{"v / y / Y", "visual selection and copy"},
				m.commandHelpEntry("timeline", CommandBrowseBack, "close preview"),
			}}
		}
		hasUnsub := m.timeline.selectedEmail != nil && m.timeline.bodyMessageID == m.timeline.selectedEmail.MessageID && previewHasUnsubscribe(m.timeline.body)
		entries := []shortcutHelpEntry{
			{"j/k or arrows", "scroll preview"},
			m.commandHelpEntry("timeline", CommandPaneNext, "switch between list and preview"),
			{"h / Left arrow", "return focus to the Timeline list without closing preview"},
			{"[ / ]", "navigate attachments when preview focus has attachments"},
			{"l / Right / ]", "open preview, or focus an already-open preview from list focus"},
			m.commandHelpEntry("timeline", CommandComposeNew, "open a blank Compose screen"),
			m.commandHelpEntry("timeline", CommandTimelineGroupCycle, "group by sender, domain or thread (cycle Timeline grouping)"),
			m.commandHelpEntry("timeline", CommandTimelineSortCycle, "cycle Timeline sorting"),
			m.commandHelpEntry("timeline", CommandMailReplyAll, "reply all"),
			m.commandHelpEntry("timeline", CommandMailReplySender, "reply sender"),
			m.commandHelpEntry("timeline", CommandMailForward, "forward"),
			m.commandHelpEntry("timeline", CommandMailDeleteConfirm, "delete after confirmation"),
			m.commandHelpEntry("timeline", CommandMailDeleteImmediate, "delete immediately"),
			m.commandHelpEntry("timeline", CommandMailArchiveCurrent, "archive immediately"),
			m.commandHelpEntry("timeline", CommandMailMove, "move to a folder"),
			m.commandHelpEntry("timeline", CommandMailLabels, "edit provider labels on highlighted mail"),
			{"* / " + m.commandHelpKey("timeline", CommandMailReclassify), "star or re-classify"},
		}
		if hasUnsub {
			entries = append(entries,
				m.commandHelpEntry("timeline", CommandMailUnsubscribeConfirm, "unsubscribe after confirmation"),
				m.commandHelpEntry("timeline", CommandMailUnsubscribeImmediate, "unsubscribe immediately without confirmation"),
			)
		} else {
			entries = append(entries, shortcutHelpEntry{"U", "mark unread"})
		}
		entries = append(entries, m.commandHelpEntry("timeline", CommandMailHideFuture, "hide future mail"))
		entries = append(entries,
			m.commandHelpEntry("timeline", CommandPreviewRevealRemoteImages, "reveal linked remote images in this message"),
			m.commandHelpEntry("timeline", CommandPreviewMemoryToggle, "expand or collapse related memory context"),
			m.commandHelpEntry("timeline", CommandPreviewFullScreen, "toggle full-screen preview"),
			shortcutHelpEntry{"v / y / Y", "visual selection and copy"},
			m.commandHelpEntry("timeline", CommandBrowseBack, "close preview"),
		)
		if m.timelineHasAttachments() && !m.timelineIsReadOnlyDiagnostic() {
			entries = append(entries, shortcutHelpEntry{"s", "Save attachment from the reader. Choose with [ or ], then press s to save."})
		}
		if m.timelinePrintablePreviewLoaded() {
			if !m.previewPrinterUnsupported() {
				entries = append(entries, m.commandHelpEntry("timeline", CommandPreviewPrint, "print the loaded preview"))
			}
		}
		return shortcutHelpSection{"Timeline Preview", entries}
	}
	return shortcutHelpSection{"Timeline", []shortcutHelpEntry{
		{"↑ / ↓", "navigate messages and threads (legacy j / k)"},
		{"l / Right / ]", "preview the highlighted message, or focus an already-open preview"},
		{"h / Left / [", "fold an expanded thread, or close preview and focus folders"},
		m.commandHelpEntry("timeline", CommandComposeNew, "open a blank Compose screen"),
		m.commandHelpEntry("timeline", CommandTimelineGroupCycle, "group by sender, domain or thread (cycle Timeline grouping)"),
		m.commandHelpEntry("timeline", CommandTimelineSortCycle, "cycle Timeline sorting"),
		m.commandHelpEntry("timeline", CommandMailReplyAll, "reply all to highlighted non-draft email"),
		m.commandHelpEntry("timeline", CommandMailReplySender, "reply sender to highlighted non-draft email"),
		m.commandHelpEntry("timeline", CommandMailForward, "forward highlighted non-draft email"),
		m.commandHelpEntry("timeline", CommandMailDeleteConfirm, "delete highlighted or selected mail after confirmation"),
		m.commandHelpEntry("timeline", CommandMailDeleteImmediate, "delete highlighted or selected mail immediately"),
		m.commandHelpEntry("timeline", CommandMailArchiveCurrent, "archive highlighted or selected mail immediately"),
		m.commandHelpEntry("timeline", CommandMailMove, "move highlighted or selected mail to a folder"),
		m.commandHelpEntry("timeline", CommandMailLabels, "edit provider labels; keep Inbox unchanged"),
		m.commandHelpEntry("timeline", CommandTimelineActivate, "expand a thread or open an email preview"),
		{"Space", "select highlighted messages"},
		{"Shift+Up / Shift+Down", "toggle Timeline selection when supported"},
		{"V then j/k", "fallback toggle selection without shifted arrows"},
		m.commandHelpEntry("timeline", CommandBrowseBack, "clear selected Timeline messages after local preview/search state is closed"),
		{"U", "mark unread"},
		m.commandHelpEntry("timeline", CommandBrowseEdit, "edit highlighted draft"),
		{"Ctrl+S", "send highlighted draft"},
		{"* / " + m.commandHelpKey("timeline", CommandMailReclassify), "star or re-classify"},
		m.commandHelpEntry("timeline", CommandHelpSearch, "start Timeline search; type ? query for semantic search"),
		{"Ctrl+D / Ctrl+U", "half-page down or up"},
		m.commandHelpEntry("timeline", CommandPaneNext, "next visible panel; Tab remains an alias"),
		m.commandHelpEntry("timeline", CommandPanePrev, "previous visible panel; Shift+Tab remains an alias"),
	}}
}

func (m *Model) defaultLegacyShortcutHelpSection() shortcutHelpSection {
	return shortcutHelpSection{"Default Legacy Aliases", []shortcutHelpEntry{
		{"c", "legacy alias for Ctrl+N new message"},
		{"r / R", "single-letter aliases for reply sender and reply all"},
		{"f / F", "legacy alias for Ctrl+F forward in Timeline"},
		{"d / Backspace", "legacy aliases for Delete confirmed delete"},
		{"D / Shift+Backspace", "legacy aliases for Shift+Delete immediate delete"},
		{"e / E", "secondary aliases for a archive when not editing a draft"},
		{"Tab / Shift+Tab", "legacy aliases for F6 / Shift+F6 pane focus"},
		{"h/j/k/l", "legacy navigation aliases; Vim keeps them as primaries"},
	}}
}
