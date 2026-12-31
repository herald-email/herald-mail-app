//go:build !darwin || !arm64 || !cgo

package inspection

import (
	"context"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestUnavailableWorkers(t *testing.T) {
	for _, media := range []string{"image/jpeg", "image/png", "application/pdf", DOCX} {
		r := Inspect(t.Context(), func(context.Context) (models.Attachment, error) {
			return models.Attachment{MIMEType: media, Data: []byte("private-original-bytes")}, nil
		}, func() bool { return true })
		if r.State != Unavailable || r.Text != "" {
			t.Fatal(media, r.State)
		}
	}
}
