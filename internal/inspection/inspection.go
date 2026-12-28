// Package inspection returns untrusted text only after all required channels pass.
// It has no mailbox credentials, model clients or action dispatch interfaces.
package inspection

import (
	"context"
	"errors"
	"mime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type State string

const (
	Screened    State = "screened"
	Withheld    State = "withheld"
	Incomplete  State = "incomplete"
	Unsupported State = "unsupported"
	Unavailable State = "unavailable"
	DOCX              = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
)

type Result struct {
	State State
	Text  string `json:",omitempty"`
}

var (
	slots          = make(chan struct{}, 5)
	active         = make(chan struct{}, 1)
	errUnsupported = errors.New("unsupported")
	errUnavailable = errors.New("unavailable")
	errIncomplete  = errors.New("incomplete")
)

// Inspect queues references, never attachment data. The caller checks the
// account/preview token again on delivery to the UI event loop.
func Inspect(ctx context.Context, load func(context.Context) (models.Attachment, error), authorized func() bool) Result {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	default:
		return Result{State: Unavailable}
	}
	select {
	case active <- struct{}{}:
		defer func() { <-active }()
	case <-ctx.Done():
		return Result{State: Incomplete}
	}
	if ctx.Err() != nil || !authorized() {
		return Result{State: Unavailable}
	}
	a, err := load(ctx)
	if err != nil || ctx.Err() != nil || !authorized() {
		return Result{State: Unavailable}
	}
	result := extract(ctx, a)
	if ctx.Err() != nil || !authorized() {
		return Result{State: Incomplete}
	}
	return result
}

// peakKey permits the synthetic verification harness to measure worker RSS.
type peakKey struct{}

type channels struct{ Visible, Hidden []string }

func decide(c channels, err error) Result {
	switch {
	case errors.Is(err, errUnavailable):
		return Result{State: Unavailable}
	case errors.Is(err, errUnsupported):
		return Result{State: Unsupported}
	case err != nil:
		return Result{State: Incomplete}
	}
	total := 0
	for _, parts := range [][]string{c.Visible, c.Hidden} {
		for _, s := range parts {
			total += len(s)
			if total > aipolicy.MaxRetrievedBytes || !utf8.ValidString(s) || strings.ContainsRune(s, 0) {
				return Result{State: Incomplete}
			}
			if aipolicy.CheckRetrieved(s) != nil {
				return Result{State: Withheld}
			}
		}
		if len(parts) > 0 && total+len(parts)-1 > aipolicy.MaxRetrievedBytes {
			return Result{State: Incomplete}
		}
		if aipolicy.CheckRetrieved(strings.Join(parts, ""), strings.Join(parts, "\n")) != nil {
			return Result{State: Withheld}
		}
	}
	text := strings.TrimSpace(strings.Join(c.Visible, "\n"))
	if text == "" {
		return Result{State: Incomplete}
	}
	if aipolicy.CheckRetrieved(text, strings.Join(c.Hidden, "\n")+"\n"+text) != nil {
		return Result{State: Withheld}
	}
	return Result{Screened, text}
}

func extract(ctx context.Context, a models.Attachment) Result {
	media, _, err := mime.ParseMediaType(a.MIMEType)
	if err != nil || len(a.Data) > models.PartLimit(media) {
		return Result{State: Unsupported}
	}
	if aipolicy.CheckRetrieved(a.Filename, a.MIMEType) != nil {
		return Result{State: Withheld}
	}
	if !supportedWorker && (media == "image/png" || media == "image/jpeg" || media == "application/pdf" || media == DOCX) {
		return Result{State: Unavailable}
	}
	var c channels
	switch media {
	case "image/png", "image/jpeg":
		var text string
		text, err = readImage(ctx, media, a.Data)
		c.Visible = []string{text}
	case "application/pdf":
		c, err = readPDF(ctx, a.Data)
	case DOCX:
		c, err = readWord(ctx, a.Data)
	default:
		err = errUnsupported
	}
	return decide(c, err)
}
