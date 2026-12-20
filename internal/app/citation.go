package app

import (
	"context"
	"fmt"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
	emailrender "github.com/herald-email/herald-mail-app/internal/render"
)

// Keep the source view and its selection alive underneath the reader. A citation
// is never a Timeline selection or part of the transcript sent to a provider.
type mailCitation struct {
	ref       models.MessageRef
	label     string
	known     *models.EmailData
	ambiguous bool
}

func matchesCitation(ref, actual models.MessageRef) bool {
	return ref.MessageID != "" && ref.MessageID == actual.MessageID &&
		(ref.LocalID == "" || ref.LocalID == actual.LocalID) &&
		(ref.AccountID == "" || ref.AccountID == actual.AccountID) &&
		(ref.SourceID == "" || ref.SourceID == actual.SourceID) &&
		(ref.Folder == "" || ref.Folder == actual.Folder)
}

func (m *Model) resolveCitation(ref models.MessageRef) mailCitation {
	c := mailCitation{ref: ref, label: ref.MessageID}
	if local, ok := models.MessageRefFromLocalID(ref.MessageID); ok {
		ref.MessageID = local.MessageID
		if !matchesCitation(ref, local) {
			c.ambiguous = true
			return c
		}
		ref = local
	}
	// An unqualified ID in a combined mailbox has no reliable account.
	if m.hasMultipleAccounts() {
		matches := 0
		for _, account := range m.accounts {
			if (ref.AccountID == "" || ref.AccountID == account.AccountID) && (ref.SourceID == "" || ref.SourceID == account.SourceID) {
				matches++
				c.ref.SourceID, c.ref.AccountID = account.SourceID, account.AccountID
			}
		}
		if matches != 1 {
			c.ambiguous = true
			return c
		}
		ref.SourceID, ref.AccountID = c.ref.SourceID, c.ref.AccountID
	}
	c.ref = ref
	for _, pool := range chatAgentEmailPools(m) {
		for _, mail := range pool {
			if mail == nil || mail.MessageID != ref.MessageID || !matchesCitation(ref, mail.MessageRef()) {
				continue
			}
			if c.known != nil && c.known.MessageRef().LocalID != mail.MessageRef().LocalID {
				c.known = nil
				c.ambiguous = true
				return c
			}
			c.known = mail
		}
	}
	if c.known != nil {
		c.ref = c.known.MessageRef()
	}
	return c
}

func (c mailCitation) action() string {
	if c.ambiguous {
		return "Check ID"
	}
	if c.known != nil {
		return "Open mail"
	}
	return "Locate"
}

type citationReader struct {
	origin, claim string
	source        mailCitation
	cancel        context.CancelFunc
	loading       bool
	content       string
	width, offset int
	lines         []string
}

type citationLoadedMsg struct {
	reader  *citationReader
	content string
}

func (m *Model) openCitation(origin string, idx, count int, claim string, c mailCitation) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	reader := &citationReader{
		origin: fmt.Sprintf("%s › Source %d/%d", origin, idx+1, count),
		source: c, claim: claim, cancel: cancel, loading: true,
	}
	m.citation = reader
	b := m.backend
	multi := m.hasMultipleAccounts()
	return func() tea.Msg {
		content := c.read(ctx, b, multi, claim)
		return citationLoadedMsg{reader, content}
	}
}

func (c mailCitation) read(ctx context.Context, b backend.Backend, multi bool, claim string) string {
	claimText := ""
	if claim != "" {
		claimText = "\n\nClaim  " + claim
	}
	missing := "Unavailable · Check account sync or search Timeline by sender or subject." + claimText
	if c.ambiguous {
		return "Unavailable · Ambiguous account or message ID. Check the original account in Timeline." + claimText
	}
	if b == nil || c.ref.MessageID == "" || ctx.Err() != nil {
		return missing
	}
	var mail *models.EmailData
	var err error
	if getter, ok := b.(interface {
		GetEmailByRef(models.MessageRef) (*models.EmailData, error)
	}); ok {
		mail, err = getter.GetEmailByRef(c.ref)
	} else if !multi {
		mail, err = b.GetEmailByID(c.ref.MessageID)
	}
	if err != nil || mail == nil || !matchesCitation(c.ref, mail.MessageRef()) || ctx.Err() != nil {
		return missing
	}
	ref := mail.MessageRef()
	date := "Undated"
	if !mail.Date.IsZero() {
		date = mail.Date.Local().Format("Jan 2, 2006 · 15:04 MST")
	}
	header := fmt.Sprintf("Subject  %s\nFrom     %s\n%s · %s / %s", firstNonEmptyString(mail.Subject, "(no subject)"), mail.Sender, date, ref.AccountID, ref.Folder)
	var body *models.EmailBody
	if service, ok := b.(messageBodyServiceBackend); ok {
		result, readErr := service.GetMessage(ctx, ref)
		if result.Source != backend.MessageReadSourceUnavailable {
			body, err = result.Body, readErr
		}
	} else if !multi && ref.UID != 0 && ref.Folder != "" {
		body, err = b.FetchEmailBody(ref.Folder, ref.UID)
	}
	if err != nil || body == nil || ctx.Err() != nil {
		return missing + "\n" + header
	}
	text := emailrender.EmailBodyMarkdown(body)
	if text == "" {
		text = "(No readable text in this message.)"
	}
	return header + "\n\n" + text
}

func (r *citationReader) rows(width int) []string {
	if r.lines != nil && r.width == width {
		return r.lines
	}
	text := r.content
	if r.loading {
		text = "Looking up cited mail…"
		if r.claim != "" {
			text += "\n\nClaim  " + r.claim
		}
	}
	text += "\n\nID  " + r.source.label
	plain := strings.Map(func(ch rune) rune {
		if ch == '\t' {
			return ' '
		}
		if ch != '\n' && unicode.IsControl(ch) {
			return -1
		}
		return ch
	}, ansi.Strip(text))
	r.width = width
	r.lines = strings.Split(ansi.Wrap(plain, width, ""), "\n")
	return r.lines
}

func (m *Model) handleCitationKey(msg tea.KeyPressMsg) {
	r := m.citation
	page := max(1, m.windowHeight-5)
	command, _ := m.scopedCommand("sources", shortcutKey(msg))
	switch command {
	case CommandBrowseBack:
		r.cancel()
		m.citation = nil
	case CommandPaneUp:
		r.offset--
	case CommandPaneDown:
		r.offset++
	case CommandSourcePageUp:
		r.offset -= page
	case CommandSourcePageDown:
		r.offset += page
	case CommandSourceHome:
		r.offset = 0
	case CommandSourceEnd:
		r.offset = len(r.rows(m.windowWidth - 2))
	}
}

func (m *Model) renderCitation() string {
	r := m.citation
	w, h := m.windowWidth-2, m.windowHeight-5
	rows := r.rows(w)
	r.offset = min(max(0, r.offset), max(0, len(rows)-h))
	end := min(r.offset+h, len(rows))
	title := r.origin + " › Mail · read-only"
	if len(rows) > h {
		title += fmt.Sprintf("  %d–%d/%d", r.offset+1, end, len(rows))
	}
	accent := m.theme.Severity.Info.Style().Bold(true)
	divider := " " + m.memoryDim(strings.Repeat("─", w), w)
	out := []string{" " + accent.Render(memoryFit(title, w)), divider}
	for _, line := range rows[r.offset:end] {
		out = append(out, " "+m.theme.Text.Primary.Style().Render(line))
	}
	for len(out) < h+2 {
		out = append(out, "")
	}
	back := m.commandHelpKey("sources", CommandBrowseBack)
	if r.loading {
		back += " cancel"
	} else {
		back += " back"
	}
	controls := strings.Join([]string{
		back, "? help", m.commandHelpPair("sources", CommandPaneUp, CommandPaneDown) + " scroll",
		m.commandHelpPair("sources", CommandSourcePageUp, CommandSourcePageDown),
		m.commandHelpPair("sources", CommandSourceHome, CommandSourceEnd),
	}, "   ")
	out = append(out,
		" "+m.theme.Text.Muted.Style().Render("Wrong link? Report at herald-mail.app/feedback/"),
		divider,
		" "+accent.Render(memoryFit(controls, w)),
	)
	return strings.Join(out, "\n")
}
