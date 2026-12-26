package backend

import (
	"context"
	"fmt"
	"github.com/herald-email/herald-mail-app/internal/models"
	"sort"
)

// MailLabelBackend is optional; operations never imply a folder move.
type MailLabelBackend interface {
	MailLabels(models.MessageRef) ([]models.MailLabel, error)
	ModifyMailLabels(models.MessageRef, []string, []string) error
}

func (b *LocalBackend) MailLabels(ref models.MessageRef) ([]models.MailLabel, error) {
	if source, ok := b.mailSource.(MailLabelBackend); ok {
		return source.MailLabels(ref)
	}
	return nil, fmt.Errorf("provider labels are unavailable for this account")
}
func (b *LocalBackend) ModifyMailLabels(ref models.MessageRef, add, remove []string) error {
	if source, ok := b.mailSource.(MailLabelBackend); ok {
		return source.ModifyMailLabels(ref, add, remove)
	}
	return fmt.Errorf("provider labels are unavailable for this account")
}
func (m *MultiBackend) MailLabels(ref models.MessageRef) ([]models.MailLabel, error) {
	if ref.SourceID == "" && m.HasMultipleAccounts() {
		return nil, fmt.Errorf("choose a message with an explicit account to edit labels")
	}
	slot, ref, err := m.slotForRef(ref)
	if err != nil {
		return nil, err
	}
	if b, ok := slot.backend.(MailLabelBackend); ok {
		return b.MailLabels(resolveMessageRefForSlot(slot, ref))
	}
	return nil, fmt.Errorf("provider labels are unavailable for this account")
}
func (m *MultiBackend) ModifyMailLabels(ref models.MessageRef, add, remove []string) error {
	if ref.SourceID == "" && m.HasMultipleAccounts() {
		return fmt.Errorf("choose a message with an explicit account to edit labels")
	}
	slot, ref, err := m.slotForRef(ref)
	if err != nil {
		return err
	}
	if b, ok := slot.backend.(MailLabelBackend); ok {
		return b.ModifyMailLabels(resolveMessageRefForSlot(slot, ref), add, remove)
	}
	return fmt.Errorf("provider labels are unavailable for this account")
}

func (s *GmailAPIMailSource) labelMessageID(ref models.MessageRef) (string, error) {
	if (ref.SourceID != "" && ref.SourceID != s.id) || (ref.AccountID != "" && ref.AccountID != s.accountID) {
		return "", fmt.Errorf("label request belongs to another account")
	}
	if id := gmailIDFromLocalID(ref.LocalID); id != "" {
		return id, nil
	}
	return s.gmailIDForMessageID(ref.MessageID, ref.Folder)
}
func (s *GmailAPIMailSource) currentUserLabels() (map[string]gmailAPILabel, error) {
	s.labelsMu.Lock()
	s.labels = nil
	s.labelsMu.Unlock()
	return s.loadLabels(context.Background())
}
func (s *GmailAPIMailSource) MailLabels(ref models.MessageRef) ([]models.MailLabel, error) {
	id, err := s.labelMessageID(ref)
	if err != nil {
		return nil, err
	}
	labels, err := s.currentUserLabels()
	if err != nil {
		return nil, err
	}
	msg, err := s.fetchMessageMetadata(context.Background(), id)
	if err != nil {
		return nil, err
	}
	out := []models.MailLabel{}
	for _, label := range labels {
		if label.Type == "user" {
			out = append(out, models.MailLabel{ID: label.ID, Name: label.Name, Applied: containsLabel(msg.LabelIDs, label.ID)})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
func (s *GmailAPIMailSource) ModifyMailLabels(ref models.MessageRef, add, remove []string) error {
	id, err := s.labelMessageID(ref)
	if err != nil {
		return err
	}
	if len(add)+len(remove) == 0 {
		return nil
	}
	if len(add) > 100 || len(remove) > 100 {
		return fmt.Errorf("change at most 100 labels at a time")
	}
	labels, err := s.currentUserLabels()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, group := range [][]string{add, remove} {
		for _, id := range group {
			if label, ok := labels[id]; !ok || label.Type != "user" {
				return fmt.Errorf("label is unavailable or is a system label; reopen Labels")
			}
			if seen[id] {
				return fmt.Errorf("duplicate or conflicting label change")
			}
			seen[id] = true
		}
	}
	return s.modifyLabels(context.Background(), id, add, remove)
}

func (d *DemoBackend) MailLabels(ref models.MessageRef) ([]models.MailLabel, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	found := false
	for _, email := range d.emails {
		if email.MessageID == ref.MessageID && !d.deletedIDs[email.MessageID] {
			found = true
			break
		}
	}
	if !found {
		return nil, fmt.Errorf("message no longer available")
	}
	out := []models.MailLabel{{ID: "demo-later", Name: "Later"}, {ID: "demo-projects", Name: "Projects"}, {ID: "demo-review", Name: "Review"}}
	for i := range out {
		out[i].Applied = d.mailLabels[ref.MessageID][out[i].ID]
	}
	return out, nil
}
func (d *DemoBackend) ModifyMailLabels(ref models.MessageRef, add, remove []string) error {
	if _, err := d.MailLabels(ref); err != nil {
		return err
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, group := range [][]string{add, remove} {
		for _, id := range group {
			if id != "demo-later" && id != "demo-projects" && id != "demo-review" {
				return fmt.Errorf("unknown demo label")
			}
		}
	}
	if d.mailLabels == nil {
		d.mailLabels = map[string]map[string]bool{}
	}
	if d.mailLabels[ref.MessageID] == nil {
		d.mailLabels[ref.MessageID] = map[string]bool{}
	}
	for _, id := range add {
		d.mailLabels[ref.MessageID][id] = true
	}
	for _, id := range remove {
		delete(d.mailLabels[ref.MessageID], id)
	}
	return nil
}
