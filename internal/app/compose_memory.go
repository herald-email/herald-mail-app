package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/memory"
)

const composeMemoryRadarDebounce = 350 * time.Millisecond

const (
	composeMemoryActionSource          = "source"
	composeMemoryActionInsert          = "insert"
	composeMemoryActionDismiss         = "dismiss"
	composeMemoryActionResolve         = "resolve"
	composeMemoryActionSave            = "save"
	composeMemoryActionResearchPerson  = "research_person"
	composeMemoryActionResearchCompany = "research_company"

	composeMemoryStatusLimit = 180
)

type composeMemoryBackend interface {
	BuildReplyMemoryContext(context.Context, memory.ReplyPrepQuery) (memory.ReplyPrep, error)
}

type composeMemoryDismissBackend interface {
	DismissMemoryNudge(context.Context, memory.NudgeDismissalRequest) error
}

func (m *Model) resetComposeMemoryRadar() {
	m.composeMemoryToken++
	m.composeMemoryDebounceToken++
	m.composeMemoryLoading = false
	m.composeMemoryPrep = memory.ReplyPrep{}
	m.composeMemoryIndex = 0
	m.composeMemoryReview = nil
	m.composeMemoryError = ""
}

func (m *Model) startComposeMemoryRadar() tea.Cmd {
	source, ok := m.backend.(composeMemoryBackend)
	if !ok || source == nil || !m.composeMemoryRadarEligible() {
		m.resetComposeMemoryRadar()
		return nil
	}
	query := memory.ReplyPrepQuery{
		Recipient:    strings.TrimSpace(m.composeTo.Value()),
		Subject:      strings.TrimSpace(m.composeSubject.Value()),
		DraftExcerpt: chatAgentBoundedText(m.composeBody.Value(), 1000),
		Limit:        8,
	}
	if m.replyContextEmail != nil {
		query.MessageID = m.replyContextEmail.MessageID
	}
	if query.Recipient == "" && query.Subject == "" && query.MessageID == "" {
		m.resetComposeMemoryRadar()
		return nil
	}
	m.composeMemoryToken++
	token := m.composeMemoryToken
	m.composeMemoryLoading = true
	m.composeMemoryPrep = memory.ReplyPrep{}
	m.composeMemoryError = ""
	m.refreshComposeLayout()
	return func() tea.Msg {
		prep, err := source.BuildReplyMemoryContext(context.Background(), query)
		return ComposeMemoryRadarMsg{Token: token, Prep: prep, Err: err}
	}
}

func (m *Model) composeMemoryRadarEligible() bool {
	return m.activeTab == tabCompose && m.replyContextEmail != nil
}

func (m *Model) composeMemoryRadarSignature() string {
	messageID := ""
	if m.replyContextEmail != nil {
		messageID = m.replyContextEmail.MessageID
	}
	return strings.Join([]string{
		strings.TrimSpace(m.composeTo.Value()),
		strings.TrimSpace(m.composeSubject.Value()),
		chatAgentBoundedText(m.composeBody.Value(), 1000),
		messageID,
	}, "\x1f")
}

func (m *Model) scheduleComposeMemoryRadarRefresh() tea.Cmd {
	if !m.composeMemoryRadarEligible() {
		return nil
	}
	m.composeMemoryDebounceToken++
	token := m.composeMemoryDebounceToken
	signature := m.composeMemoryRadarSignature()
	return tea.Tick(composeMemoryRadarDebounce, func(_ time.Time) tea.Msg {
		return ComposeMemoryRadarDebounceMsg{Token: token, Signature: signature}
	})
}

func (m *Model) composeMemoryRadarContextChanged(before string) bool {
	return m.composeMemoryRadarEligible() && before != m.composeMemoryRadarSignature()
}

func (m *Model) composeMemoryRadarRows() int {
	if m.composeMemoryLoading || m.composeMemoryError != "" {
		return 1
	}
	if len(m.composeMemoryPrep.Nudges) == 0 {
		return 0
	}
	if m.windowHeight > 0 && m.windowHeight <= 24 {
		return 1
	}
	return 3
}

func (m *Model) selectedComposeMemory() *memory.Nudge {
	nudges := m.composeMemoryPrep.Nudges
	if m.composeMemoryLoading || m.composeMemoryError != "" || m.composeMemoryIndex < 0 || m.composeMemoryIndex >= len(nudges) {
		return nil
	}
	return &nudges[m.composeMemoryIndex]
}

func (m *Model) composeMemoryInlinePreview(nudge memory.Nudge, width int) (string, bool) {
	line := "› Insert “" + composeMemoryInsertPhrase(nudge) + "”"
	return truncateVisual(line, width), m.composeMemoryRadarRows() > 1 && ansi.StringWidth(line) <= width
}

func (m *Model) renderComposeMemoryRadar(width int) string {
	if width <= 0 {
		return ""
	}
	dimStyle := m.theme.Compose.AIDim.Style()
	accentStyle := m.theme.Compose.Accent.Style()
	warnStyle := m.theme.Compose.StatusWarning.Style()
	if m.composeMemoryLoading {
		return dimStyle.Render(truncateVisual("Radar: checking memories...", width))
	}
	if m.composeMemoryError != "" {
		return warnStyle.Render(truncateVisual("Radar unavailable: "+m.composeMemoryError, width))
	}
	nudge := m.selectedComposeMemory()
	if nudge == nil {
		return ""
	}
	line, fits := m.composeMemoryInlinePreview(*nudge, width)
	action := "preview"
	if fits {
		action = "insert"
	}
	header := fmt.Sprintf("Radar › %d/%d  Alt+J/K select  Alt+O source  Alt+I %s", m.composeMemoryIndex+1, len(m.composeMemoryPrep.Nudges), action)
	source := firstNonEmptyString(composeMemorySourceInspectionLabel(*nudge), "no source")
	if m.composeMemoryRadarRows() == 1 {
		return accentStyle.Render(truncateVisual(header+"  "+source, width))
	}
	header += "  Alt+D dismiss  Alt+R/S resolve/save locally  Alt+P/C research intent"
	detail := "[" + source + "] " + composeMemoryOneLine(firstNonEmptyString(nudge.Why, nudge.Type))
	if state := composeMemoryActionStateLabel(nudge.ActionState); state != "" {
		detail = "(" + state + ") " + detail
	}
	return strings.Join([]string{
		accentStyle.Render(truncateVisual(header, width)),
		dimStyle.Render(truncateVisual(detail, width)),
		accentStyle.Render(line),
	}, "\n")
}

func (m *Model) performComposeMemoryRadarAction(action string) tea.Cmd {
	nudge := m.selectedComposeMemory()
	review := m.composeMemoryReview
	m.composeMemoryReview = nil
	if review != nil && review.nudge != nudge {
		m.composeStatus = "Radar changed · review the reminder again"
		m.refreshComposeLayout()
		return nil
	}
	if nudge == nil {
		m.composeStatus = "Radar has no memory nudge to act on"
		m.refreshComposeLayout()
		return nil
	}
	switch action {
	case composeMemoryActionSource:
		m.composeMemoryReview = &composeMemoryReview{nudge: nudge}
		source := composeMemorySourceInspectionLabel(*nudge)
		if source == "" {
			m.composeStatus = "Radar source unavailable for this nudge"
		} else {
			m.composeStatus = "Radar source: " + chatAgentBoundedText(source, composeMemoryStatusLimit)
		}
	case composeMemoryActionInsert:
		before := m.composeMemoryRadarSignature()
		phrase := composeMemoryInsertPhrase(*nudge)
		if phrase == "" {
			m.composeStatus = "Radar has no phrase to insert"
			break
		}
		width := m.buildLayoutPlan(m.windowWidth, m.windowHeight).Compose.BodyInnerWidth
		if _, fits := m.composeMemoryInlinePreview(*nudge, width); !fits && review == nil {
			m.composeMemoryReview = &composeMemoryReview{nudge: nudge}
			return nil
		}
		m.applyComposeAIEdit(composeMemoryAppendParagraph(m.composeBody.Value(), phrase))
		m.composeBody.CursorEnd()
		nudge.ActionState = memory.NudgeActionInserted
		m.composeStatus = "Radar phrase inserted · Ctrl+Z to undo"
		m.refreshComposeLayout()
		if m.composeMemoryRadarContextChanged(before) {
			return m.scheduleComposeMemoryRadarRefresh()
		}
	case composeMemoryActionDismiss:
		dismissed := *nudge
		i := m.composeMemoryIndex
		m.composeMemoryPrep.Nudges = slices.Delete(m.composeMemoryPrep.Nudges, i, i+1)
		m.composeMemoryIndex = max(0, min(i, len(m.composeMemoryPrep.Nudges)-1))
		m.composeStatus = "Radar nudge dismissed for this draft"
		m.refreshComposeLayout()
		return m.persistComposeMemoryDismissal(dismissed)
	case composeMemoryActionResolve:
		nudge.ActionState = memory.NudgeActionResolved
		m.composeStatus = "Radar nudge marked resolved locally"
	case composeMemoryActionSave:
		nudge.ActionState = memory.NudgeActionSaved
		m.composeStatus = "Radar nudge saved locally for review"
	case composeMemoryActionResearchPerson:
		target := composeMemoryResearchTarget("person", m.composeTo.Value(), *nudge)
		m.composeStatus = "Radar research intent recorded for person: " + target + " (Research Mode is opt-in)"
	case composeMemoryActionResearchCompany:
		target := composeMemoryResearchTarget("company", m.composeTo.Value(), *nudge)
		m.composeStatus = "Radar research intent recorded for company: " + target + " (Research Mode is opt-in)"
	default:
		m.composeStatus = "Radar action unavailable"
	}
	m.refreshComposeLayout()
	return nil
}

func (m *Model) persistComposeMemoryDismissal(nudge memory.Nudge) tea.Cmd {
	source, ok := m.backend.(composeMemoryDismissBackend)
	if !ok || source == nil {
		return nil
	}
	query := m.composeMemoryPrep.Query
	return func() tea.Msg {
		_ = source.DismissMemoryNudge(context.Background(), memory.NudgeDismissalRequest{
			Nudge:    nudge,
			Scope:    nudge.DismissalScope,
			ThreadID: firstNonEmptyString(query.MessageID, query.Subject),
			Person:   query.Recipient,
		})
		return nil
	}
}

func nudgeEvidenceLabel(evidence memory.Evidence) string {
	switch evidence.SourceType {
	case memory.SourceEmail, memory.SourceSentEmail:
		return firstNonEmptyString(evidence.MessageID, evidence.LocalID, evidence.ID)
	case memory.SourceObsidian:
		return evidence.Path
	case memory.SourceResearch:
		return evidence.URL
	default:
		return firstNonEmptyString(evidence.ID, evidence.MessageID, evidence.Path, evidence.URL)
	}
}

func composeMemoryActionStateLabel(state string) string {
	switch strings.TrimSpace(state) {
	case "", memory.NudgeActionNew:
		return ""
	case memory.NudgeActionDismissed:
		return "dismissed"
	case memory.NudgeActionInserted:
		return "inserted"
	case memory.NudgeActionResolved:
		return "resolved"
	case memory.NudgeActionSaved:
		return "saved"
	default:
		return state
	}
}

func composeMemorySourceInspectionLabel(nudge memory.Nudge) string {
	if len(nudge.Evidence) == 0 {
		return ""
	}
	evidence := nudge.Evidence[0]
	switch evidence.SourceType {
	case memory.SourceEmail:
		return composeMemoryJoinSourceParts("email", firstNonEmptyString(evidence.MessageID, evidence.LocalID, evidence.SourceID, evidence.ID), evidence.Folder)
	case memory.SourceSentEmail:
		return composeMemoryJoinSourceParts("sent email", firstNonEmptyString(evidence.MessageID, evidence.LocalID, evidence.SourceID, evidence.ID), evidence.Folder)
	case memory.SourceObsidian:
		return composeMemoryJoinSourceParts("Obsidian note", evidence.Path, evidence.ID)
	case memory.SourceResearch:
		return composeMemoryJoinSourceParts("research URL", evidence.URL, evidence.ID)
	case memory.SourceCalendar:
		return composeMemoryJoinSourceParts("calendar event", firstNonEmptyString(evidence.SourceID, evidence.ID), evidence.Date.Format("2006-01-02"))
	case memory.SourceAttachment:
		return composeMemoryJoinSourceParts("attachment", firstNonEmptyString(evidence.Path, evidence.ID, evidence.SourceID), evidence.MessageID)
	default:
		return composeMemoryJoinSourceParts(firstNonEmptyString(evidence.SourceType, "source"), firstNonEmptyString(evidence.ID, evidence.MessageID, evidence.Path, evidence.URL), evidence.Folder)
	}
}

func composeMemoryJoinSourceParts(parts ...string) string {
	kept := make([]string, 0, len(parts))
	for _, part := range parts {
		part = composeMemoryOneLine(part)
		if part != "" && part != "0001-01-01" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, " ")
}

func composeMemoryInsertPhrase(nudge memory.Nudge) string {
	phrase := firstNonEmptyString(nudge.Message, nudge.Why, nudge.Type)
	return composeMemoryOneLine(ansi.Strip(phrase))
}

func composeMemoryAppendParagraph(body, phrase string) string {
	body = strings.TrimRight(body, " \t\r\n")
	phrase = strings.TrimSpace(phrase)
	if phrase == "" {
		return body
	}
	if body == "" {
		return phrase
	}
	return body + "\n\n" + phrase
}

func composeMemoryResearchTarget(scope, recipient string, nudge memory.Nudge) string {
	recipient = composeMemoryOneLine(recipient)
	if scope == "person" && recipient != "" {
		return chatAgentBoundedText(recipient, 80)
	}
	for _, evidence := range nudge.Evidence {
		if scope == "company" {
			if target := composeMemoryDomainFromEmail(firstNonEmptyString(evidence.SourceID, evidence.ID, evidence.MessageID)); target != "" {
				return target
			}
		}
	}
	if scope == "company" {
		if target := composeMemoryDomainFromEmail(recipient); target != "" {
			return target
		}
	}
	return scope
}

func composeMemoryOneLine(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

func composeMemoryDomainFromEmail(value string) string {
	value = strings.TrimSpace(value)
	at := strings.LastIndex(value, "@")
	if at < 0 || at+1 >= len(value) {
		return ""
	}
	domain := value[at+1:]
	domain = strings.Trim(domain, " <>.,;")
	return strings.ToLower(domain)
}

// Keep the reviewed reminder pinned across an asynchronous Radar refresh.
// A replacement in the same slot must never inherit confirmation.
type composeMemoryReview struct {
	nudge  *memory.Nudge
	offset int
}

func (m *Model) composeMemoryReviewLines() (compactOverlayLayout, []string, int) {
	w, h := m.compactOverlayViewportSize()
	layout := newCompactOverlayLayoutWithMax(w, h, 96, 26)
	n := *m.composeMemoryReview.nudge
	text := fmt.Sprintf("To: %s\nWhy: %s\nSource: %s\n\nText to insert:\n%s",
		composeMemoryOneLine(m.composeTo.Value()), composeMemoryOneLine(firstNonEmptyString(n.Why, n.Type, "—")),
		firstNonEmptyString(composeMemorySourceInspectionLabel(n), "unavailable"), composeMemoryInsertPhrase(n))
	lines := strings.Split(ansi.Wrap(ansi.Strip(text), layout.contentWidth, ""), "\n")
	return layout, lines, max(1, layout.contentHeight-2)
}

func (m *Model) handleComposeMemoryReviewKey(msg tea.KeyPressMsg) tea.Cmd {
	r := m.composeMemoryReview
	switch shortcutKey(msg) {
	case "esc":
		m.composeMemoryReview = nil
	case "alt+i":
		return m.performComposeMemoryRadarAction(composeMemoryActionInsert)
	default:
		_, lines, page := m.composeMemoryReviewLines()
		switch shortcutKey(msg) {
		case "up":
			r.offset--
		case "down":
			r.offset++
		case "pgup":
			r.offset -= page
		case "pgdown":
			r.offset += page
		case "home":
			r.offset = 0
		case "end":
			r.offset = len(lines)
		}
		r.offset = max(0, min(r.offset, len(lines)-page))
	}
	return nil
}

func (m *Model) renderComposeMemoryReview() string {
	layout, lines, page := m.composeMemoryReviewLines()
	start := max(0, min(m.composeMemoryReview.offset, len(lines)-page))
	end := min(start+page, len(lines))
	accent := m.theme.Compose.Accent.Style()
	title := "Radar preview"
	if len(lines) > page {
		title += fmt.Sprintf("  Lines %d–%d of %d", start+1, end, len(lines))
	}
	rows := []string{accent.Render(title)}
	rows = append(rows, lines[start:end]...)
	rows = append(rows, accent.Render("Alt+I insert  Esc cancel  ↑/↓ scroll  PgUp/PgDn"))
	return m.renderCompactOverlayView(renderCompactOverlayBox(strings.Join(rows, "\n"), layout))
}
