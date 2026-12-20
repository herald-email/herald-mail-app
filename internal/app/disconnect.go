package app

import (
	"context"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/oauth"
)

// Unpairing Calendar edits an account without removing the account itself.
// Compare source IDs after validation, including the OAuth completion path.
func removedCalendarSources(before, after *config.Config) []models.SourceID {
	if before == nil || after == nil {
		return nil
	}
	kept := map[string]bool{}
	for _, source := range after.NormalizedSources() {
		kept[source.ID] = true
	}
	var removed []models.SourceID
	for _, source := range before.NormalizedSources() {
		if source.Kind == "calendar" && !kept[source.ID] {
			removed = append(removed, models.SourceID(source.ID))
		}
	}
	return removed
}

func (m *Model) disconnectBlocked() bool {
	switch {
	case m.deletionsPending > 0 || m.deleting:
		m.statusMessage = "Finish pending mail changes before disconnecting."
	default:
		if _, remote := m.backend.(*backend.RemoteBackend); !remote {
			return false
		}
		m.statusMessage = "Stop the daemon with herald stop, then disconnect in a local session."
	}
	m.accountValidation = nil
	m.showSettings = true
	m.settingsPanel = m.newSettingsPanel("", m.statusMessage)
	return true
}

func (m *Model) clearDisconnectedState() {
	m.cancelUnsubscribe()
	m.cancelBackgroundWork()
	m.resetChatConversation()
	m.resetContactMemoryDossier()
	m.cancelContactPreview()
	m.contactFiles = newReaderAttachments()
	m.contactSearch, m.contactSearchMode = "", ""
	m.contactsList, m.contactsFiltered = nil, nil
	m.contactDetail, m.contactDetailEmails = nil, nil
	m.contactPreviewEmail, m.contactPreviewBody = nil, nil
	m.contactsIdx, m.contactDetailIdx, m.contactFocusPanel = 0, 0, 0
	m.contactPreviewLoading = false
	m.memories = memoryExploreState{}
	m.accountStatuses = nil
	m.accountSelectedFolders = nil
	m.clearCalendarData()
	m.invalidateSettingsBackdrop()
}

type googleCleanupMsg struct{ err error }

func (m *Model) retryGoogleCleanup(afterSave bool) tea.Cmd {
	if m.demoMode || m.configPath == "" || m.cfg == nil || (!afterSave && len(m.cfg.PendingGoogleCleanup) == 0) {
		return nil
	}
	if _, remote := m.backend.(*backend.RemoteBackend); remote {
		return nil
	}
	path := m.configPath
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return googleCleanupMsg{config.RetryGoogleDisconnect(ctx, path, oauth.RevokeGoogleToken)}
	}
}
