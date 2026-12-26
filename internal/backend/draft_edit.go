package backend

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/models"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
)

var (
	ErrDraftNotFound    = errors.New("draft not found in requested folder")
	ErrDraftUneditable  = errors.New("draft contains rich, attached or threaded content; edit it in Herald")
	ErrDraftReplacement = errors.New("replacement could not be confirmed")
)

// DraftPatch changes only the supplied fields.
type DraftPatch struct {
	To      *string `json:"to,omitempty"`
	CC      *string `json:"cc,omitempty"`
	Subject *string `json:"subject,omitempty"`
	Body    *string `json:"body,omitempty"`
}

type DraftLocation struct {
	UID    uint32 `json:"uid"`
	Folder string `json:"folder"`
}

func DraftHasComplexContent(body *models.EmailBody) bool {
	return body == nil || body.HasComplexMIME || body.TextHTML != "" || body.IsFromHTML ||
		len(body.Attachments) > 0 || len(body.InlineImages) > 0 ||
		len(body.CalendarInvitations) > 0 || body.InReplyTo != "" ||
		hasExternalDraftReferences(body) || body.BCC != ""
}

// Proton Bridge adds the draft's own Message-ID to References. That
// single self-reference carries no reply relationship.
func hasExternalDraftReferences(body *models.EmailBody) bool {
	references := strings.Fields(body.References)
	if len(references) == 0 {
		return false
	}
	id := strings.Trim(strings.TrimSpace(body.MessageID), "<>")
	return len(references) != 1 || id == "" || strings.Trim(references[0], "<>") != id
}

// ReadDraft verifies the provider's canonical draft listing before fetching a body.
// Never interpret an arbitrary message in a requested folder as a draft.
func ReadDraft(b Backend, uid uint32, folder string) (*models.Draft, error) {
	if uid == 0 || strings.TrimSpace(folder) == "" {
		return nil, ErrDraftNotFound
	}
	drafts, err := b.ListDrafts()
	if err != nil {
		return nil, err
	}
	var matched *models.Draft
	for _, draft := range drafts {
		if draft == nil || draft.UID != uid || draft.Folder != folder {
			continue
		}
		if matched != nil {
			return nil, ErrDraftNotFound
		}
		matched = draft
	}
	if matched == nil {
		return nil, ErrDraftNotFound
	}
	result := *matched
	if !result.BodyLoaded {
		var body *models.EmailBody
		var err error
		if reader, ok := b.(interface {
			FetchMessageNoCache(context.Context, models.MessageRef) (*models.EmailBody, error)
		}); ok {
			body, err = reader.FetchMessageNoCache(context.Background(), models.MessageRef{Folder: folder, UID: uid}.WithDefaults())
		} else {
			body, err = b.FetchEmailBody(folder, uid)
		}
		if err != nil {
			return nil, err
		}
		if body == nil {
			return nil, fmt.Errorf("draft body unavailable")
		}
		result.From = body.From
		result.To = body.To
		result.CC = body.CC
		result.BCC = body.BCC
		result.Subject = body.Subject
		result.Body = body.TextPlain
		if result.Body == "" {
			result.Body = body.TextHTML
		}
		result.BodyLoaded = true
		result.HasComplexContent = DraftHasComplexContent(body)
	}
	return &result, nil
}

// ReplaceTextDraft appends the replacement before deleting the matched original.
// Callers serialize draft mutations. A failed or ambiguous append leaves the
// original untouched; a failed deletion reports the replacement identity.
func ReplaceTextDraft(b Backend, uid uint32, folder string, patch DraftPatch) (DraftLocation, error) {
	draft, err := ReadDraft(b, uid, folder)
	if err != nil {
		return DraftLocation{}, err
	}
	if draft.HasComplexContent || draft.BCC != "" {
		return DraftLocation{}, ErrDraftUneditable
	}
	if patch.To == nil && patch.CC == nil && patch.Subject == nil && patch.Body == nil {
		return DraftLocation{}, fmt.Errorf("at least one editable field is required")
	}
	original := *draft
	if patch.To != nil {
		draft.To = *patch.To
	}
	if patch.CC != nil {
		draft.CC = *patch.CC
	}
	if patch.Subject != nil {
		draft.Subject = *patch.Subject
	}
	if patch.Body != nil {
		draft.Body = *patch.Body
	}

	var replacement DraftLocation
	if draft.From != "" {
		raw, buildErr := appsmtp.BuildDraftMessage(draft.From, draft.To, draft.CC, "", draft.Subject, draft.Body)
		if buildErr != nil {
			return replacement, buildErr
		}
		replacement.UID, replacement.Folder, err = b.SaveRawDraft(raw)
	} else {
		replacement.UID, replacement.Folder, err = b.SaveDraft(draft.To, draft.CC, "", draft.Subject, draft.Body)
	}
	if err != nil {
		return replacement, err
	}
	if replacement.UID == 0 || replacement.Folder != folder || replacement.UID == uid {
		return replacement, fmt.Errorf("%w; original retained", ErrDraftReplacement)
	}
	verified, err := ReadDraft(b, replacement.UID, replacement.Folder)
	if err != nil || !sameDraftContent(*draft, verified) {
		return replacement, fmt.Errorf("%w: new draft %s/%d was not verified; original retained", ErrDraftReplacement, replacement.Folder, replacement.UID)
	}
	current, err := ReadDraft(b, uid, folder)
	if err != nil || !sameDraftContent(original, current) {
		return replacement, fmt.Errorf("%w: original draft changed; new draft %s/%d retained", ErrDraftReplacement, replacement.Folder, replacement.UID)
	}
	if err := b.DeleteDraft(uid, folder); err != nil {
		return replacement, fmt.Errorf("%w: new draft %s/%d exists; original deletion failed: %v", ErrDraftReplacement, replacement.Folder, replacement.UID, err)
	}
	return replacement, nil
}

// Providers can normalize address display names and MIME line endings on append.
func sameDraftContent(want models.Draft, got *models.Draft) bool {
	if got == nil || got.HasComplexContent || got.BCC != "" {
		return false
	}
	body := func(value string) string {
		return strings.TrimRight(strings.ReplaceAll(value, "\r\n", "\n"), "\n")
	}
	addresses := func(value string) string {
		list, err := mail.ParseAddressList(value)
		if err != nil {
			return strings.TrimSpace(value)
		}
		var items []string
		for _, addr := range list {
			items = append(items, strings.ToLower(addr.Address))
		}
		return strings.Join(items, ",")
	}
	return want.Subject == got.Subject && body(want.Body) == body(got.Body) &&
		addresses(want.To) == addresses(got.To) && addresses(want.CC) == addresses(got.CC) &&
		(want.From == "" || addresses(want.From) == addresses(got.From))
}
