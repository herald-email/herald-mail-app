package inspection

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	"image/draw"
	_ "image/jpeg"
	"image/png"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/models"
)

const workerArg = "--herald-private-inspection-worker"
const maxRasterBytes = 68 << 20

// Re-exec avoids a second installation artifact. This mode only transforms
// bounded stdin to stdout, before any application configuration is loaded.
func init() {
	if len(os.Args) != 3 || os.Args[1] != workerArg {
		return
	}
	b, err := models.ReadBounded(os.Stdin, models.MaxPartBytes)
	if err != nil {
		os.Exit(1)
	}
	switch os.Args[2] {
	case "application/pdf":
		n := parsedPages(b)
		if n == 0 {
			err = errUnsupported
		} else {
			_, err = fmt.Fprint(os.Stdout, n)
		}
	case DOCX:
		var c channels
		c, err = parseWord(b)
		if err == nil {
			err = json.NewEncoder(os.Stdout).Encode(c)
		}
	case "image/png", "image/jpeg":
		var img image.Image
		img, err = decodeRaster(os.Args[2], b)
		if err == nil {
			err = png.Encode(os.Stdout, img)
		}
	default:
		err = errUnsupported
	}
	if err == errUnsupported {
		os.Exit(42)
	}
	if err != nil {
		os.Exit(1)
	}
	os.Exit(0)
}

func decodeRaster(media string, b []byte) (image.Image, error) {
	cfg, format, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || media != "image/"+format || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return nil, errUnsupported
	}
	switch format {
	case "png":
		for pos := 8; ; {
			if len(b)-pos < 12 {
				return nil, errIncomplete
			}
			n := int(binary.BigEndian.Uint32(b[pos:]))
			tag := string(b[pos+4 : pos+8])
			if n > len(b)-pos-12 {
				return nil, errIncomplete
			}
			pos += 12 + n
			if tag == "acTL" || tag == "fcTL" || tag == "fdAT" || tag == "eXIf" {
				return nil, errUnsupported
			}
			if tag == "IEND" {
				if pos != len(b) {
					return nil, errUnsupported
				}
				break
			}
		}
	case "jpeg":
		if bytes.Contains(b, []byte("Exif\x00\x00")) || bytes.Index(b, []byte{255, 217}) != len(b)-2 || bytes.Contains(b[2:], []byte{255, 216}) {
			return nil, errUnsupported
		}
	default:
		return nil, errUnsupported
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil || img.Bounds().Dx() != cfg.Width || img.Bounds().Dy() != cfg.Height {
		return nil, errIncomplete
	}
	if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
		return nil, errUnsupported
	}
	// Normalize to a single opaque color space, dropping metadata.
	dst := image.NewRGBA(img.Bounds())
	draw.Draw(dst, dst.Bounds(), img, image.Point{}, draw.Src)
	return dst, nil
}

func readImage(ctx context.Context, media string, b []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	raw, err := run(ctx, "worker", []string{workerArg, media}, b, maxRasterBytes)
	if err != nil {
		return "", err
	}
	return ocr(ctx, raw)
}

func ocr(ctx context.Context, b []byte) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := checkLanguage(os.Open("/opt/homebrew/share/tessdata/eng.traineddata")); err != nil {
		return "", err
	}
	version, err := run(ctx, "tesseract", []string{"--version"}, nil, 4096)
	if err != nil || !bytes.HasPrefix(version, []byte("tesseract 5.")) {
		return "", errUnavailable
	}
	raw, err := run(ctx, "tesseract", []string{"stdin", "stdout", "-l", "eng", "--psm", "6", "tsv"}, b, 2<<20)
	if err != nil {
		return "", err
	}
	return parseTSV(string(raw))
}

func parseTSV(raw string) (string, error) {
	var out strings.Builder
	prev := ""
	for _, line := range strings.Split(strings.TrimSuffix(raw, "\n"), "\n") {
		cols := strings.SplitN(line, "\t", 12)
		if len(cols) != 12 {
			return "", errIncomplete
		}
		if cols[0] != "5" {
			continue
		}
		conf, err := strconv.ParseFloat(cols[10], 64)
		if err != nil || !(conf >= 60 && conf <= 100) || cols[11] == "" {
			return "", errIncomplete
		}
		key := strings.Join(cols[1:5], ".")
		if out.Len() > 0 {
			if key != prev {
				out.WriteByte('\n')
			} else {
				out.WriteByte(' ')
			}
		}
		prev = key
		out.WriteString(cols[11])
		if out.Len() > aipolicy.MaxRetrievedBytes {
			return "", errIncomplete
		}
	}
	if out.Len() == 0 {
		return "", errIncomplete
	}
	return out.String(), nil
}

func checkLanguage(f *os.File, err error) error {
	if err != nil {
		return errUnavailable
	}
	data, err := models.ReadBounded(f, 5<<20)
	closeErr := f.Close()
	if closeErr != nil || err != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != "7d4322bd2a7749724879683fc3912cb542f19906c83bcc1a52132556427170b2" {
		return errUnavailable
	}
	return nil
}

func validPeak(n int64) bool { return n > 0 && n <= 512<<20 }
