package app

import (
	"context"
	"os"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type gateBackend struct {
	stubBackend
	part  models.Attachment
	reads int
}

func (b *gateBackend) ReadParts(ctx context.Context, ref models.MessageRef, s []models.PartSelector) ([]models.Attachment, error) {
	b.reads++
	if ref.MessageID != "gate" || len(s) != 1 || s[0].ID != "2" {
		return nil, models.ErrPartUnavailable
	}
	return []models.Attachment{b.part}, nil
}

func TestF10Projection(t *testing.T) {
	dir := os.Getenv("HERALD_INSPECTION_FIXTURES")
	if dir == "" {
		t.Skip("supported gate only")
	}
	raw, err := os.ReadFile(dir + "/image.jpg")
	if err != nil {
		t.Fatal(err)
	}
	p := &previewVisionProbe{}
	m := makeReclassifyModel(p)
	m.keyboard = NewKeyboardResolver(nil)
	b := &gateBackend{part: models.Attachment{Filename: "photo.jpg", PartPath: "2", MIMEType: "image/jpeg", Data: raw}}
	m.backend = b
	m.activeTab = tabTimeline
	m.timeline.selectedEmail = &models.EmailData{MessageID: "gate", IsRead: true}
	m.timeline.bodyMessageID = "gate"
	m.timeline.body = &models.EmailBody{TextPlain: "original", Attachments: []models.Attachment{b.part}}
	m.timeline.selectedAttachment = 0
	key := tea.KeyPressMsg{Code: tea.KeyF10}
	_, cmd, ok := m.handleTimelineKey(key)
	if !ok || cmd == nil {
		t.Fatal("F10 did not start inspection")
	}
	m.Update(cmd())
	if m.inspection == nil || m.inspection.text != "Invoice total 420" || p.calls != 0 || b.reads != 1 || m.timeline.body.TextPlain != "original" {
		t.Fatal("incorrect F10 projection")
	}
	m.handleTimelineKey(key)
	if m.inspection != nil {
		t.Fatal("F10 did not dismiss")
	}
}
