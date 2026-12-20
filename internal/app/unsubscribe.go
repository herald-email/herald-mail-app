package app

import (
	"context"
	"errors"
	"mime"
	"net/mail"
	"net/url"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/unsubscribe"
)

// Choose once, before the prompt. Only the destination domain and method are
// presented. The action keeps the original link even if the preview reloads.
type unsubscribePlan struct {
	method         string
	uri            string
	domain         string
	mailtoFallback *unsubscribePlan
	unavailable    string
}

func planUnsubscribe(body *models.EmailBody) unsubscribePlan {
	if !previewHasUnsubscribe(body) {
		return unsubscribePlan{unavailable: "No List-Unsubscribe header"}
	}
	var secure, web, mailto unsubscribePlan
	// A URI inside angle brackets may contain a comma in the path or query.
	for rest := strings.TrimSpace(body.ListUnsubscribe); rest != ""; {
		var raw string
		if strings.HasPrefix(rest, "<") {
			var closed bool
			raw, rest, closed = strings.Cut(rest[1:], ">")
			if !closed {
				break
			}
		} else {
			raw, rest, _ = strings.Cut(rest, ",")
		}
		rest = strings.TrimLeft(rest, " ,\t\r\n")
		raw = strings.TrimSpace(raw)
		u, err := url.Parse(raw)
		if err != nil || u.User != nil {
			continue
		}
		choice := unsubscribePlan{uri: raw, domain: u.Hostname()}
		switch u.Scheme {
		case "https", "http":
			if choice.domain == "" {
				continue
			}
			choice.method = "browser-opened"
			if u.Scheme == "https" && secure.uri == "" {
				secure = choice
			}
			if u.Scheme == "http" && web.uri == "" {
				web = choice
			}
		case "mailto":
			address, err := url.PathUnescape(u.Opaque)
			if err != nil || mailto.uri != "" {
				continue
			}
			parsed, err := mail.ParseAddress(address)
			if err != nil {
				continue
			}
			choice.method = "mailto-copied"
			choice.domain = parsed.Address[strings.LastIndexByte(parsed.Address, '@')+1:]
			mailto = choice
		}
	}
	if strings.TrimSpace(body.ListUnsubscribePost) == "List-Unsubscribe=One-Click" {
		if secure.uri == "" {
			return unsubscribePlan{unavailable: "One-click requires a valid HTTPS link"}
		}
		secure.method = "one-click"
		return secure
	}
	if secure.uri != "" {
		return secure
	}
	if web.uri != "" {
		if mailto.uri != "" {
			web.mailtoFallback = &mailto
		}
		return web
	}
	if mailto.uri != "" {
		return mailto
	}
	return unsubscribePlan{unavailable: "No usable List-Unsubscribe link"}
}

func (p unsubscribePlan) methodLabel() string {
	switch p.method {
	case "one-click":
		return "One-click POST (HTTPS)"
	case "browser-opened":
		if strings.HasPrefix(strings.ToLower(p.uri), "https://") {
			return "Open in browser or copy link"
		}
		return "Open in browser"
	case "mailto-copied":
		return "Copy mailto link · no email sent"
	default:
		return "Unavailable"
	}
}

func (p unsubscribePlan) command(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		if err := ctx.Err(); err != nil {
			return UnsubscribeResultMsg{Err: err}
		}
		method, uri := p.method, p.uri
		switch method {
		case "one-click":
			if err := unsubscribe.Default.Post(ctx, uri); err != nil {
				return UnsubscribeResultMsg{Err: err}
			}
		case "browser-opened":
			if err := openBrowserFn(uri); err != nil {
				if strings.HasPrefix(strings.ToLower(uri), "https://") {
					method = "url-copied"
				} else if p.mailtoFallback != nil {
					uri, method = p.mailtoFallback.uri, p.mailtoFallback.method
				} else {
					return UnsubscribeResultMsg{Err: errors.New("could not open browser")}
				}
			}
		case "mailto-copied":
		default:
			return UnsubscribeResultMsg{Err: errors.New(p.unavailable)}
		}
		if method == "mailto-copied" || method == "url-copied" {
			if err := ctx.Err(); err != nil {
				return UnsubscribeResultMsg{Err: err}
			}
			if err := copyUnsubscribeLink(uri); err != nil {
				return UnsubscribeResultMsg{Err: errors.New("could not copy unsubscribe link")}
			}
		}
		return UnsubscribeResultMsg{Method: method, URL: uri}
	}
}

var copyUnsubscribeLink = copyPlainTextToClipboard

// A sender or subject may be shared by many lists. Only a List-ID
// identifies the specific subscription described by this message.
func unsubscribeListLabel(raw string) string {
	name, id, ok := strings.Cut(strings.TrimSpace(raw), "<")
	if !ok || !strings.HasSuffix(id, ">") {
		return ""
	}
	id = strings.TrimSuffix(id, ">")
	if !strings.Contains(id, ".") || strings.ContainsAny(id, " <>\t\r\n:/?@#&=") {
		return ""
	}
	if decoded, err := new(mime.WordDecoder).DecodeHeader(name); err == nil {
		name = decoded
	}
	name = mailHeaderText(name)
	if name == "" || strings.Contains(name, "://") || strings.ContainsAny(name, "?=") {
		return mailHeaderText(id)
	}
	return name
}

type unsubscribeReview struct {
	account, sender, list, method, destination, fallback string
}

func (m *Model) reviewUnsubscribe(email *models.EmailData, body *models.EmailBody) {
	plan := planUnsubscribe(body)
	account := m.selectionAccountName(email.SourceID, email.AccountID)
	if info, ok := m.selectionAccount(email.SourceID, email.AccountID); ok {
		address := mailHeaderText(info.Address)
		if address != "" && !strings.EqualFold(account, address) {
			account += " · " + address
		}
	}
	if account == "" {
		account = mailHeaderText(firstNonEmptyString(accountEmailAddress(m.cfg), m.fromAddress, "Default mailbox"))
	}
	sender := email.Sender
	m.unsubscribeReview = unsubscribeReview{
		account: account, sender: mailHeaderText(sender), list: unsubscribeListLabel(body.ListID),
		method: plan.methodLabel(), destination: plan.domain,
	}
	if plan.mailtoFallback != nil {
		m.unsubscribeReview.fallback = plan.mailtoFallback.domain
	}
	m.pendingUnsubscribe = true
	m.pendingUnsubscribeDesc = "Unsubscribe · " + m.unsubscribeReview.sender
	m.pendingUnsubscribeAction = nil
	if plan.unavailable != "" {
		m.unsubscribeReview.destination = plan.unavailable
		m.pendingUnsubscribeDesc = "Unavailable · " + m.unsubscribeReview.sender
		return
	}
	m.pendingUnsubscribeAction = func() tea.Cmd { return m.unsubscribeAction(sender, plan) }
}

func (m *Model) closeUnsubscribeReview() {
	m.pendingUnsubscribe = false
	m.pendingUnsubscribeAction = nil
	m.pendingUnsubscribeDesc = ""
	m.unsubscribeReview = unsubscribeReview{}
}

func (m *Model) renderUnsubscribeReview() string {
	w, h := m.compactOverlayViewportSize()
	layout := newCompactOverlayLayoutWithMax(w, h, 76, 14)
	r := m.unsubscribeReview
	title, dest, action := "Review unsubscribe request", "Destination", "y Confirm    n/Esc Cancel"
	if m.pendingUnsubscribeAction == nil {
		title, dest, action = "Unsubscribe unavailable", "Reason", "Esc Back"
	}
	// Keep the actual address or host suffix visible after a long name or subdomain.
	tail := func(value string, width int) string {
		if n := ansi.StringWidth(value); n > width {
			return ansi.TruncateLeft(value, n-width+1, "…")
		}
		return value
	}
	width := layout.contentWidth - 13
	field := func(label, value string) string {
		if label == "Account" || label == "Sender" || label == "Destination" {
			value = tail(value, width)
		}
		return m.theme.Metadata.Label.Style().Render(label+strings.Repeat(" ", 13-len(label))) +
			m.theme.Text.Primary.Style().Render(ansi.Truncate(value, width, "…"))
	}
	scope := field("List", r.list)
	if r.list == "" {
		scope = m.theme.Severity.Caution.Style().Render("List scope unknown")
	}
	inlineMethod := r.fallback != "" && layout.contentHeight < 8
	if inlineMethod {
		title += " · " + r.method
	}
	lines := []string{
		m.theme.Chrome.TitleBar.Style().Bold(true).Render(title),
		field("Account", r.account),
		field("Sender", r.sender),
		scope,
	}
	if !inlineMethod {
		lines = append(lines, field("Method", r.method))
	}
	lines = append(lines, field(dest, r.destination))
	if r.fallback != "" {
		const fallback = "Copy mailto · "
		lines = append(lines, field("If blocked", fallback+tail(r.fallback, width-ansi.StringWidth(fallback))))
	}
	if layout.contentHeight-len(lines) >= 3 {
		hint := m.commandHelpKey("timeline", CommandMailHideFuture) + " hides this sender’s mail. You stay subscribed."
		lines = append(lines, "", m.theme.Text.Muted.Style().Render(ansi.Truncate(hint, layout.contentWidth, "…")))
	}
	if layout.contentHeight-len(lines) >= 2 {
		lines = append(lines, "")
	}
	lines = append(lines, m.theme.Severity.Info.Style().Bold(true).Render(ansi.Truncate(action+"    "+m.dialogHelpHint(), layout.contentWidth, "…")))
	return m.renderCompactOverlayView(renderCompactOverlayBox(strings.Join(lines, "\n"), layout))
}

func (m *Model) unsubscribeHelp() []shortcutHelpSection {
	entries := []shortcutHelpEntry{{"n / Esc", "cancel without contacting the sender"}}
	if m.pendingUnsubscribeAction != nil {
		entries = append(entries, shortcutHelpEntry{"y", m.unsubscribeReview.method + " · " + m.unsubscribeReview.destination})
	}
	entries = append(entries,
		shortcutHelpEntry{"Why", "The list owner controls the scope. A sender can run several lists. Check the list and destination before confirming."},
		shortcutHelpEntry{m.commandHelpKey("timeline", CommandMailHideFuture) + " in mail", "Hide future mail creates a sender rule. Your subscription stays active."},
	)
	return []shortcutHelpSection{{string(dialogUnsubscribe), entries}}
}
