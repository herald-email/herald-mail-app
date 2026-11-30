package app

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"strings"
	"time"
)

func (m *Model) transientStatusContext() string {
	selected := ""
	if m.timeline.selectedEmail != nil {
		selected = timelineSelectionKeyForRef(m.timeline.selectedEmail.MessageRef())
	}
	return fmt.Sprintf("%d:%s:%s:%s", m.activeTab, m.activeSourceID, m.currentFolder, selected)
}

func (m *Model) expireTransientStatus(now time.Time) {
	if !m.statusExpiresAt.IsZero() && !now.Before(m.statusExpiresAt) && m.statusMessage == m.statusObserved {
		m.statusMessage = ""
		m.statusObserved = ""
		m.statusExpiresAt = time.Time{}
	}
}

func (m *Model) observeTransientStatus(previous, context string, now time.Time) {
	if m.statusMessage == previous && context != m.transientStatusContext() {
		m.statusMessage = ""
	}
	if m.statusMessage == m.statusObserved {
		return
	}
	m.statusObserved = m.statusMessage
	m.statusExpiresAt = time.Time{}
	if m.statusMessage == "" || strings.HasSuffix(m.statusMessage, "...") {
		return
	}
	lifetime := 8 * time.Second
	lower := strings.ToLower(m.statusMessage)
	if strings.Contains(lower, "error") || strings.Contains(lower, "failed") || strings.Contains(lower, "could not") {
		lifetime = 30 * time.Second
	}
	m.statusExpiresAt = now.Add(lifetime)
}

// A lightweight heartbeat also expires feedback while offline or in diagnostic
// folders, where provider polling may not be running.
type transientStatusTickMsg struct{}

func transientStatusTick() tea.Cmd {
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return transientStatusTickMsg{} })
}
