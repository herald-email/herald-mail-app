package app

import (
	"fmt"
	"path/filepath"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// Both readers use the same file window and save editor. Their selections
// and destination paths belong to the originating reader.
type readerAttachments struct {
	selectedAttachment   int
	attachmentSavePrompt bool
	attachmentSaveInput  textinput.Model
	attachmentSaveIssue
	pendingSave      *attachmentSaveAttempt
	failureAfterHelp *AttachmentSavedMsg
	saveRef          models.MessageRef
	saveFile         *models.Attachment
}

func newReaderAttachments() readerAttachments {
	input := textinput.New()
	input.Placeholder = "~/Downloads/"
	// A textinput limit silently truncates pasted paths and numbered suggestions.
	// Keep the full destination so the filesystem can reject an overlong name.
	return readerAttachments{attachmentSaveInput: input}
}

func (m *Model) activeReaderAttachments() *readerAttachments {
	if m.activeTab == tabContacts {
		return &m.contactFiles
	}
	return &m.timeline.readerAttachments
}

func (f *readerAttachments) openSave(email *models.EmailData, body *models.EmailBody) {
	if f.attachmentSavePrompt || email == nil || body == nil || f.selectedAttachment < 0 || f.selectedAttachment >= len(body.Attachments) {
		return
	}
	f.saveRef = email.MessageRef()
	f.saveFile = &body.Attachments[f.selectedAttachment]
	name := filepath.Base(strings.ReplaceAll(strings.TrimSpace(mailSingleLine(f.saveFile.Filename)), "\\", "/"))
	if name == "." || name == ".." || name == "/" {
		name = "attachment"
	}
	f.pendingSave = nil
	f.failureAfterHelp = nil
	path, issue := checkAttachmentDestination(expandTilde("~/Downloads/"+name), false)
	f.attachmentSaveInput.SetValue(path)
	f.attachmentSaveInput.CursorEnd()
	f.attachmentSaveInput.Focus()
	f.attachmentSaveIssue = issue
	f.attachmentSavePrompt = true
}

func (m *Model) savePathHasEmojiMarker() bool {
	if m.activeTab == tabTimeline && m.timeline.fullScreen {
		return false
	}
	path := m.activeReaderAttachments().attachmentSaveInput.Value()
	return m.splitReaderText(path) != path
}

func (m *Model) handleReaderAttachmentSave(msg tea.KeyPressMsg) tea.Cmd {
	f := m.activeReaderAttachments()
	var cmd tea.Cmd
	switch msg.String() {
	case "enter":
		contacts := m.activeTab == tabContacts
		email, body := m.timeline.selectedEmail, m.timeline.body
		if contacts {
			email, body = m.contactPreviewEmail, m.contactPreviewBody
		}
		if email != nil && body != nil && f.selectedAttachment >= 0 && f.selectedAttachment < len(body.Attachments) {
			if f.saveFile != nil && (email.MessageRef() != f.saveRef || &body.Attachments[f.selectedAttachment] != f.saveFile) {
				if contacts {
					m.contactStatusMessage = "Message changed. Select the file again."
				} else {
					m.statusMessage = timelineReaderChanged
				}
				break
			}
			path := expandTilde(f.attachmentSaveInput.Value())
			if suggested, issue := checkAttachmentDestination(path, true); issue.attachmentSaveWarning != "" {
				if suggested != path {
					f.attachmentSaveInput.SetValue(suggested)
					f.attachmentSaveInput.CursorEnd()
				}
				f.attachmentSaveIssue = issue
				return nil
			}
			attempt := &attachmentSaveAttempt{ref: email.MessageRef(), file: &body.Attachments[f.selectedAttachment], input: f.attachmentSaveInput.Value(), cursor: f.attachmentSaveInput.Position()}
			f.pendingSave = attempt
			att := *attempt.file
			save := saveAttachmentCmd(m.backend, attempt.ref, &att, path, contacts)
			cmd = func() tea.Msg {
				result := save().(AttachmentSavedMsg)
				result.attempt = attempt
				return result
			}
		}
	case "esc":
	default:
		return f.editDestination(msg)
	}
	f.saveFile = nil
	f.saveRef = models.MessageRef{}
	f.attachmentSavePrompt = false
	f.attachmentSaveIssue = attachmentSaveIssue{}
	f.attachmentSaveInput.Blur()
	return cmd
}

func (f *readerAttachments) editDestination(msg tea.Msg) tea.Cmd {
	before := f.attachmentSaveInput.Value()
	// Bubbles edits one rune per key. A joined filename character needs a
	// single caret stop and a single delete, including the Ctrl aliases.
	if k, ok := msg.(tea.KeyPressMsg); ok {
		input := &f.attachmentSaveInput
		keys := input.KeyMap
		back := key.Matches(k, keys.CharacterBackward, keys.DeleteCharacterBackward)
		if back || key.Matches(k, keys.CharacterForward, keys.DeleteCharacterForward) {
			pos := input.Position()
			if back {
				pos--
			}
			start, end := previewGraphemeBounds(before, pos)
			if pos >= 0 && end-start > 1 {
				switch {
				case key.Matches(k, keys.CharacterBackward):
					input.SetCursor(start)
				case key.Matches(k, keys.CharacterForward):
					input.SetCursor(end)
				default:
					runes := []rune(before)
					input.SetValue(string(runes[:start]) + string(runes[end:]))
					input.SetCursor(start)
					f.attachmentSaveIssue = attachmentSaveIssue{}
				}
				return nil
			}
		}
	}
	var cmd tea.Cmd
	f.attachmentSaveInput, cmd = f.attachmentSaveInput.Update(msg)
	if f.attachmentSaveInput.Value() != before {
		f.attachmentSaveIssue = attachmentSaveIssue{}
	}
	return cmd
}

// Render the complete character under the virtual cursor. Styling its first
// rune alone breaks emoji joins and changes the width before wrapping.
func attachmentInputView(input textinput.Model) string {
	value := input.Value()
	start, end := previewGraphemeBounds(value, input.Position())
	if end-start <= 1 {
		return input.View()
	}
	runes := []rune(value)
	// Use a copy so the cursor keeps its style and blink state while the
	// real field, clipboard text and save destination stay literal.
	input.SetValue(" ")
	input.CursorStart()
	cursor := strings.Replace(input.View(), " ", string(runes[start:end]), 1)
	return string(runes[:start]) + cursor + string(runes[end:])
}

func (m *Model) contactsHasAttachments() bool {
	return m.contactPreviewEmail != nil && !m.contactPreviewLoading && m.contactPreviewBody != nil && len(m.contactPreviewBody.Attachments) != 0
}

func (m *Model) timelineHasAttachments() bool {
	return !m.timeline.bodyLoading && m.timelineBodyLoadedFor(m.timeline.selectedEmail) && len(m.timeline.body.Attachments) != 0
}

// Keep the toggle next to the file count. The focused folded row tracks
// bracket-key navigation even while the filenames are hidden.
func (m *Model) attachmentHeading(width, count int, full bool, f *readerAttachments) string {
	contacts := f == &m.contactFiles
	focused := full || contacts || m.focusedPanel == panelPreview
	shortLabel := countLabel(count, "file", "files")
	label := fmt.Sprintf("Attachments (%d)", count)
	toggle, move, save := m.attachmentToggleKey(), "[/]", "s"
	if contacts {
		toggle = m.commandHelpKey("contacts", CommandAttachmentsToggle)
		move = m.commandHelpKey("contacts", CommandAttachmentPrev) + "/" + m.commandHelpKey("contacts", CommandAttachmentNext)
		save = m.commandHelpKey("contacts", CommandAttachmentSave)
	}
	action := "hide"
	if m.attachmentsFolded() {
		action = "show"
		if focused && count > 1 {
			shortLabel = fmt.Sprintf("Files %d/%d", f.selectedAttachment+1, count)
		}
		label = shortLabel
	}

	var keys, compact string
	switch {
	case f.attachmentSavePrompt:
		label, toggle = shortLabel, ""
		keys, compact = "Enter save  Esc cancel", "Esc cancel"
	case !contacts && m.timelineIsReadOnlyDiagnostic():
		keys, compact = "read only", "read only"
		if focused && count > 1 {
			keys = "[/]  read only"
		}
	case !focused:
		keys, compact = m.readerFocusKey()+": read", m.readerFocusKey()+" read"
	case count > 1:
		keys, compact = move+" select  "+save+": save", move+" pick  "+save+" save"
	default:
		keys, compact = save+": save", save+" save"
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
		keys = strings.Replace(keys, move+" pick", move, 1)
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
	return m.readerAttachmentLines(width, full, &m.timeline.readerAttachments, m.timeline.body.Attachments)
}

func (m *Model) readerAttachmentLines(width int, full bool, f *readerAttachments, files []models.Attachment) []string {
	lines := []string{m.attachmentHeading(width, len(files), full, f)}
	if m.attachmentsFolded() && !f.attachmentSavePrompt {
		return lines
	}

	limit := 2
	if m.windowHeight >= 32 {
		limit = 4
	}
	if f.attachmentSavePrompt && (m.attachmentsFolded() || m.windowHeight < 24) {
		limit = 1
	}
	selected := clampInt(f.selectedAttachment, 0, len(files)-1)
	start := max(0, selected-limit+1)
	end := min(len(files), start+limit)
	for i := start; i < end; i++ {
		att := files[i]
		prefix := "  "
		style := m.theme.Chrome.HintBar.Style()
		if i == selected {
			prefix = mailCursorMark(m.theme) + " "
			style = m.theme.Focus.SelectionActive.Style()
			if !full && f != &m.contactFiles && m.focusedPanel != panelPreview {
				style = m.theme.Focus.SelectionInactive.Style()
			}
		}
		if len(files) > limit {
			prefix += fmt.Sprintf("%d/%d ", i+1, len(files))
		}
		name := strings.TrimSpace(mailSingleLine(att.Filename))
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
	if f.attachmentSavePrompt {
		style := m.theme.Severity.Info.Style()
		if warning := f.attachmentSaveWarning; warning != "" {
			if ansi.StringWidth(warning) > width && strings.Contains(warning, " already exists. Suggested: ") {
				warning = "File already exists. Suggested path:"
			}
			lines = append(lines, m.theme.Severity.Warning.Style().Render(truncateVisual(mailHeaderText(warning), width)))
			if f.component != "" {
				lines = append(lines, style.Render(truncateVisual(mailHeaderText(f.component), width)))
			}
		}
		const prompt = "Save to: "
		input := f.attachmentSaveInput
		input.Prompt = ""
		// Show ordinary destinations across two rows. For longer paths,
		// follow the cursor and indicate hidden text at either edge.
		input.SetWidth(0)
		input.SetCursor(input.Position())
		field := attachmentInputView(input)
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

const demoAttachmentSaveNotice = "Demo save simulated · no file written"

func (m *Model) timelineFullScreenFooter(width, total, visible int) string {
	switch m.topDialog() {
	case dialogUnsubscribe:
		return truncateVisual(" Esc: cancel  "+m.pendingUnsubscribeDesc, width)
	case dialogPrint:
		return truncateVisual(m.previewPrintHints(), width)
	case dialogHelp:
		return truncateVisual(m.shortcutHelpHintBarText(), width)
	}
	if m.mailMove != nil {
		return truncateVisual(m.mailMove.hints(), width)
	}
	back := m.commandHelpKey("timeline", CommandBrowseBack)
	if back == "Esc" {
		back = "esc"
	}
	if !m.timeline.attachmentSavePrompt {
		switch status := m.statusMessage; {
		case status == layoutSaveFailed, status == timelineReaderChanged, status == demoAttachmentSaveNotice,
			strings.HasPrefix(status, "Draft saved ·"), strings.HasPrefix(status, "Draft could not be saved:"),
			strings.HasPrefix(status, "Unsubscribe "):
			return truncateVisual(" "+back+": exit  "+status, width)
		}
	}
	exits := strings.Trim(m.commandHelpKey("timeline", CommandPreviewFullScreen)+"/"+back, "/")
	hints := " " + exits + ": exit full-screen"
	if m.timeline.attachmentSavePrompt {
		hints = " Enter: save  Esc: cancel"
		if m.timeline.detail != "" {
			return truncateVisual(hints+"  "+m.functionHelpHint()+"/details", width)
		}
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
