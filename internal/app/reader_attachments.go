package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *Model) timelineHasAttachments() bool {
	return !m.timeline.bodyLoading && m.timelineBodyLoadedFor(m.timeline.selectedEmail) && len(m.timeline.body.Attachments) != 0
}

// Keep the toggle next to the file count. The focused folded row tracks
// bracket-key navigation even while the filenames are hidden.
func (m *Model) attachmentHeading(width, count int, full bool) string {
	focused := full || m.focusedPanel == panelPreview
	shortLabel := countLabel(count, "file", "files")
	label := fmt.Sprintf("Attachments (%d)", count)
	toggle := m.attachmentToggleKey()
	action := "hide"
	if m.attachmentsFolded() {
		action = "show"
		if focused && count > 1 {
			shortLabel = fmt.Sprintf("Files %d/%d", m.timeline.selectedAttachment+1, count)
		}
		label = shortLabel
	}

	var keys, compact string
	switch {
	case m.timeline.attachmentSavePrompt:
		label, toggle = shortLabel, ""
		keys, compact = "Enter save  Esc cancel", "Esc cancel"
	case m.timelineIsReadOnlyDiagnostic():
		keys, compact = "read only", "read only"
		if focused && count > 1 {
			keys = "[/]  read only"
		}
	case !focused:
		keys, compact = m.readerFocusKey()+": read", m.readerFocusKey()+" read"
	case count > 1:
		keys, compact = "[/] select  s: save", "[/] pick  s save"
	default:
		keys, compact = "s: save", "s save"
	}
	if toggle != "" {
		keys = toggle + " " + action + "  " + keys
		compact = toggle + " " + action + " " + compact
	}
	if ansi.StringWidth(label+"  "+keys) > width {
		keys = compact
	}
	if ansi.StringWidth(label+" "+keys) > width {
		label = shortLabel
	}
	if ansi.StringWidth(label+" "+keys) > width {
		keys = strings.ReplaceAll(keys, "  ", " ")
	}
	if ansi.StringWidth(label+" "+keys) > width {
		keys = strings.Replace(keys, "[/] pick", "[/]", 1)
	}
	if toggle != "" && ansi.StringWidth(label+" "+keys) > width {
		keys = strings.Replace(keys, toggle+" "+action, toggle, 1)
	}
	title := m.theme.Chrome.TitleBar.Style().Render(truncateVisual(label, width))
	space := width - ansi.StringWidth(title)
	if space <= 0 {
		return title
	}
	padding := min(2, max(0, space-ansi.StringWidth(keys)))
	hint := strings.Repeat(" ", padding) + keys
	return title + m.theme.Chrome.HintBar.Style().Width(space).Bold(true).Render(truncateVisual(hint, space))
}

// Use the same attachment window and save prompt in both readers, including
// when measuring native image offsets or mapping mouse selection to text.
func (m *Model) timelineAttachmentLines(width int, full bool) []string {
	if width < 1 || !m.timelineHasAttachments() {
		return nil
	}
	files := m.timeline.body.Attachments
	lines := []string{m.attachmentHeading(width, len(files), full)}
	if m.attachmentsFolded() && !m.timeline.attachmentSavePrompt {
		return lines
	}

	limit := 2
	if m.windowHeight >= 32 {
		limit = 4
	}
	if m.timeline.attachmentSavePrompt && (m.attachmentsFolded() || m.windowHeight < 24) {
		limit = 1
	}
	selected := clampInt(m.timeline.selectedAttachment, 0, len(files)-1)
	start := max(0, selected-limit+1)
	end := min(len(files), start+limit)
	for i := start; i < end; i++ {
		att := files[i]
		prefix := "  "
		style := m.theme.Chrome.HintBar.Style()
		if i == selected {
			prefix = mailCursorMark(m.theme) + " "
			style = m.theme.Focus.SelectionActive.Style()
			if !full && m.focusedPanel != panelPreview {
				style = m.theme.Focus.SelectionInactive.Style()
			}
		}
		if len(files) > limit {
			prefix += fmt.Sprintf("%d/%d ", i+1, len(files))
		}
		name := mailHeaderText(att.Filename)
		size := fmt.Sprintf("%.1f KB", float64(att.Size)/1024)
		if att.Size >= 1024*1024 {
			size = fmt.Sprintf("%.1f MB", float64(att.Size)/(1024*1024))
		}
		label := prefix + name
		// Keep sizes aligned and close to the names even on a very wide terminal.
		nameWidth := ansi.StringWidth(label)
		if space := width - nameWidth - ansi.StringWidth(size); space >= 2 {
			mime := mailHeaderText(att.MIMEType)
			if mime != "" && space >= 4+ansi.StringWidth(mime) {
				space -= 2 + ansi.StringWidth(mime)
				size += "  " + mime
			}
			gap := min(space, max(2, 36-nameWidth))
			label += strings.Repeat(" ", gap) + size
		}
		lines = append(lines, style.Width(width).Render(truncateVisual(label, width)))
	}
	if m.timeline.attachmentSavePrompt {
		style := m.theme.Severity.Info.Style()
		if warning := m.timeline.attachmentSaveWarning; warning != "" {
			if ansi.StringWidth(warning) > width && strings.Contains(warning, " already exists. Suggested: ") {
				warning = "File already exists. Suggested path:"
			}
			lines = append(lines, m.theme.Severity.Warning.Style().Render(truncateVisual(mailHeaderText(warning), width)))
		}
		const prompt = "Save to: "
		input := m.timeline.attachmentSaveInput
		input.Prompt = ""
		// Show ordinary destinations across two rows. For longer paths,
		// follow the cursor and indicate hidden text at either edge.
		input.SetWidth(0)
		input.SetCursor(input.Position())
		field := input.View()
		available := max(1, 2*width-ansi.StringWidth(prompt)-1)
		if total := ansi.StringWidth(field); total > available {
			cursor := ansi.StringWidth(string([]rune(input.Value())[:input.Position()]))
			span := max(1, available-2)
			start := clampInt(cursor-span/2, 0, total-span)
			field = ansi.Cut(field, start, start+span)
			if start > 0 {
				field = "…" + field
			}
			if start+span < total {
				field += "…"
			}
		}
		wrapped := ansi.Hardwrap(style.Render(prompt)+field, width, true)
		lines = append(lines, strings.Split(wrapped, "\n")...)
		// In a very short pane the path can consume the last line of mail.
		if limit == 1 && m.windowHeight < 20 {
			return lines
		}
	}
	lines = append(lines, m.theme.Chrome.TitleBar.Style().Render(strings.Repeat("─", width)))
	if !full && width >= 52 && !m.compactLayout(m.windowHeight) {
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) timelineFullScreenFooter(width, total, visible int) string {
	switch m.topDialog() {
	case dialogPrint:
		return truncateVisual(m.previewPrintHints(), width)
	case dialogHelp:
		return truncateVisual(m.shortcutHelpHintBarText(), width)
	}
	if !m.timeline.attachmentSavePrompt && (m.statusMessage == layoutSaveFailed || m.statusMessage == timelineReaderChanged) {
		return truncateVisual(" esc: exit  "+m.statusMessage, width)
	}
	hints := " z/esc: exit full-screen"
	if m.timeline.attachmentSavePrompt {
		hints = " Enter: save  Esc: cancel"
	} else if m.timelineBodyLoadedFor(m.timeline.selectedEmail) {
		if len(m.timeline.body.Attachments) > 1 {
			hints += "  [/] file"
		}
		if len(m.timeline.body.Attachments) > 0 && !m.timelineIsReadOnlyDiagnostic() {
			hints += "  s save"
		}
	}
	if total > visible {
		offset := m.timeline.bodyScrollOffset
		progress := fmt.Sprintf(" ↑↓ j/k  line %d/%d  %d%%  │ ", offset+1, total, offset*100/(total-visible))
		if ansi.StringWidth(progress+hints) <= width {
			hints = progress + hints
		}
	}
	// Retain the scroll position and file controls before offering more actions.
	add := func(action string) {
		if action != "" && ansi.StringWidth(hints+"  "+action) <= width {
			hints += "  " + action
		}
	}
	add(m.modifierHelpHint())
	if !m.timeline.attachmentSavePrompt && !m.timeline.quickReplyOpen && !m.loading &&
		!m.timelineIsReadOnlyDiagnostic() && m.timeline.selectedEmail != nil && !m.timeline.selectedEmail.IsDraft {
		add(m.timelineAction(CommandMailReplySender, "reply"))
	}
	return truncateVisual(hints, width)
}
