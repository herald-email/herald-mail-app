package app

import (
	"sort"
	"strconv"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func modifierNames(mods tea.KeyMod) string {
	var names []string
	for _, p := range []struct {
		mod  tea.KeyMod
		name string
	}{{tea.ModCtrl, "Ctrl"}, {tea.ModAlt, "Alt"}, {tea.ModShift, "Shift"}} {
		if mods.Contains(p.mod) {
			names = append(names, p.name)
		}
	}
	return strings.Join(names, "+")
}

func keyModifierMask(key string) tea.KeyMod {
	var mods tea.KeyMod
	parts := strings.Split(key, "+")
	for _, p := range parts[:len(parts)-1] {
		switch strings.ToLower(p) {
		case "ctrl":
			mods |= tea.ModCtrl
		case "alt":
			mods |= tea.ModAlt
		case "shift":
			mods |= tea.ModShift
		}
	}
	base := []rune(parts[len(parts)-1])
	if len(base) == 1 && unicode.IsUpper(base[0]) {
		mods |= tea.ModShift
	}
	return mods
}

func isFunctionHelpKey(key string) bool {
	if !strings.HasPrefix(key, "f") {
		return false
	}
	n, err := strconv.Atoi(strings.TrimPrefix(key, "f"))
	return err == nil && n >= 1 && n <= 63
}

func (m *Model) modifierHelpHint() string {
	if !m.questionMarkBelongsToTextInput() && !isFunctionHelpKey(m.commandKey(keyboardScopeGlobal, CommandHelpOpen)) {
		return m.commandHint(keyboardScopeGlobal, CommandHelpOpen, "help")
	}
	return m.functionHelpHint()
}

func (m *Model) functionHelpHint() string {
	if key := m.commandKey(keyboardScopeGlobal, CommandHelpOpen); isFunctionHelpKey(key) {
		return displayShortcutKey(key, keyDisplayHelp) + ": help"
	}
	r := m.keyboard
	if r == nil {
		r = NewKeyboardResolver(nil)
	}
	var keys []string
	for key, cmd := range r.bindings[keyboardScopeGlobal][keyboardModeNormal] {
		if cmd == CommandHelpOpen && isFunctionHelpKey(key) {
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return displayShortcutKey(keys[0], keyDisplayHelp) + ": help"
	}
	return "Esc then ?: help"
}

func (m *Model) modifierBackHint() string {
	if m.activeTab == tabCompose || m.questionMarkBelongsToTextInput() || m.showLogs || m.showSettings || m.pendingDeleteConfirm || m.calendarDelete.Active || m.modifierUsesFixedOverlayControls() {
		return "Esc: back"
	}
	if m.activeTab == tabTimeline || m.activeTab == tabCalendar {
		return m.commandHelpKey(m.activeKeyboardScope(), CommandBrowseBack) + ": back"
	}
	return "Esc: back"
}

// Browse actions name commands, not keys. Effective resolver bindings supply the
// actual keys, including custom overrides and modifier-matching legacy aliases.
func (m *Model) modifierUsesFixedOverlayControls() bool {
	return m.showProblemReport || m.previewPrintChooser || m.mailMove != nil || m.activeReaderAttachments().attachmentSavePrompt || m.attachmentInputActive || (m.focusedPanel == panelChat && m.showChat)
}

func (m *Model) activeModifierActions(chrome ChromeState, defaultHints string) []shortcutHelpEntry {
	if m.modifierUsesFixedOverlayControls() {
		parts := append(strings.Split(defaultHints, "  │  "), "ctrl+c: quit")
		if m.attachmentInputActive {
			parts = append(parts, "shift+tab: previous completion")
		}
		return expandLiteralHintActions(parts)
	}

	if m.showLogs {
		return expandLiteralHintActions([]string{"L: close logs", "esc: close logs", "ctrl+c: quit"})
	}
	if m.showSettings {
		return expandLiteralHintActions(append(strings.Split(defaultHints, "  │  "), "alt+enter: newline", "ctrl+c: quit"))
	}
	if m.activeTab == tabCompose {
		parts := m.ctrlModifierHintSegments(chrome)
		if m.composeAIReviewActive() {
			return expandLiteralHintActions(parts)
		}
		parts = append(parts, "shift+tab: previous field")
		if len(m.composeMemoryPrep.Nudges) > 0 {
			parts = append(parts, "alt+j: next reminder", "alt+k: previous reminder", "alt+o: source and preview", "alt+i: preview or insert", "alt+d: dismiss memory", "alt+r: resolve memory", "alt+s: save memory", "alt+p: research person", "alt+c: research company")
		}
		return expandLiteralHintActions(parts)
	}
	if m.activeTab == tabCalendar && m.calendarEdit.Active {
		if m.calendarEdit.PickerMode != calendarEditPickerNone {
			return expandLiteralHintActions([]string{"ctrl+c: quit"})
		}
		parts := []string{"ctrl+s: save", "ctrl+u: clear", "shift+tab: previous field", "ctrl+c: quit"}
		if !m.calendarEdit.Create {
			parts = append([]string{"ctrl+d: delete"}, parts...)
		}
		return expandLiteralHintActions(parts)
	}
	if !m.shouldRouteBrowseProfileCommands() || (m.activeTab == tabTimeline && m.timeline.searchMode && m.timeline.searchFocus == timelineSearchFocusInput) {
		return expandLiteralHintActions(m.ctrlModifierHintSegments(chrome))
	}
	r := m.keyboard
	if r == nil {
		r = NewKeyboardResolver(nil)
	}
	scope := m.activeKeyboardScope()
	bindings := map[string]string{}
	for key, cmd := range r.bindings[keyboardScopeGlobal][keyboardModeNormal] {
		bindings[key] = cmd
	}
	for key, cmd := range r.bindings[scope][keyboardModeNormal] {
		bindings[key] = cmd
	}
	mail := m.activeTab == tabTimeline
	calendar := m.activeTab == tabCalendar
	writable := !mail || !m.timelineIsReadOnlyDiagnostic()
	draft := mail && m.currentTimelineDraftEmail() != nil
	message := mail && (m.currentTimelineRowEmail() != nil || m.timeline.selectedEmail != nil)
	normalMail := message && !draft && writable
	type action struct {
		command, label string
		enabled        bool
	}
	contactFiles := m.activeTab == tabContacts && m.contactsHasAttachments()
	manyFiles := contactFiles && len(m.contactPreviewBody.Attachments) > 1
	actions := []action{
		{CommandAttachmentsToggle, "files", contactFiles},
		{CommandAttachmentSave, "save attachment", contactFiles},
		{CommandAttachmentPrev, "previous file", manyFiles},
		{CommandAttachmentNext, "next file", manyFiles},
		{CommandBrowseNew, "new", (mail || calendar) && writable},
		{CommandBrowseEdit, "edit", (draft || (calendar && m.calendarSelectedEventEditable())) && writable},
		{CommandMailReplySender, "reply", normalMail}, {CommandMailReplyAll, "reply all", normalMail},
		{CommandMailForward, "forward", normalMail}, {CommandHelpSearch, "search", true},
		{CommandBrowseDelete, "delete", (mail || (calendar && m.calendarSelectedEventEditable())) && writable},
		{CommandMailDeleteImmediate, "delete now", mail && writable},
		{CommandAppRefresh, "refresh", true}, {CommandCalendarToday, "Today", calendar},
		{CommandCalendarPageUp, "page up", calendar}, {CommandCalendarPageDown, "page down", calendar},
		{CommandCalendarDetailHome, "top", calendar && m.calendarDetailOpen},
		{CommandCalendarDetailEnd, "bottom", calendar && m.calendarDetailOpen},
		{CommandPaneNext, "next panel", true}, {CommandPanePrev, "previous panel", true},
		{CommandPaneUp, "up", true}, {CommandPaneDown, "down", true},
		{CommandPaneLeft, "left", true}, {CommandPaneRight, "right", true},
		{CommandPreviewMemoryToggle, "related memory", mail && m.timeline.selectedEmail != nil},
		{CommandTimelineGroupCycle, "group", mail}, {CommandTimelineSortCycle, "sort", mail},
		{CommandAppSettings, "settings", true}, {CommandTabTimeline, "Timeline", true}, {CommandTabContacts, "Contacts", true},
		{CommandTabCalendar, "Calendar", m.calendarAvailable}, {CommandTabMemories, "Memories", true},
		{CommandAccountSwitcher, "accounts", m.hasMultipleAccounts()},
		{CommandMailReclassify, "re-classify", normalMail}, {CommandMailUnsubscribeImmediate, "unsubscribe now", normalMail && previewHasUnsubscribe(m.timeline.body)},
		{CommandMailHideFuture, "hide future mail", normalMail},
		{CommandAppQuit, "quit", true},
	}
	var result []shortcutHelpEntry
	mods := m.activeModifierMods()
	for _, a := range actions {
		if !a.enabled {
			continue
		}
		var keys []string
		for key, cmd := range bindings {
			if cmd == a.command && keyModifierMask(key)&mods == mods {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		preferred := r.PrimaryKey(scope, keyboardModeNormal, a.command)
		selected := ""
		for _, key := range keys {
			if selected == "" || key == preferred || (keyModifierMask(key) == mods && keyModifierMask(selected) != mods) {
				selected = key
			}
		}
		if selected != "" {
			result = append(result, shortcutHelpEntry{selected, a.label})
		}
	}
	var literal []string
	if mail {
		literal = append(literal, "ctrl+d: page down", "ctrl+u: page up")
		if draft {
			literal = append(literal, "ctrl+s: send draft")
		}
		if m.timeline.quickRepliesReady || m.timeline.quickReplyOpen || chrome.FocusedPanel == panelPreview {
			literal = append(literal, "ctrl+q: quick reply")
		}
		if chrome.FocusedPanel == panelPreview {
			literal = append(literal, "Y: copy all")
		}
		if chrome.FocusedPanel == panelTimeline && writable {
			literal = append(literal, "shift+up: extend selection up", "shift+down: extend selection down")
		}
	}
	for _, action := range expandLiteralHintActions(literal) {
		if _, overridden := bindings[action.Key]; !overridden {
			result = append(result, action)
		}
	}
	return result
}

// Fixed editor/search controls intentionally bypass browse profiles. Expand
// their grouped labels so combined-modifier filtering uses each actual key.
func expandLiteralHintActions(parts []string) []shortcutHelpEntry {
	var actions []shortcutHelpEntry
	for _, part := range parts {
		key, desc, ok := strings.Cut(part, ": ")
		if !ok {
			continue
		}
		prefix := ""
		if i := strings.LastIndex(key, "+"); i >= 0 {
			prefix = key[:i+1]
		}
		for i, k := range strings.Split(key, "/") {
			if i > 0 && !strings.Contains(k, "+") {
				k = prefix + k
			}
			actions = append(actions, shortcutHelpEntry{k, desc})
		}
	}
	return actions
}

// Fit complete segments and reserve a final overflow count instead of dropping
// undisplayed actions silently. The first three segments are modifier/help/back.
func wrapModifierSegments(text string, width, maxLines int) []string {
	parts := strings.Split(text, "  │  ")
	fit := func(items []string) ([]string, bool) {
		lines := []string{}
		current := ""
		for _, part := range items {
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
			}
			if len(lines) >= maxLines || ansi.StringWidth(part) > width {
				return nil, false
			}
			current = part
		}
		if current != "" {
			lines = append(lines, current)
		}
		return lines, len(lines) <= maxLines
	}
	if lines, ok := fit(parts); ok {
		return lines
	}
	for kept := len(parts) - 1; kept >= 3; kept-- {
		items := append(append([]string{}, parts[:kept]...), "+"+strconv.Itoa(len(parts)-kept)+" more")
		if lines, ok := fit(items); ok {
			return lines
		}
	}
	return wrapChromeSegments(strings.Join(parts[:min(3, len(parts))], "  │  ")+"  │  more in help", width, maxLines)
}
