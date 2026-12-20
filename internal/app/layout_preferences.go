package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
)

const layoutSaveFailed = "Layout not saved. Applies to this session only."

type LayoutSavedMsg struct {
	Preferences config.LayoutPreferences
}

func (m *Model) compactLayout(height int) bool {
	switch m.layoutPrefs.Mode {
	case "compact":
		return true
	case "comfortable":
		return false
	default:
		return height > 0 && height <= 24
	}
}

func (m *Model) attachmentsFolded() bool {
	switch m.layoutPrefs.Attachments {
	case "folded":
		return true
	case "expanded":
		return false
	default:
		return m.compactLayout(m.windowHeight)
	}
}

func (m *Model) attachmentToggleKey() string {
	return m.commandHelpKey("timeline", CommandAttachmentsToggle)
}

// Explicit commands pin the requested state across sizes. Only Settings can
// restore Auto. Resizing is a read-only operation, even with an open reader.
func (m *Model) toggleLayout() tea.Cmd {
	p := m.layoutPrefs
	if m.compactLayout(m.windowHeight) {
		p.Mode = "comfortable"
	} else {
		p.Mode = "compact"
	}
	return m.applyLayoutPreferences(p, "Layout changed to "+p.Mode+".")
}

func (m *Model) toggleAttachments() tea.Cmd {
	if !m.timelineHasAttachments() || (!m.timeline.fullScreen && m.focusedPanel != panelTimeline && m.focusedPanel != panelPreview) || m.timeline.quickReplyOpen {
		return nil
	}
	return m.toggleAttachmentLayout()
}

func (m *Model) toggleAttachmentLayout() tea.Cmd {
	p := m.layoutPrefs
	if m.attachmentsFolded() {
		p.Attachments = "expanded"
	} else {
		p.Attachments = "folded"
	}
	return m.applyLayoutPreferences(p, "Attachments "+p.Attachments+".")
}

func (m *Model) applyLayoutPreferences(p config.LayoutPreferences, feedback string) tea.Cmd {
	clear := m.timelineNativeImageClearCmd()
	m.layoutPrefs = p
	m.statusMessage = feedback
	if m.configPath == "" && m.demoMode {
		m.statusMessage = feedback + " This demo session only."
	} else if err := p.Save(m.configPath); err != nil {
		m.statusMessage = layoutSaveFailed
	}
	m.invalidateSettingsBackdrop()
	m.reflowCurrentLayout()
	return clear
}
