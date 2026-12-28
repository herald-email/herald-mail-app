package models

import (
	"context"
	"errors"
	"io"
	"strings"
)

const (
	MaxPartWire       = 16 << 20
	MaxPartBytes      = 10 << 20
	MaxImageBytes     = 5 << 20
	MaxParts          = 4
	MaxOperationBytes = 20 << 20
)

var ErrPartUnavailable = errors.New("bounded MIME part unavailable")

type PartReader interface {
	// Empty selectors request metadata only.
	ReadParts(context.Context, MessageRef, []PartSelector) ([]Attachment, error)
}
type PartSelector struct{ ID, Filename string }

func (s PartSelector) Matches(a Attachment) bool {
	return (s.ID != "" || s.Filename != "") && (s.ID == "" || s.ID == a.PartPath) && (s.Filename == "" || s.Filename == a.Filename)
}
func PartLimit(media string) int {
	if strings.HasPrefix(strings.ToLower(media), "image/") {
		return MaxImageBytes
	}
	return MaxPartBytes
}
func ReadBounded(r io.Reader, limit int) ([]byte, error) {
	if limit < 0 {
		return nil, ErrPartUnavailable
	}
	b, err := io.ReadAll(io.LimitReader(r, int64(limit)+1))
	if err != nil || len(b) > limit {
		return nil, ErrPartUnavailable
	}
	return b, nil
}

type PartResponse struct {
	Ref   MessageRef
	Parts []Attachment
}
