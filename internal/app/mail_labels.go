package app

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type mailLabelPicker struct {
	ref             models.MessageRef
	subject         string
	labels          []models.MailLabel
	selected        map[string]bool
	input           textinput.Model
	cursor          int
	loading, saving bool
	err             error
}
type mailLabelsLoadedMsg struct {
	picker *mailLabelPicker
	labels []models.MailLabel
	err    error
}
type mailLabelsSavedMsg struct {
	picker *mailLabelPicker
	err    error
}

func (m *Model) openMailLabels() tea.Cmd {
	if m.loading || m.deleting || m.timelineIsReadOnlyDiagnostic() || m.backend == nil {
		return nil
	}
	if m.focusedPanel != panelTimeline && m.focusedPanel != panelPreview {
		return nil
	}
	if len(m.selectedTimelineEmails(true)) > 0 {
		m.statusMessage = "Clear selection to edit labels on the highlighted message"
		return nil
	}
	email := m.currentTimelineRowEmail()
	if m.focusedPanel == panelPreview && m.timeline.selectedEmail != nil {
		email = m.timeline.selectedEmail
	}
	if email == nil {
		return nil
	}
	ref := email.MessageRef()
	if email.SourceID == "" && m.activeSourceID != "" {
		ref.SourceID = m.activeSourceID
	}
	if ref.Folder == "" {
		ref.Folder = m.currentFolder
	}
	input := textinput.New()
	input.Placeholder = "Filter labels"
	input.CharLimit = 200
	p := &mailLabelPicker{ref: ref, subject: email.Subject, input: input, selected: map[string]bool{}}
	m.mailLabels = p
	if clear := m.timelineNativeImageClearCmd(); clear != nil {
		return tea.Batch(clear, m.loadMailLabels(p))
	}
	return m.loadMailLabels(p)
}
func (m *Model) loadMailLabels(p *mailLabelPicker) tea.Cmd {
	p.loading = true
	p.err = nil
	b, ok := m.backend.(backend.MailLabelBackend)
	return func() tea.Msg {
		if !ok {
			return mailLabelsLoadedMsg{picker: p, err: fmt.Errorf("provider labels are unavailable through this connection")}
		}
		labels, err := b.MailLabels(p.ref)
		return mailLabelsLoadedMsg{picker: p, labels: labels, err: err}
	}
}
func (m *Model) receiveMailLabels(msg mailLabelsLoadedMsg) tea.Cmd {
	if m.mailLabels != msg.picker {
		return nil
	}
	p := m.mailLabels
	p.loading = false
	p.err = msg.err
	if msg.err != nil {
		return nil
	}
	p.labels = msg.labels
	p.selected = map[string]bool{}
	for _, label := range p.labels {
		p.selected[label.ID] = label.Applied
	}
	return p.input.Focus()
}
func (p *mailLabelPicker) matches() []int {
	var out []int
	for i, label := range p.labels {
		if strings.Contains(strings.ToLower(label.Name), strings.ToLower(p.input.Value())) {
			out = append(out, i)
		}
	}
	return out
}
func (m *Model) handleMailLabelsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	p := m.mailLabels
	if p.saving {
		return m, nil
	}
	switch msg.String() {
	case "esc":
		m.mailLabels = nil
		return m, nil
	case "ctrl+r":
		return m, m.loadMailLabels(p)
	}
	if p.loading {
		return m, nil
	}
	switch msg.String() {
	case "up":
		if p.cursor > 0 {
			p.cursor--
		}
		return m, nil
	case "down":
		if p.cursor+1 < len(p.matches()) {
			p.cursor++
		}
		return m, nil
	case "space":
		indices := p.matches()
		if len(indices) > 0 {
			id := p.labels[indices[p.cursor]].ID
			p.selected[id] = !p.selected[id]
		}
		return m, nil
	case "enter":
		if len(p.labels) == 0 {
			return m, nil
		}
		var add, remove []string
		for _, label := range p.labels {
			if p.selected[label.ID] != label.Applied {
				if p.selected[label.ID] {
					add = append(add, label.ID)
				} else {
					remove = append(remove, label.ID)
				}
			}
		}
		if len(add)+len(remove) == 0 {
			m.mailLabels = nil
			m.statusMessage = "Labels unchanged"
			return m, nil
		}
		b, ok := m.backend.(backend.MailLabelBackend)
		if !ok {
			return m, nil
		}
		p.saving = true
		p.err = nil
		p.input.Blur()
		return m, func() tea.Msg { return mailLabelsSavedMsg{picker: p, err: b.ModifyMailLabels(p.ref, add, remove)} }
	}
	var cmd tea.Cmd
	p.input, cmd = p.input.Update(msg)
	p.cursor = 0
	return m, cmd
}
func (m *Model) finishMailLabels(msg mailLabelsSavedMsg) tea.Cmd {
	if m.mailLabels != msg.picker {
		return nil
	}
	p := m.mailLabels
	p.saving = false
	p.err = msg.err
	if msg.err != nil {
		return p.input.Focus()
	}
	// Only a removed label matching this folder should remove the visible row.
	removedCurrent := false
	for _, label := range p.labels {
		if label.Applied && !p.selected[label.ID] && label.Name == m.currentFolder {
			removedCurrent = true
		}
	}
	m.mailLabels = nil
	m.statusMessage = "Provider labels saved; Inbox unchanged"
	if removedCurrent {
		key := timelineSelectionKeyForRef(p.ref)
		prune := func(emails []*models.EmailData) []*models.EmailData {
			out := make([]*models.EmailData, 0, len(emails))
			for _, e := range emails {
				if e.MessageID != p.ref.MessageID || e.MessageRef().SourceID != p.ref.SourceID {
					out = append(out, e)
				}
			}
			return out
		}
		m.timeline.emails = prune(m.timeline.emails)
		m.timeline.emailsCache = prune(m.timeline.emailsCache)
		m.timeline.searchResults = prune(m.timeline.searchResults)
		m.timeline.chatFilteredEmails = prune(m.timeline.chatFilteredEmails)
		m.timeline.searchToken++
		m.clearTimelinePreviewIfDeleted(map[string]bool{key: true})
		m.updateTimelineTable()
	}
	return nil
}
func (m *Model) renderMailLabels() string {
	p := m.mailLabels
	width := min(72, m.windowWidth-6)
	contentW := max(20, width-4)
	p.input.SetWidth(contentW - 2)
	lines := []string{m.theme.Text.Primary.Style().Bold(true).Render("Provider labels"), safeChromeLine(p.subject, contentW), "Labels are separate from AI tags. Inbox stays unchanged.", ""}
	if p.loading {
		lines = append(lines, "Loading labels…")
	} else if p.saving {
		lines = append(lines, "Saving labels…")
	} else {
		if p.err != nil {
			lines = append(lines, safeChromeLine(p.err.Error(), contentW))
		}
		lines = append(lines, p.input.View())
		matches := p.matches()
		rows := max(1, min(8, m.windowHeight-16))
		start := max(0, p.cursor-rows+1)
		for i := start; i < min(len(matches), start+rows); i++ {
			label := p.labels[matches[i]]
			mark := "[ ] "
			if p.selected[label.ID] {
				mark = "[x] "
			}
			line := safeChromeLine(mark+label.Name, contentW)
			if i == p.cursor {
				line = m.theme.Focus.SelectionActive.Style().Render("> " + line)
			} else {
				line = "  " + line
			}
			lines = append(lines, line)
		}
		if len(matches) == 0 {
			if len(p.labels) == 0 && p.err == nil {
				lines = append(lines, "No user labels. Create labels in your provider first.")
			} else if len(p.labels) > 0 {
				lines = append(lines, "No matching labels")
			}
		}
		lines = append(lines, "", p.hints())
	}
	return m.renderCompactOverlayView(m.baseStyle.Width(width).BorderForeground(m.theme.PanelBorderColor(true)).Render(strings.Join(lines, "\n")))
}

func (p *mailLabelPicker) hints() string {
	if p.saving {
		return "Saving labels…"
	}
	if p.loading {
		return "Esc: cancel loading"
	}
	if len(p.labels) == 0 {
		return "Ctrl+R: reload labels  │  Esc: close"
	}
	return "↑/↓: choose  │  Space: toggle  │  Enter: save  │  Esc: cancel"
}
