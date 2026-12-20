package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	backendpkg "github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func newPreservedComposeModel() *Model {
	m := New(&stubBackend{}, nil, "me@example.com", nil, false)
	m.activeTab = tabCompose
	m.composeField = composeFieldBody
	m.composePreserved = &composePreservedContext{
		kind: models.PreservedMessageKindForward,
		mode: models.PreservationModeSafe,
		email: &models.EmailData{
			MessageID: "msg-preserved",
			Sender:    "sender@example.com",
			Subject:   "Styled mail",
			Date:      time.Date(2026, 4, 28, 9, 30, 0, 0, time.UTC),
		},
		body: &models.EmailBody{
			TextPlain: "plain",
			TextHTML:  "<p>html</p>",
			InlineImages: []models.InlineImage{
				{ContentID: "logo", MIMEType: "image/png", Data: []byte("png")},
			},
		},
		forwardedAttachments: []models.ForwardedAttachment{
			{Attachment: models.Attachment{Filename: "report.pdf", MIMEType: "application/pdf", Data: []byte("pdf")}, Include: true},
			{Attachment: models.Attachment{Filename: "secret.pdf", MIMEType: "application/pdf", Data: []byte("secret")}, Include: true},
		},
	}
	return m
}

func newReplyPreservedComposeModel() *Model {
	m := New(&stubBackend{}, nil, "me@example.com", nil, false)
	m.activeTab = tabCompose
	m.composeField = composeFieldBody
	m.composeTo.SetValue("sender@example.com")
	m.composeSubject.SetValue("Re: Styled mail")
	m.composeBody.SetValue("Thanks, I will review this.")
	m.replyContextEmail = &models.EmailData{
		MessageID: "msg-reply",
		Sender:    "sender@example.com",
		Subject:   "Styled mail",
		Date:      time.Date(2026, 4, 28, 9, 30, 0, 0, time.UTC),
	}
	m.composePreserved = &composePreservedContext{
		kind:  models.PreservedMessageKindReply,
		mode:  models.PreservationModeSafe,
		email: m.replyContextEmail,
		body: &models.EmailBody{
			TextPlain: "Original reply context line one.\nOriginal reply context line two.",
			TextHTML:  "<p>Original reply context line one.</p><p>Original reply context line two.</p>",
			InlineImages: []models.InlineImage{
				{ContentID: "logo", MIMEType: "image/png", Data: []byte("png")},
			},
		},
	}
	return m
}

func TestComposeCtrlOCyclesPreservationMode(t *testing.T) {
	m := newPreservedComposeModel()

	model, _ := m.handleComposeKey(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	updated := model.(*Model)
	if updated.composePreserved.mode != models.PreservationModeFidelity {
		t.Fatalf("mode after first ctrl+o = %q, want fidelity", updated.composePreserved.mode)
	}
	model, _ = updated.handleComposeKey(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	updated = model.(*Model)
	if updated.composePreserved.mode != models.PreservationModePrivacy {
		t.Fatalf("mode after second ctrl+o = %q, want privacy", updated.composePreserved.mode)
	}
	model, _ = updated.handleComposeKey(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	updated = model.(*Model)
	if updated.composePreserved.mode != models.PreservationModeSafe {
		t.Fatalf("mode after third ctrl+o = %q, want safe", updated.composePreserved.mode)
	}
}

func TestComposeForwardedAttachmentFocusRemovesSelectedAttachment(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeField = composeFieldForwardedAttachments
	m.composePreserved.selectedAttachment = 1

	model, _ := m.handleComposeKey(keyRunes("x"))
	updated := model.(*Model)

	if updated.composePreserved.forwardedAttachments[1].Include {
		t.Fatalf("expected selected forwarded attachment to be excluded: %#v", updated.composePreserved.forwardedAttachments)
	}
	if !updated.composePreserved.forwardedAttachments[0].Include {
		t.Fatalf("non-selected attachment should remain included: %#v", updated.composePreserved.forwardedAttachments)
	}
}

func TestComposeForwardedAttachmentFocusTogglesSelectedAttachment(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeField = composeFieldForwardedAttachments
	m.composePreserved.selectedAttachment = 1

	model, _ := m.handleComposeKey(keyRunes("x"))
	updated := model.(*Model)
	if updated.composePreserved.forwardedAttachments[1].Include {
		t.Fatalf("expected selected forwarded attachment to be excluded after first x: %#v", updated.composePreserved.forwardedAttachments)
	}

	model, _ = updated.handleComposeKey(keyRunes("x"))
	updated = model.(*Model)
	if !updated.composePreserved.forwardedAttachments[1].Include {
		t.Fatalf("expected selected forwarded attachment to be included after second x: %#v", updated.composePreserved.forwardedAttachments)
	}
}

func TestComposeForwardedAttachmentFocusDoesNotRestoreUnavailableAttachment(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeField = composeFieldForwardedAttachments
	m.composePreserved.selectedAttachment = 1
	m.composePreserved.forwardedAttachments[1].Include = false
	m.composePreserved.forwardedAttachments[1].Attachment.Data = nil
	m.composePreserved.forwardedAttachments[1].LoadError = "fetch failed"

	model, _ := m.handleComposeKey(keyRunes("x"))
	updated := model.(*Model)

	if updated.composePreserved.forwardedAttachments[1].Include {
		t.Fatalf("unavailable forwarded attachment should stay excluded: %#v", updated.composePreserved.forwardedAttachments)
	}
}

func TestComposeForwardedAttachmentFocusKeepsGlobalSendShortcut(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeField = composeFieldForwardedAttachments
	m.composeTo.SetValue("you@example.com")
	m.composeSubject.SetValue("Fwd: Styled mail")

	_, cmd := m.handleComposeKey(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})

	if cmd == nil {
		t.Fatal("expected ctrl+s to keep sending while forwarded attachment list is focused")
	}
}

func TestRenderComposePreservedSummary(t *testing.T) {
	m := newPreservedComposeModel()
	rendered := stripANSI(m.renderComposePreservedSummary(80))

	for _, want := range []string{"Preserved forward", "Safe", "HTML", "1 inline", "2 attachments"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("summary missing %q:\n%s", want, rendered)
		}
	}
}

func TestRenderForwardComposeSeparatesResponseAndOriginalMessage(t *testing.T) {
	m := newPreservedComposeModel()
	m.loading = false
	m.composeBody.SetValue("Please review this.")
	m.updateTableDimensions(100, 32)
	freezeComposeCursors(m)

	rendered := stripANSI(m.renderComposeView())
	for _, want := range []string{"Response", "Original message", "sender@example.com", "Styled mail", "plain"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("forward compose render missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(m.composeBody.Value(), "plain") {
		t.Fatalf("compose body should contain only the response note, got %q", m.composeBody.Value())
	}
}

func TestRenderReplyComposeSeparatesResponseAndOriginalMessage(t *testing.T) {
	m := newReplyPreservedComposeModel()
	m.loading = false
	m.updateTableDimensions(100, 32)
	freezeComposeCursors(m)

	rendered := stripANSI(m.renderComposeView())
	for _, want := range []string{"Response", "Original message", "sender@example.com", "Styled mail", "Original reply context line one"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("reply compose render missing %q:\n%s", want, rendered)
		}
	}
	if strings.Contains(m.composeBody.Value(), "Original reply context") {
		t.Fatalf("compose body should contain only the response note, got %q", m.composeBody.Value())
	}
}

func TestReplyComposeOriginalMessagePaneScrollsWithoutEditingResponse(t *testing.T) {
	m := newReplyPreservedComposeModel()
	m.loading = false
	m.composePreserved.body.TextPlain = strings.Join([]string{
		"Line 01 original context",
		"Line 02 original context",
		"Line 03 original context",
		"Line 04 original context",
		"Line 05 original context",
		"Line 06 original context",
		"Line 07 original context",
		"Line 08 original context",
		"Line 09 original context",
	}, "\n")
	m.updateTableDimensions(100, 32)

	model, _ := m.handleComposeKey(tea.KeyPressMsg{Code: tea.KeyTab})
	updated := model.(*Model)
	beforeBody := updated.composeBody.Value()
	for i := 0; i < 10; i++ {
		model, _ = updated.handleComposeKey(keyRunes("j"))
		updated = model.(*Model)
	}

	if updated.composeBody.Value() != beforeBody {
		t.Fatalf("scrolling original pane edited response body: %q", updated.composeBody.Value())
	}
	rendered := stripANSI(updated.renderComposeView())
	if !strings.Contains(rendered, "Line 09 original context") {
		t.Fatalf("expected scrolled original context to show later lines, got:\n%s", rendered)
	}
	if strings.Contains(rendered, "Line 01 original context") {
		t.Fatalf("expected top original context line to scroll out, got:\n%s", rendered)
	}
}

func TestRenderForwardComposeSelectedAttachmentUsesActiveFocusStyle(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeField = composeFieldForwardedAttachments
	m.composePreserved.selectedAttachment = 1

	rendered := m.renderComposePreservedSummary(80)
	expected := defaultTheme.Focus.SelectionActive.Style().Render("> [include] secret.pdf  (x remove)")
	if !strings.Contains(rendered, expected) {
		t.Fatalf("selected forwarded attachment should use active selection styling, got:\n%q\nwant fragment:\n%q", rendered, expected)
	}
}

func TestReplyComposePreservedViewFits80x24(t *testing.T) {
	m := newReplyPreservedComposeModel()
	m.loading = false
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(*Model)
	freezeComposeCursors(m)

	rendered := m.renderMainView()
	assertFitsWidth(t, 80, rendered)
	assertFitsHeight(t, 24, rendered)
	stripped := stripANSI(rendered)
	for _, want := range []string{"Response", "Original message"} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("reply compose at 80x24 missing %q:\n%s", want, stripped)
		}
	}
}

func TestReplyComposeOriginalMessagePaneIsBoundedAndBalanced(t *testing.T) {
	m := newReplyPreservedComposeModel()
	m.loading = false
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 160, Height: 50})
	m = updated.(*Model)
	freezeComposeCursors(m)

	rendered := stripANSI(m.renderMainView())
	responseHeight, originalHeight := composePreservedPaneHeights(t, rendered)
	if originalHeight < responseHeight-1 {
		t.Fatalf("expected original pane to be roughly balanced with response pane, response=%d original=%d\n%s", responseHeight, originalHeight, rendered)
	}
	if !strings.Contains(rendered, "┌") || !strings.Contains(rendered, "Original message") {
		t.Fatalf("expected original message to render inside a bordered pane, got:\n%s", rendered)
	}
}

func composePreservedPaneHeights(t *testing.T, rendered string) (responseHeight, originalHeight int) {
	t.Helper()
	lines := strings.Split(rendered, "\n")
	responseDivider := -1
	for i, line := range lines {
		if strings.Contains(line, "Response") {
			responseDivider = i
			break
		}
	}
	if responseDivider < 0 {
		t.Fatalf("response divider not found:\n%s", rendered)
	}
	responseStart := findLineWithPrefix(lines, responseDivider+1, "┌")
	responseEnd := findLineWithPrefix(lines, responseStart+1, "└")
	if responseStart < 0 || responseEnd < 0 {
		t.Fatalf("response pane border not found:\n%s", rendered)
	}
	responseHeight = responseEnd - responseStart + 1

	originalStart := findLineWithPrefix(lines, responseEnd+1, "┌")
	originalEnd := findLineWithPrefix(lines, originalStart+1, "└")
	if originalStart < 0 || originalEnd < 0 {
		t.Fatalf("original pane border not found after response pane:\n%s", rendered)
	}
	originalHeight = originalEnd - originalStart + 1
	return responseHeight, originalHeight
}

func findLineWithPrefix(lines []string, start int, prefix string) int {
	if start < 0 {
		start = 0
	}
	for i := start; i < len(lines); i++ {
		if strings.HasPrefix(strings.TrimSpace(lines[i]), prefix) {
			return i
		}
	}
	return -1
}

func TestForwardComposePreservedViewFits80x24(t *testing.T) {
	m := newPreservedComposeModel()
	m.loading = false
	m.composeBody.SetValue("Please review this.")
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = updated.(*Model)
	freezeComposeCursors(m)

	rendered := m.renderMainView()
	assertFitsWidth(t, 80, rendered)
	assertFitsHeight(t, 24, rendered)
	stripped := stripANSI(rendered)
	for _, want := range []string{"Response", "Original message"} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("forward compose at 80x24 missing %q:\n%s", want, stripped)
		}
	}
}

func TestOpenTimelineForwardComposeReflowsPreservedRowsAtWideSize(t *testing.T) {
	m := makeSizedModel(t, 220, 50)
	email := &models.EmailData{
		MessageID: "wide-forward",
		Sender:    "Northstar Cloud <billing@northstar-cloud.example>",
		Subject:   "Invoice and usage alert for Project Orion",
		Date:      time.Date(2026, 4, 24, 9, 30, 0, 0, time.UTC),
	}
	body := &models.EmailBody{
		TextPlain: "Northstar Cloud detected a usage change on Project Orion. The compute cluster is above forecast and the attached invoice highlights the services driving the budget risk.",
		Attachments: []models.Attachment{
			{Filename: "northstar-orion-invoice.pdf", MIMEType: "application/pdf", Data: []byte("pdf")},
		},
	}

	m.openTimelineForwardCompose(email, body, "")
	freezeComposeCursors(m)
	rendered := m.renderMainView()

	assertFitsWidth(t, 220, rendered)
	assertFitsHeight(t, 50, rendered)
	stripped := stripANSI(rendered)
	for _, want := range []string{"Herald", "To:", "Response", "Original message"} {
		if !strings.Contains(stripped, want) {
			t.Fatalf("wide forward compose missing %q:\n%s", want, stripped)
		}
	}
}

func TestBuildPreservedComposeRequestOmitsRemovedForwardedAttachments(t *testing.T) {
	m := newPreservedComposeModel()
	m.composeBody.SetValue("FYI **team**")
	m.composePreserved.forwardedAttachments[1].Include = false

	req, err := m.buildPreservedComposeRequest("me@example.com", "you@example.com", "Fwd: Styled mail", nil)
	if err != nil {
		t.Fatalf("buildPreservedComposeRequest: %v", err)
	}
	if req.Kind != models.PreservedMessageKindForward {
		t.Fatalf("kind = %q, want forward", req.Kind)
	}
	if req.TopNoteMarkdown != "FYI **team**" {
		t.Fatalf("top note = %q", req.TopNoteMarkdown)
	}
	if req.Original.TextHTML != "<p>html</p>" {
		t.Fatalf("original HTML = %q", req.Original.TextHTML)
	}
	if len(req.OmittedOriginalAttachmentNames) != 1 || req.OmittedOriginalAttachmentNames[0] != "secret.pdf" {
		t.Fatalf("omitted attachments = %#v, want secret.pdf", req.OmittedOriginalAttachmentNames)
	}
}

type preservedForwardSendBackend struct {
	stubBackend
	composeSends     []backendpkg.ComposeSendRequest
	fetchedMessageID string
	fetchedLookup    string
	attachment       *models.Attachment
	fetchErr         error
}

func (b *preservedForwardSendBackend) SendCompose(req backendpkg.ComposeSendRequest) error {
	b.composeSends = append(b.composeSends, req)
	return nil
}

func (b *preservedForwardSendBackend) SaveDraftForAccount(models.SourceID, string, string, string, string, string) (uint32, string, error) {
	return 0, "", nil
}

func (b *preservedForwardSendBackend) SaveRawDraftForAccount(models.SourceID, []byte) (uint32, string, error) {
	return 0, "", nil
}

func (b *preservedForwardSendBackend) DeleteDraftForAccount(models.SourceID, uint32, string) error {
	return nil
}

func (b *preservedForwardSendBackend) SendDraftForAccount(models.SourceID, uint32, string) error {
	return nil
}

func (b *preservedForwardSendBackend) GetAttachment(messageID, lookup string) (*models.Attachment, error) {
	b.fetchedMessageID = messageID
	b.fetchedLookup = lookup
	if b.fetchErr != nil {
		return nil, b.fetchErr
	}
	if b.attachment == nil {
		return nil, nil
	}
	att := *b.attachment
	if len(b.attachment.Data) > 0 {
		att.Data = append([]byte(nil), b.attachment.Data...)
	}
	return &att, nil
}

func TestSendPreservedForwardLoadsMetadataOnlyOriginalAttachmentBeforeSend(t *testing.T) {
	backend := &preservedForwardSendBackend{
		attachment: &models.Attachment{
			Filename: "camp-info.pdf",
			MIMEType: "application/pdf",
			PartPath: "2",
			Data:     []byte("pdf"),
		},
	}
	m := New(backend, nil, "me@example.com", nil, false)
	m.loading = false
	email := &models.EmailData{
		MessageID: "msg-preserved",
		Sender:    "sender@example.com",
		Subject:   "Camp info",
		Date:      time.Date(2026, 6, 9, 18, 12, 0, 0, time.UTC),
	}
	body := &models.EmailBody{
		MessageID: "msg-preserved",
		TextPlain: "Please read the attached PDF.",
		Attachments: []models.Attachment{
			{Filename: "camp-info.pdf", MIMEType: "application/pdf", PartPath: "2"},
		},
	}

	m.openTimelineForwardCompose(email, body, "")
	if len(m.composePreserved.forwardedAttachments) != 1 || !m.composePreserved.forwardedAttachments[0].Include {
		t.Fatalf("metadata-only forwarded attachment should default to included, got %#v", m.composePreserved.forwardedAttachments)
	}
	m.composeTo.SetValue("you@example.com")
	m.composeSubject.SetValue("Fwd: Camp info")

	msg := m.sendCompose()().(ComposeStatusMsg)
	if msg.Err != nil {
		t.Fatalf("sendCompose returned error: %v", msg.Err)
	}
	if backend.fetchedMessageID != "msg-preserved" || backend.fetchedLookup != "2" {
		t.Fatalf("GetAttachment called with %q/%q, want msg-preserved/2", backend.fetchedMessageID, backend.fetchedLookup)
	}
	if len(backend.composeSends) != 1 {
		t.Fatalf("compose sends = %d, want 1", len(backend.composeSends))
	}
	req := backend.composeSends[0].Preserved
	if req == nil {
		t.Fatal("expected preserved compose send request")
	}
	if len(req.Original.Attachments) != 1 || string(req.Original.Attachments[0].Data) != "pdf" {
		t.Fatalf("forwarded attachment data = %#v, want fetched pdf bytes", req.Original.Attachments)
	}
}

func TestSendPreservedForwardDoesNotLoadRemovedMetadataOnlyAttachment(t *testing.T) {
	backend := &preservedForwardSendBackend{
		fetchErr: errors.New("removed attachment should not be fetched"),
	}
	m := New(backend, nil, "me@example.com", nil, false)
	m.loading = false
	email := &models.EmailData{
		MessageID: "msg-preserved",
		Sender:    "sender@example.com",
		Subject:   "Camp info",
		Date:      time.Date(2026, 6, 9, 18, 12, 0, 0, time.UTC),
	}
	body := &models.EmailBody{
		MessageID: "msg-preserved",
		TextPlain: "Please read the attached PDF.",
		Attachments: []models.Attachment{
			{Filename: "camp-info.pdf", MIMEType: "application/pdf", PartPath: "2"},
		},
	}
	m.openTimelineForwardCompose(email, body, "")
	m.composePreserved.forwardedAttachments[0].Include = false
	m.composeTo.SetValue("you@example.com")
	m.composeSubject.SetValue("Fwd: Camp info")

	msg := m.sendCompose()().(ComposeStatusMsg)
	if msg.Err != nil {
		t.Fatalf("sendCompose returned error for removed attachment: %v", msg.Err)
	}
	if backend.fetchedLookup != "" {
		t.Fatalf("removed attachment was fetched with lookup %q", backend.fetchedLookup)
	}
	req := backend.composeSends[0].Preserved
	if len(req.OmittedOriginalAttachmentNames) != 1 || req.OmittedOriginalAttachmentNames[0] != "camp-info.pdf" {
		t.Fatalf("omitted attachments = %#v, want camp-info.pdf", req.OmittedOriginalAttachmentNames)
	}
}

type rawDraftBackend struct {
	stubBackend
	rawDrafts [][]byte
}

func (b *rawDraftBackend) SaveRawDraft(raw []byte) (uint32, string, error) {
	b.rawDrafts = append(b.rawDrafts, raw)
	return uint32(len(b.rawDrafts)), "Drafts", nil
}

func TestSaveDraftCmdForPreservedComposeSavesAssembledMIME(t *testing.T) {
	backend := &rawDraftBackend{}
	m := newPreservedComposeModel()
	m.backend = backend
	m.composeTo.SetValue("you@example.com")
	m.composeSubject.SetValue("Fwd: Styled mail")
	m.composeBody.SetValue("FYI")

	msg := m.saveDraftCmd()().(DraftSavedMsg)

	if msg.Err != nil {
		t.Fatalf("saveDraftCmd returned error: %v", msg.Err)
	}
	if len(backend.rawDrafts) != 1 {
		t.Fatalf("expected one raw draft save, got %d", len(backend.rawDrafts))
	}
	raw := string(backend.rawDrafts[0])
	if !strings.Contains(raw, "multipart/alternative") || !strings.Contains(raw, "<p>html</p>") {
		t.Fatalf("raw draft did not include assembled preserved MIME:\n%s", raw)
	}
}

func TestCompactPreservedEditorFollowsCaret(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func() *Model
	}{
		{"reply", newReplyPreservedComposeModel},
		{"forward", newPreservedComposeModel},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.setup()
			m.loading = false
			m.composeBody.Focus()
			m.composeAIPanel = true
			freezeComposeCursors(m)
			const draft = "Hello.\nCould you review this\nbefore you leave?\nI will be back at my desk tomorrow by ten.\nBest, Jo."
			m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
			m.composeBody.SetValue(draft)
			for _, size := range [][2]int{{80, 24}, {50, 15}, {80, 24}, {220, 50}, {80, 24}} {
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				if m.composeBody.Value() != draft || m.composeBody.Line() != 4 {
					t.Fatalf("draft or caret changed at %v, line %d, text %q", size, m.composeBody.Line(), m.composeBody.Value())
				}
				if size[0] == 50 {
					continue
				}
				view := stripANSI(m.renderMainView())
				assertFitsHeight(t, size[1], view)
				assertFitsWidth(t, size[0], view)
				for _, want := range []string{"Best, Jo.", "Original message", "preview"} {
					if !strings.Contains(view, want) {
						t.Fatalf("missing %q after resize to %v\n%s", want, size, view)
					}
				}
				if m.composeBody.Height() >= 5 && !strings.Contains(view, "Hello.") {
					t.Fatalf("resize left the top of a fitting draft scrolled away at %v\n%s", size, view)
				}
				if m.composeBody.Height() < 4 {
					t.Fatalf("only %d editable lines\n%s", m.composeBody.Height(), view)
				}
			}
			for i := 0; i < 4; i++ {
				m.Update(tea.KeyPressMsg{Code: tea.KeyUp})
			}
			view := stripANSI(m.renderMainView())
			if m.composeBody.Line() != 0 || !strings.Contains(view, "Hello.") || strings.Contains(view, "Hello. Could") {
				t.Fatalf("first line must be independently editable\n%s", view)
			}
		})
	}
}

func TestCompactPreservedPreviewKeepsFooter(t *testing.T) {
	m := newReplyPreservedComposeModel()
	m.loading = false
	m.composeAIPanel = true
	m.composeBody.Focus()
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	draft := "**Review**\n\n" + strings.Repeat("One line of text.\n\n", 15) + "Signature"
	m.composeBody.SetValue(draft)
	previewKey := tea.KeyPressMsg{Code: 'p', Mod: tea.ModCtrl}
	m.Update(previewKey)
	view := stripANSI(m.renderMainView())
	for _, want := range []string{"Preview (Ctrl+P to edit)", "Review", "Original message", ": send"} {
		if !strings.Contains(view, want) {
			t.Fatalf("missing %q in preview\n%s", want, view)
		}
	}
	assertFitsHeight(t, 24, view)
	assertFitsWidth(t, 80, view)
	m.Update(previewKey)
	if m.composeBody.Value() != draft || !strings.Contains(stripANSI(m.renderMainView()), "Signature") {
		t.Fatalf("lost draft or caret after preview\n%s", stripANSI(m.renderMainView()))
	}
}
