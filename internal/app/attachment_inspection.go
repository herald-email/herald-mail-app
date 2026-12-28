package app

import (
	"context"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/inspection"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type attachmentInspection struct {
	cancel       context.CancelFunc
	ref          models.MessageRef
	body         *models.EmailBody
	token, index int
	source       models.SourceID
	account      models.AccountID
	text         string
}
type inspectionDone struct {
	request *attachmentInspection
	result  inspection.Result
}

func (x *attachmentInspection) current(m *Model) bool {
	t := &m.timeline
	return m.activeTab == tabTimeline && m.activeSourceID == x.source && m.activeAccountID == x.account && t.selectedEmail != nil && t.selectedEmail.MessageRef() == x.ref && t.body == x.body && t.previewReadToken == x.token && t.selectedAttachment == x.index
}
func (m *Model) cancelInspection() {
	if x := m.inspection; x != nil {
		x.cancel()
		m.inspection = nil
		m.clearTimelinePreviewDocumentCache()
	}
}
func (m *Model) inspectAttachment() tea.Cmd {
	if m.inspection != nil {
		m.cancelInspection()
		m.statusMessage = "Local inspection closed"
		return nil
	}
	t := &m.timeline
	reader, ok := m.backend.(models.PartReader)
	if !ok || t.selectedEmail == nil || !m.timelineBodyLoadedFor(t.selectedEmail) || t.body == nil || t.selectedAttachment < 0 || t.selectedAttachment >= len(t.body.Attachments) {
		m.statusMessage = "Local text extraction unavailable. Select a supported attachment."
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	x := &attachmentInspection{cancel: cancel, ref: t.selectedEmail.MessageRef(), token: t.previewReadToken, body: t.body, index: t.selectedAttachment, source: m.activeSourceID, account: m.activeAccountID}
	m.inspection = x
	a := t.body.Attachments[x.index]
	sel := models.PartSelector{ID: a.PartPath, Filename: a.Filename}
	m.statusMessage = "Inspecting selected attachment locally…"
	return func() tea.Msg {
		result := inspection.Inspect(ctx, func(ctx context.Context) (models.Attachment, error) {
			parts, err := reader.ReadParts(ctx, x.ref, []models.PartSelector{sel})
			if err != nil || len(parts) != 1 || !sel.Matches(parts[0]) {
				return models.Attachment{}, models.ErrPartUnavailable
			}
			return parts[0], nil
		}, func() bool { return ctx.Err() == nil })
		return inspectionDone{x, result}
	}
}
func (m *Model) showInspection(msg inspectionDone) {
	if msg.result.State != inspection.Screened {
		m.cancelInspection()
		m.statusMessage = "Local text extraction " + string(msg.result.State) + ". No text returned."
		return
	}
	m.inspection.text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, msg.result.Text)
	m.clearTimelinePreviewDocumentCache()
	m.timeline.bodyScrollOffset = 0
	m.statusMessage = "Untrusted local text · " + m.commandHelpKey("timeline", CommandAttachmentInspect) + " to hide"
}
