package app

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/agent"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func chatAgentAssistantContent(result agent.ChatResult, err error) string {
	if err != nil {
		return "Error: " + err.Error()
	}
	parts := make([]string, 0, 2)
	if reply := strings.TrimSpace(result.Reply); reply != "" {
		parts = append(parts, reply)
	}
	if summary := formatChatAgentSummary(result.Summary); summary != "" {
		parts = append(parts, summary)
	}
	content := strings.TrimSpace(strings.Join(parts, "\n\n"))
	if content == "" {
		return "No agent response."
	}
	return content
}

func chatCitedSources(summary *agent.EmailSummary) ([]string, map[string]int) {
	var ids []string
	numbers := make(map[string]int)
	cite := func(id string) {
		id = strings.TrimSpace(id)
		if id != "" && numbers[id] == 0 {
			ids = append(ids, id)
			numbers[id] = len(ids)
		}
	}
	for _, id := range summary.CitedIDs {
		cite(id)
	}
	for _, person := range summary.People {
		cite(person.EvidenceID)
	}
	return ids, numbers
}

func formatChatAgentSummary(summary *agent.EmailSummary) string {
	if summary == nil {
		return ""
	}
	var lines []string
	ids, numbers := chatCitedSources(summary)
	if value := strings.TrimSpace(summary.Summary); value != "" {
		lines = append(lines, "Summary: "+value)
	}
	if len(summary.People) > 0 {
		lines = append(lines, "People:")
		for _, person := range summary.People {
			label := strings.TrimSpace(person.NameOrEmail)
			if label == "" {
				continue
			}
			detail := strings.TrimSpace(person.Role)
			if source := numbers[strings.TrimSpace(person.EvidenceID)]; source != 0 {
				if detail != "" {
					detail += ", "
				}
				detail += fmt.Sprintf("[%d]", source)
			}
			if detail != "" {
				label = fmt.Sprintf("%s (%s)", label, detail)
			}
			lines = append(lines, "- "+label)
		}
	}
	if len(summary.Dates) > 0 {
		lines = append(lines, "Dates: "+strings.Join(summary.Dates, ", "))
	}
	if len(summary.ActionItems) > 0 {
		lines = append(lines, "Action items:")
		for _, item := range summary.ActionItems {
			if item = strings.TrimSpace(item); item != "" {
				lines = append(lines, "- "+item)
			}
		}
	}
	if len(summary.OpenQuestions) > 0 {
		lines = append(lines, "Open questions:")
		for _, question := range summary.OpenQuestions {
			if question = strings.TrimSpace(question); question != "" {
				lines = append(lines, "- "+question)
			}
		}
	}
	if len(ids) > 0 {
		lines = append(lines, chatSourceList(ids))
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}

func (m *Model) applyChatAgentComposeIntent(intent *agent.ComposeIntent, composeWasActive bool) {
	if intent == nil {
		return
	}
	if !composeWasActive {
		m.statusMessage = "Open Compose to review the agent draft."
		return
	}
	if subject := strings.TrimSpace(intent.SubjectSuggestion); subject != "" {
		m.composeAISubjectHint = subject
	}
	if suggestion := strings.TrimSpace(intent.BodySuggestion); suggestion != "" {
		original := m.composeBody.Value()
		m.composeAIPanel = true
		m.composeAIMenu = ""
		m.composeAIDiff = wordDiffWithTheme(m.theme, original, suggestion)
		m.composeAIOriginal = original
		m.composeAIShowOriginal = false
		m.composeAIResponse.SetValue(suggestion)
		m.composeAIResponse.MoveToBegin()
		m.composeAIInput.Blur()
		m.composeBody.Blur()
		m.composeAIResponse.Focus()
		m.statusMessage = "Agent draft is ready for review."
		m.refreshComposeLayout()
		return
	}
	if m.composeAISubjectHint != "" {
		m.statusMessage = "Agent subject suggestion is ready for review."
		m.refreshComposeLayout()
	}
}

func (m *Model) chatAgentEmailsByIDs(ids []string) []*models.EmailData {
	if len(ids) == 0 {
		return nil
	}
	byID := make(map[string]*models.EmailData)
	for _, pool := range chatAgentEmailPools(m) {
		for _, row := range pool {
			if row == nil || strings.TrimSpace(row.MessageID) == "" {
				continue
			}
			if _, exists := byID[row.MessageID]; !exists {
				byID[row.MessageID] = row
			}
		}
	}
	out := make([]*models.EmailData, 0, len(ids))
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		if email := byID[id]; email != nil {
			out = append(out, email)
		}
	}
	return out
}

func chatAgentEmailPools(m *Model) [][]*models.EmailData {
	if m == nil {
		return nil
	}
	return [][]*models.EmailData{
		m.timeline.emails,
		m.timeline.emailsCache,
		m.timeline.searchResults,
		m.timeline.chatFilteredEmails,
	}
}

func chatAgentSearchQueryForIntent(intent *agent.TimelineIntent) string {
	if intent == nil {
		return ""
	}
	query := strings.TrimSpace(intent.Query)
	if query == "" {
		return ""
	}
	switch normalizeChatAgentTimelineMode(intent.Mode) {
	case agent.TimelineModeKeyword:
		return "/k " + query
	case agent.TimelineModeSemantic:
		return "?" + query
	default:
		return query
	}
}

func chatAgentTimelineLabel(intent *agent.TimelineIntent) string {
	if intent == nil {
		return "agent results"
	}
	if label := strings.TrimSpace(intent.Label); label != "" {
		return label
	}
	if query := strings.TrimSpace(intent.Query); query != "" {
		return query
	}
	return "agent results"
}

func normalizeChatAgentTimelineMode(mode string) string {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case agent.TimelineModeExplicitIDs:
		return agent.TimelineModeExplicitIDs
	case agent.TimelineModeKeyword:
		return agent.TimelineModeKeyword
	case agent.TimelineModeSemantic:
		return agent.TimelineModeSemantic
	case agent.TimelineModeHybrid:
		return agent.TimelineModeHybrid
	default:
		return ""
	}
}

type chatMatchOrigin struct {
	tab    int
	anchor string
	// Explicit IDs only change the displayed rows. A query can also
	// temporarily replace an existing search, including its reader.
	explicit *timelineSearchOrigin
	search   *chatMatchSearch
}

// The original mailbox view and its cache remain live throughout both searches.
// Keep only the visible search state. Tokens must advance on both transitions.
type chatMatchSearch struct {
	reader      *timelineSearchOrigin
	input       string
	cursor      int
	focus       timelineSearchFocus
	results     []*models.EmailData
	query       string
	source      string
	searchError string
	scores      map[string]float64
}

func (m *Model) captureChatMatchSearch() *chatMatchSearch {
	t := &m.timeline
	return &chatMatchSearch{
		reader:      m.captureTimelineOrigin(),
		input:       t.searchInput.Value(),
		cursor:      t.searchInput.Position(),
		focus:       t.searchFocus,
		results:     slices.Clone(t.searchResults),
		query:       t.searchResultsQuery,
		source:      t.searchResultsSource,
		searchError: t.searchError,
		scores:      t.semanticScores,
	}
}

func (m *Model) restoreChatMatchSearch(saved *chatMatchSearch) {
	t := &m.timeline
	t.searchMode = true
	t.searchInput.SetValue(saved.input)
	t.searchInput.SetCursor(saved.cursor)
	t.searchFocus = saved.focus
	if t.searchFocus == timelineSearchFocusInput {
		t.searchInput.Focus()
	}
	t.searchResults = saved.results
	t.searchResultsQuery = saved.query
	t.searchResultsSource = saved.source
	t.searchError = saved.searchError
	t.semanticScores = saved.scores
	m.restoreTimelineOrigin(saved.reader)
}

// Only an explicit /matches action leaves Chat, never an asynchronous answer.
func (m *Model) viewChatMatches() tea.Cmd {
	intent := m.chatProposal
	if intent == nil {
		return nil
	}
	if m.activeTab == tabCompose {
		m.statusMessage = "Leave Compose before viewing matches."
		return nil
	}
	origin := &chatMatchOrigin{tab: m.activeTab, anchor: m.timelineSortAnchor()}
	clear := m.timelineNativeImageClearCmd()
	var cmd tea.Cmd
	switch normalizeChatAgentTimelineMode(intent.Mode) {
	case agent.TimelineModeExplicitIDs:
		emails := m.chatAgentEmailsByIDs(intent.MessageIDs)
		if len(emails) == 0 {
			m.statusMessage = "No matching emails for agent Timeline results."
			return nil
		}
		origin.explicit = m.captureTimelineOrigin()
		m.finishTimelineRangeSelection()
		m.clearTimelineQuickReply()
		m.clearTimelineFullScreen()
		m.clearTimelinePreview()
		m.timeline.chatFilterMode = true
		m.timeline.chatFilteredEmails = emails
		m.timeline.chatFilterLabel = chatAgentTimelineLabel(intent)
		m.activeTab = tabTimeline
		m.updateTimelineTable()
	case agent.TimelineModeKeyword, agent.TimelineModeSemantic, agent.TimelineModeHybrid:
		query := chatAgentSearchQueryForIntent(intent)
		if query == "" {
			m.statusMessage = "Agent Timeline search needs a query."
			return nil
		}
		if m.timeline.searchMode {
			origin.search = m.captureChatMatchSearch()
		}
		m.activeTab = tabTimeline
		m.openTimelineSearch()
		m.timeline.searchInput.SetValue(query)
		m.timeline.searchAutoFocusResults = true
		cmd = m.performSearchWithToken(query, m.timeline.searchToken)
	default:
		m.statusMessage = "Unsupported agent Timeline intent."
		return nil
	}
	m.chatProposal = nil
	m.chatMatchReturn = origin
	m.showChat = false
	m.setFocusedPanel(panelTimeline)
	m.updateTableDimensions(m.windowWidth, m.windowHeight)
	return tea.Batch(clear, cmd)
}

func (m *Model) finishChatMatches() tea.Cmd {
	origin := m.chatMatchReturn
	if m.timeline.chatFilterMode {
		m.clearTimelineChatFilter()
	}
	if origin == nil {
		return nil
	}
	m.chatMatchReturn = nil
	// A fetch initiated in the match list must not open Compose on return.
	m.timeline.replyPendingMessage = ""
	m.timeline.forwardPendingMessage = ""
	m.timeline.draftPendingMessage = ""
	if origin.explicit != nil {
		m.restoreTimelineOrigin(origin.explicit)
	}
	m.restoreTimelineSortAnchor(origin.anchor)
	var cmd tea.Cmd
	if reader := m.timeline.selectedEmail; reader != nil {
		if !m.checkTimelineReaderTarget(m.currentTimelineRowEmail()) {
			// A refresh or deletion removed the original row while viewing matches.
			m.clearTimelineFullScreen()
			m.clearTimelinePreview()
			m.statusMessage = "The original message is no longer in this view."
		} else if m.timeline.bodyLoading {
			// The original fetch may have completed or been cancelled while hidden.
			cmd = m.openTimelineEmail(reader)
		} else {
			cmd = m.loadTimelineThreadMemoryDossier(reader)
		}
	}
	m.activeTab = origin.tab
	// Restore the requested focus even when narrow. Layout already suspends
	// Chat until it fits and respects navigation in the exposed workspace.
	m.showChat = true
	m.setFocusedPanel(panelChat)
	m.updateTableDimensions(m.windowWidth, m.windowHeight)
	return cmd
}

// Source details stay local and are never added to the provider's chat history.
type chatSourceView struct {
	ids      []string
	claim    string
	sourceID models.SourceID
	text     string
	index    int
	source   mailCitation
	returnTo *chatPosition
}

func chatSourceList(ids []string) string {
	lines := []string{"Sources:"}
	for i, id := range ids {
		lines = append(lines, fmt.Sprintf("[%d] %s", i+1, id))
	}
	return strings.Join(lines, "\n")
}

func (m *Model) openChatSources() {
	if len(m.chatCitations) == 0 {
		return
	}
	// A follow-up can fail or finish while the user is inspecting evidence.
	// Keep the claim, message IDs and account from the same successful turn.
	claim := ""
	if m.chatCitedTurn < len(m.chatMessages) {
		claim = strings.TrimSpace(strings.TrimSuffix(m.chatMessages[m.chatCitedTurn].Content, chatSourceList(m.chatCitations)))
	}
	m.chatSourceView = &chatSourceView{ids: m.chatCitations, claim: claim, sourceID: m.chatSourceID, returnTo: m.chatAnchor}
	m.selectChatSource(0)
}

func (m *Model) selectChatSource(index int) {
	v := m.chatSourceView
	v.index = min(max(0, index), len(v.ids)-1)
	ref := models.MessageRef{MessageID: v.ids[v.index]}
	if v.sourceID != backend.AllAccountsSourceID {
		ref.SourceID = v.sourceID
	}
	v.source = m.resolveCitation(ref)
	lines := []string{}
	if mail := v.source.known; mail != nil {
		lines = append(lines, firstNonEmptyString(mail.Subject, "(no subject)"), mail.Sender)
		if !mail.Date.IsZero() {
			lines = append(lines, mail.Date.Format("2006-01-02"))
		}
	} else if v.source.ambiguous {
		lines = append(lines, "Ambiguous account or message ID")
	} else {
		lines = append(lines, "Not loaded · Locate to check")
	}
	lines = append(lines, v.source.label, "", "Claim", v.claim)
	v.text = strings.Join(lines, "\n")
	m.chatAnchor = &chatPosition{}
	m.chatWrappedLines = nil
}
