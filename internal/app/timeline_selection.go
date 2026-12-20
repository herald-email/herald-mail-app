package app

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

const (
	moveSelectionNotice  = "Move needs one account"
	labelSelectionNotice = "To label one message, clear checks."
)

func (m *Model) clearSelectionNotice() {
	if m.statusMessage == moveSelectionNotice || m.statusMessage == labelSelectionNotice ||
		m.statusMessage == "Selection cleared" || strings.HasPrefix(m.statusMessage, "Search cleared · ") {
		m.statusMessage = ""
	}
}

type timelineAccountCount struct {
	label string
	count int
}

func (m *Model) selectionAccount(source models.SourceID, id models.AccountID) (backend.AccountInfo, bool) {
	for _, account := range m.accounts {
		matches := account.SourceID == source
		if source == "" {
			matches = account.AccountID == id
			if id == "" {
				matches = len(m.accounts) == 1 || account.SourceID == m.activeSourceID
			}
		}
		if matches {
			return account, true
		}
	}
	return backend.AccountInfo{}, false
}

// Matching display names need a second identifier even if only one is checked.
func (m *Model) selectionAccountName(source models.SourceID, id models.AccountID) string {
	if account, ok := m.selectionAccount(source, id); ok {
		name := switcherAccountName(account)
		for _, other := range m.accounts {
			if other.SourceID != account.SourceID && strings.EqualFold(switcherAccountName(other), name) {
				if account.Address != "" && !strings.EqualFold(account.Address, other.Address) {
					return mailHeaderText(account.Address)
				}
				return mailHeaderText(string(account.SourceID))
			}
		}
		return mailHeaderText(name)
	}
	switch {
	case id != "" && id != models.DefaultAccountID:
		return mailHeaderText(string(id))
	case source != "" && source != models.DefaultMailSourceID:
		return mailHeaderText(string(source))
	case m.hasMultipleAccounts():
		return "Unknown"
	}
	return ""
}

// Keep distinct sources separate even when addresses or display names match.
// Capture labels and counts by value so a refresh cannot rewrite an open prompt.
func (m *Model) timelineAccountCounts(emails []*models.EmailData, skipDrafts bool) []timelineAccountCount {
	type identity struct {
		source  models.SourceID
		account models.AccountID
	}
	indices := make(map[identity]int)
	var counts []timelineAccountCount
	for _, email := range emails {
		if email == nil || skipDrafts && email.IsDraft {
			continue
		}
		id := identity{email.SourceID, email.AccountID}
		if idx, ok := indices[id]; ok {
			counts[idx].count++
			continue
		}
		label := m.selectionAccountName(id.source, id.account)
		indices[id] = len(counts)
		counts = append(counts, timelineAccountCount{label, 1})
	}
	return counts
}

// Truncate long account names before counts. When even abbreviated names
// won't fit, make the number of omitted accounts explicit.
func accountCountSummary(counts []timelineAccountCount, width int) string {
	if len(counts) == 0 || len(counts) == 1 && counts[0].label == "" {
		return ""
	}
	available := width - (len(counts)-1)*3
	for _, c := range counts {
		available -= len(fmt.Sprint(c.count)) + 1
	}
	nameWidth := max(4, available/len(counts))
	parts := make([]string, 0, len(counts))
	for _, c := range counts {
		parts = append(parts, fmt.Sprintf("%s %d", truncateVisual(c.label, nameWidth), c.count))
	}
	for n := len(parts); n > 0; n-- {
		line := strings.Join(parts[:n], " · ")
		if n < len(parts) {
			line += fmt.Sprintf(" · +%d more", len(parts)-n)
		}
		if ansi.StringWidth(line) <= width {
			return line
		}
	}
	return countLabel(len(counts), "account", "accounts")
}

func (m *Model) timelineSelectionStatus(width int) string {
	selected := m.selectedTimelineEmails(true)
	if len(selected) == 0 {
		// With no checks a collapsed mixed-account row is itself a bulk target.
		if m.hasMultipleAccounts() && m.focusedPanel == panelTimeline && (!m.timeline.searchMode || m.timeline.searchFocus == timelineSearchFocusResults) {
			if row := m.currentTimelineRowEmails(); len(row) > 1 {
				if counts := m.timelineAccountCounts(row, false); len(counts) > 1 {
					return "Row · " + accountCountSummary(counts, width-6)
				}
			}
		}
		return ""
	}
	total := fmt.Sprintf("%d selected", len(selected))
	accounts := accountCountSummary(m.timelineAccountCounts(selected, false), width-len(total)-3)
	if accounts == "" {
		return countLabel(len(selected), "message selected", "messages selected")
	}
	return total + " · " + accounts
}

func (m *Model) timelineSelectionHints() string {
	back := "clear checks"
	if m.timeline.selectedEmail != nil {
		back = "close"
	} else if m.timeline.searchMode {
		back = "back to search"
	}
	selected := m.selectedTimelineEmails(true)
	segments := []string{m.timelineAction(CommandBrowseBack, back), "Space: select", m.timelineAction(CommandMailDeleteConfirm, "delete selected")}
	if eligible := m.selectedTimelineArchiveEmails(); len(eligible) > 0 {
		archive := "archive selected"
		if len(eligible) != len(selected) {
			archive = fmt.Sprintf("archive %d (skip drafts)", len(eligible))
		}
		segments = append(segments, m.timelineAction(CommandMailArchiveCurrent, archive))
		if len(eligible) == len(selected) {
			move := "move selected"
			if len(m.timelineAccountCounts(selected, false)) > 1 {
				move = "move (one account)"
			}
			segments = append(segments, m.timelineAction(CommandMailMove, move))
		}
	}
	segments = append(segments, m.timelineAction(CommandMailLabels, "label one message"))
	return joinHintSegments(segments...)
}

func (m *Model) checksAfterSearch() int {
	visible := m.timeline.emailsCache
	if visible == nil {
		visible = m.timeline.emails
	}
	n := 0
	for _, email := range visible {
		if m.timeline.selectedMessageIDs[timelineSelectionKey(email)] {
			n++
		}
	}
	return n
}

// Leaving a mailbox invalidates the search origin, in-flight responses and
// range anchor as well as the checks. A refresh of the same view keeps them.
func (m *Model) resetMailboxSelection() {
	m.chatMatchReturn = nil
	m.clearTimelineSelection()
	m.resetTimelineSearch()
	m.timeline.searchOrigin = nil
	m.timeline.emailsCache = nil
}
