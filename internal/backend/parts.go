package backend

import (
	"context"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func (m *MultiBackend) ReadParts(ctx context.Context, ref models.MessageRef, parts []models.PartSelector) ([]models.Attachment, error) {
	slot, _, err := m.slotForRef(ref)
	if err != nil || ref.SourceID != slot.info.SourceID || ref.AccountID != slot.info.AccountID {
		return nil, models.ErrPartUnavailable
	}
	reader, ok := slot.backend.(models.PartReader)
	if !ok {
		return nil, models.ErrPartUnavailable
	}
	return reader.ReadParts(ctx, ref, parts)
}
func (b *LocalBackend) ReadParts(ctx context.Context, ref models.MessageRef, parts []models.PartSelector) ([]models.Attachment, error) {
	e, err := b.cache.ResolveUniqueRef(ref)
	if err != nil || !b.isValidID(e.Folder, e.MessageID) {
		return nil, models.ErrPartUnavailable
	}
	reader, ok := b.mailSource.(models.PartReader)
	if !ok {
		return nil, models.ErrPartUnavailable
	}
	out, err := reader.ReadParts(ctx, e.MessageRef(), parts)
	if err != nil || ctx.Err() != nil {
		return nil, models.ErrPartUnavailable
	}
	if _, err = b.cache.ResolveUniqueRef(e.MessageRef()); err != nil {
		return nil, models.ErrPartUnavailable
	}
	return out, nil
}
func (s *IMAPMailSource) ReadParts(ctx context.Context, ref models.MessageRef, parts []models.PartSelector) ([]models.Attachment, error) {
	c := s.client
	if c == nil {
		return nil, models.ErrPartUnavailable
	}
	return c.ReadParts(ctx, ref, parts)
}
