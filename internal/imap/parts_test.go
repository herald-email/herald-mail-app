package imap

import (
	"bytes"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestPartSelectionLimits(t *testing.T) {
	meta := []models.Attachment{{Filename: "same", PartPath: "2"}, {Filename: "same", PartPath: "3"}}
	for _, s := range []models.PartSelector{{Filename: "same"}, {ID: "4"}, {ID: "3", Filename: "different"}} {
		if _, err := selectParts(meta, []models.PartSelector{s}); err == nil {
			t.Fatal("accepted ambiguous part")
		}
	}
	if idx, err := selectParts(meta, []models.PartSelector{{ID: "3"}}); err != nil || len(idx) != 1 || idx[0] != 1 {
		t.Fatal(idx, err)
	}
	for _, limit := range []int{models.MaxPartWire, models.MaxPartBytes, models.MaxImageBytes, models.MaxOperationBytes} {
		buf := make([]byte, limit+1)
		for _, delta := range []int{-1, 0, 1} {
			got, err := models.ReadBounded(bytes.NewReader(buf[:limit+delta]), limit)
			if (err != nil) != (delta > 0) || err == nil && len(got) != limit+delta || err != nil && got != nil {
				t.Fatal(limit, delta, err)
			}
		}
	}
}
