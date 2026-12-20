package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

func (m *Model) timelineHasAttachments() bool {
	return !m.timeline.bodyLoading && m.timelineBodyLoadedFor(m.timeline.selectedEmail) && len(m.timeline.body.Attachments) != 0
}

// Place file controls above the filenames, away from the first sentence.
func (m *Model) attachmentHeading(width, count int, full bool) string {
	label := fmt.Sprintf(" Attachments (%d)", count)
	var keys, compact string
	switch {
	case m.timelineIsReadOnlyDiagnostic():
		keys = "read only"
	case full:
		// The footer shows file and save controls in this layout.
	case m.timeline.attachmentSavePrompt:
		keys, compact = "Enter: save  Esc: cancel", "Enter save Esc cancel"
	case m.focusedPanel == panelTimeline:
		key := m.readerFocusKey()
		keys, compact = key+": focus reader", key+": read"
	case m.focusedPanel == panelPreview && count > 1:
		keys, compact = "[ / ]: select   s: save", "[/] pick  s save"
	case m.focusedPanel == panelPreview:
		keys = "s: save"
	}
	fits := func() bool { return ansi.StringWidth(label+"  "+keys) <= width }
	if compact != "" && !fits() {
		keys = compact
	}
	if keys != "" && !fits() {
		label = " " + countLabel(count, "file", "files")
		if !fits() {
			return m.theme.Chrome.HintBar.Style().Bold(true).Width(width).Render(truncateVisual(keys, width))
		}
	}
	title := m.theme.Chrome.TitleBar.Style().Render(truncateVisual(label, width))
	remaining := width - ansi.StringWidth(title)
	if remaining < 1 {
		return title
	}
	if keys != "" {
		keys = "  " + keys
	}
	return title + m.theme.Chrome.HintBar.Style().Width(remaining).Bold(true).Render(truncateVisual(keys, remaining))
}

// Use the same attachment window and save prompt in both readers, including
// when measuring native image offsets or mapping mouse selection to text.
func (m *Model) timelineAttachmentLines(width int, full bool) []string {
	if width < 1 || !m.timelineHasAttachments() {
		return nil
	}
	files := m.timeline.body.Attachments

	limit := 2
	if m.windowHeight >= 32 {
		limit = 4
	}
	selected := m.timeline.selectedAttachment
	start := max(0, selected-limit+1)
	end := min(len(files), start+limit)
	lines := []string{m.attachmentHeading(width, len(files), full)}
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
			lines = append(lines, style.Render(truncateVisual(warning, width)))
		}
		const prompt = "Save to: "
		input := m.timeline.attachmentSaveInput
		input.Prompt = ""
		input.SetWidth(max(1, width-ansi.StringWidth(prompt)-1))
		input.SetCursor(input.Position())
		lines = append(lines, style.Render(prompt)+input.View())
	}
	lines = append(lines, m.theme.Chrome.TitleBar.Style().Render(strings.Repeat("─", width)))
	if !full && width >= 52 {
		lines = append(lines, "")
	}
	return lines
}

func (m *Model) timelineFullScreenFooter(width, total, visible int) string {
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
	return truncateVisual(hints, width)
}
