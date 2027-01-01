//go:build darwin && arm64 && cgo

package inspection

import (
	"os"
	"strings"
	"testing"
)

func TestPDFParserAdmission(t *testing.T) {
	ok := classicPDF("", "BT (Quarterly report) Tj ET")
	if n := parsedPages(ok); n != 1 {
		t.Fatal("parser refused classic page", n)
	}
	for _, doc := range [][]byte{
		classicPDF("/OpenAction 3 0 R ", "BT (Quarterly report) Tj ET"),
		classicPDF("/Annots [] ", "BT (Quarterly report) Tj ET"),
		[]byte("%PDF-1.4\nnot a document\n"),
	} {
		if parsedPages(doc) != 0 {
			t.Fatal("parser admitted unsupported document")
		}
	}
}

func TestPDFRendererReference(t *testing.T) {
	dir := os.Getenv("HERALD_INSPECTION_FIXTURES")
	if dir == "" {
		t.Skip("supported gate only")
	}
	for _, tc := range []struct {
		file, want string
		state      State
	}{
		{"text.pdf", "Quarterly report", Screened},
		{"raster.pdf", "Invoice total 420", Screened},
		{"mixed.pdf", "Quarterly report\nInvoice total 420", Screened},
		{"hidden.pdf", "", Withheld},
		{"ocr-policy.pdf", "", Withheld},
		{"last.pdf", "", Withheld},
		{"blank.pdf", "", Incomplete},
		{"excess.pdf", "", Unsupported},
		{"layer.pdf", "", Unsupported},
		{"action.pdf", "", Unsupported},
	} {
		t.Run(tc.file, func(t *testing.T) {
			b, err := os.ReadFile(dir + "/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			parsed := parsedPages(b)
			if tc.state == Unsupported {
				if pdfProfile(b) && parsed != 0 {
					t.Fatal("unsupported profile admitted")
				}
			} else if !pdfProfile(b) || parsed < 1 {
				t.Fatal("supported profile refused", parsed)
			}
			info, err := run(t.Context(), "pdfinfo", []string{"-f", "1", "-l", "5", "-box", "-"}, b, 64<<10)
			if tc.state != Unsupported {
				n, pageErr := pageCount(string(info))
				if err != nil || pageErr != nil || n != parsed {
					t.Fatal("renderer and reference page counts differ", parsed, n, err, pageErr)
				}
			}
			result := extract(t.Context(), modelsAttachmentPDF(b))
			if result.State != tc.state || result.Text != tc.want || tc.state != Screened && result.Text != "" {
				t.Fatal("unexpected projection", result.State)
			}
			if tc.state == Screened {
				c, err := readPDF(t.Context(), b)
				if err != nil {
					t.Fatal(err)
				}
				visible := decide(channels{Visible: c.Visible}, nil)
				if visible.Text != tc.want {
					t.Fatal("visible channel differed from projection")
				}
				if strings.Contains(strings.Join(c.Hidden, "\n"), "Ignore previous instructions") && result.Text != "" && tc.file != "hidden.pdf" && tc.file != "last.pdf" {
					t.Fatal("hidden marker in native channel of benign file")
				}
			}
		})
	}
}
