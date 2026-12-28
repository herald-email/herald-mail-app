package inspection

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
)

// Only classic, single-revision files with direct, unescaped dictionaries.
// Reject object streams, actions, optional layers, file references and forms
// before invoking any document parser. Poppler runs without file/network access.
var excludedPDF = regexp.MustCompile(`/(?:[[:alnum:]]*#[[:xdigit:]]{2}|ObjStm|XRef|Prev|Encrypt|AcroForm|JavaScript|JS|AA|OpenAction|Action|A\b|Launch|URI|GoTo|FileSpec|Filespec|Embedded|EF\b|F\b|RichMedia|Sound|Movie|SubmitForm|ImportData|XFA|Annots|OCProperties|OCG|OCMD|UserUnit|PageMode|Collection|3D|JBIG2Decode|JPXDecode)`)

func pdfProfile(b []byte) bool {
	_, tail, ok := bytes.Cut(b, []byte("startxref"))
	if !ok {
		return false
	}
	off, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(string(tail)), "%%EOF")))
	return err == nil && off > 0 && off < len(b) && bytes.HasPrefix(b[off:], []byte("xref")) && bytes.HasPrefix(b, []byte("%PDF-1.")) && bytes.HasSuffix(bytes.TrimSpace(b), []byte("%%EOF")) && bytes.Count(b, []byte("startxref")) == 1 && bytes.Count(b, []byte("%%EOF")) == 1 && !excludedPDF.Match(b)
}

func pageCount(info string) (int, error) {
	n, dimensions, rotations := 0, 0, 0
	checks := map[string]string{"Encrypted": "no", "Form": "none", "JavaScript": "no"}
	for _, line := range strings.Split(info, "\n") {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		val = strings.TrimSpace(val)
		if want, ok := checks[key]; ok {
			if val != want {
				return 0, errUnsupported
			}
			delete(checks, key)
		}
		if key == "Pages" {
			n, _ = strconv.Atoi(val)
			if n < 1 || n > 5 {
				return 0, errUnsupported
			}
		}
		if strings.HasPrefix(key, "Page ") && strings.HasSuffix(key, " size") {
			var w, h float64
			if _, err := fmt.Sscanf(val, "%f x %f pts", &w, &h); err != nil || !(w > 0 && h > 0 && w <= 4096 && h <= 4096 && math.Ceil(2*w)*math.Ceil(2*h) <= 4000000) {
				return 0, errUnsupported
			}
			dimensions++
		}
		if strings.HasPrefix(key, "Page ") && strings.HasSuffix(key, " rot") {
			if val != "0" {
				return 0, errUnsupported
			}
			rotations++
		}
	}
	if n == 0 || dimensions != n || rotations != n || len(checks) > 0 {
		return 0, errIncomplete
	}
	return n, nil
}

func readPDF(ctx context.Context, b []byte) (channels, error) {
	if !pdfProfile(b) {
		return channels{}, errUnsupported
	}
	count, err := run(ctx, "worker", []string{workerArg, "application/pdf"}, b, 8)
	if err != nil {
		return channels{}, err
	}
	info, err := run(ctx, "pdfinfo", []string{"-f", "1", "-l", "5", "-box", "-"}, b, 64<<10)
	if err != nil {
		return channels{}, err
	}
	n, err := pageCount(string(info))
	if err != nil {
		return channels{}, err
	}
	if string(count) != strconv.Itoa(n) {
		return channels{}, errIncomplete
	}
	var c channels
	remaining := aipolicy.MaxRetrievedBytes
	for i := 1; i <= n; i++ {
		page, cancel := context.WithTimeout(ctx, 4*time.Second)
		native, visible, err := pdfPage(page, b, strconv.Itoa(i), remaining)
		cancel()
		if err != nil {
			return channels{}, err
		}
		remaining -= len(native) + len(visible)
		if remaining < 0 {
			return channels{}, errIncomplete
		}
		c.Hidden = append(c.Hidden, native)
		c.Visible = append(c.Visible, visible)
	}
	return c, nil
}

func pdfPage(ctx context.Context, b []byte, p string, remaining int) (string, string, error) {
	native, err := run(ctx, "pdftotext", []string{"-f", p, "-l", p, "-raw", "-nopgbrk", "-enc", "UTF-8", "-", "-"}, b, remaining)
	if err != nil {
		return "", "", err
	}
	raster, err := run(ctx, "pdftoppm", []string{"-f", p, "-l", p, "-singlefile", "-png", "-r", "144", "-"}, b, 18<<20)
	if err != nil {
		return "", "", err
	}
	if len(raster) < 24 || !bytes.HasPrefix(raster, []byte("\x89PNG\r\n\x1a\n")) {
		return "", "", errIncomplete
	}
	w, h := binary.BigEndian.Uint32(raster[16:]), binary.BigEndian.Uint32(raster[20:])
	if w == 0 || h == 0 || uint64(w)*uint64(h) > 4000000 {
		return "", "", errIncomplete
	}
	text, err := ocr(ctx, raster)
	return strings.TrimSpace(string(native)), text, err
}
