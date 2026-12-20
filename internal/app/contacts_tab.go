package app

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/contacts"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// --- Contacts tab ---

// loadContacts returns a Cmd that fetches all contacts from the backend.
func (m *Model) loadContacts() tea.Cmd {
	return func() tea.Msg {
		contacts, err := m.backend.ListContacts(200, "last_seen")
		if err != nil {
			logger.Warn("loadContacts: %v", err)
			return ContactsLoadedMsg{}
		}
		return ContactsLoadedMsg{Contacts: contacts}
	}
}

// loadContactDetail returns a Cmd that fetches recent emails for the given contact.
func (m *Model) loadContactDetail(contact models.ContactData) tea.Cmd {
	return func() tea.Msg {
		emails, err := m.backend.GetContactEmails(contact.Email, 20)
		if err != nil {
			logger.Warn("loadContactDetail: %v", err)
			return ContactDetailLoadedMsg{Email: contact.Email, Err: err}
		}
		return ContactDetailLoadedMsg{Email: contact.Email, Emails: emails}
	}
}

type contactMemorySource interface {
	SearchMemories(context.Context, memory.Query) ([]memory.Memory, error)
}

func (m *Model) resetContactMemoryDossier() {
	m.contactMemoryToken++
	m.contactMemoryDossier = memory.Dossier{}
	m.contactCompanyMemoryDossier = memory.Dossier{}
	m.contactMemoryLoading = false
	m.contactMemoryError = ""
}

func (m *Model) loadContactMemoryDossier(contact models.ContactData) tea.Cmd {
	source, ok := m.backend.(contactMemorySource)
	if !ok || source == nil {
		m.resetContactMemoryDossier()
		return nil
	}
	settings := memory.DefaultSettings()
	if m.cfg != nil {
		settings = m.cfg.Memories
	}
	settings.ApplyDefaults()
	if !settings.Enabled {
		m.resetContactMemoryDossier()
		return nil
	}
	m.contactMemoryToken++
	token := m.contactMemoryToken
	m.contactMemoryDossier = memory.Dossier{}
	m.contactCompanyMemoryDossier = memory.Dossier{}
	m.contactMemoryLoading = true
	m.contactMemoryError = ""
	return func() tea.Msg {
		ctx := context.Background()
		memories, err := searchContactDossierMemories(ctx, source, contact, settings)
		companyMemories, companyErr := searchContactCompanyDossierMemories(ctx, source, contact, settings)
		if err == nil {
			err = companyErr
		}
		now := time.Now()
		dossier := memory.BuildPersonDossier(contactDossierSubject(contact), memories, settings, now)
		companyDossier := memory.BuildCompanyDossier(contactCompanyDossierSubject(contact), companyMemories, settings, now)
		return ContactMemoryDossierMsg{
			Token:          token,
			Email:          contact.Email,
			Dossier:        dossier,
			CompanyDossier: companyDossier,
			Err:            err,
		}
	}
}

func searchContactDossierMemories(ctx context.Context, source contactMemorySource, contact models.ContactData, settings memory.Settings) ([]memory.Memory, error) {
	email := strings.TrimSpace(contact.Email)
	if email == "" {
		return nil, nil
	}
	query := memory.Query{
		ParticipantEmail: email,
		MinConfidence:    settings.Thresholds.Dossier,
		Limit:            12,
	}
	results, err := source.SearchMemories(ctx, query)
	if err != nil {
		return nil, err
	}
	// Keep personal context scoped even if a source ignores the address filter.
	out := make([]memory.Memory, 0, len(results))
	for _, item := range results {
		if memory.MemoryMatches(item, query) {
			out = append(out, item)
		}
	}
	return out, nil
}

func searchContactCompanyDossierMemories(ctx context.Context, source contactMemorySource, contact models.ContactData, settings memory.Settings) ([]memory.Memory, error) {
	minConfidence := settings.Thresholds.Dossier
	limit := 12
	queries := []memory.Query{}
	if strings.TrimSpace(contact.Company) != "" {
		queries = append(queries, memory.Query{
			Company:       contact.Company,
			MinConfidence: minConfidence,
			Limit:         limit,
		})
	}
	if domain := contactEmailDomain(contact.Email); domain != "" {
		queries = append(queries, memory.Query{
			Domain:        domain,
			MinConfidence: minConfidence,
			Limit:         limit,
		})
	}
	if len(queries) == 0 {
		return nil, nil
	}
	seen := make(map[string]bool)
	out := make([]memory.Memory, 0)
	for _, query := range queries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		results, err := source.SearchMemories(ctx, query)
		if err != nil {
			return nil, err
		}
		for _, item := range results {
			key := strings.TrimSpace(item.ID)
			if key == "" {
				key = memory.DeterministicID(item)
			}
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, item)
		}
	}
	memory.SortMemoriesNewestFirst(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func contactDossierSubject(contact models.ContactData) string {
	return firstNonEmptyString(contact.DisplayName, contact.Email, contact.Company)
}

func contactCompanyDossierSubject(contact models.ContactData) string {
	return firstNonEmptyString(contact.Company, contactEmailDomain(contact.Email))
}

func contactEmailDomain(email string) string {
	if at := strings.LastIndex(email, "@"); at >= 0 && at < len(email)-1 {
		return strings.Trim(strings.ToLower(email[at+1:]), " >")
	}
	return ""
}

func (m *Model) clearContactSearch() {
	m.contactSearch, m.contactSearchMode, m.contactFilterMode = "", "", ""
	m.contactKeywordFallback = false
	m.contactsFiltered = m.contactsList
	m.contactsIdx = 0
	m.contactFocusPanel = 0
}

func (m *Model) semanticContactSearch() bool {
	return m.contactSearchMode == "semantic" || m.contactFilterMode == "semantic"
}

func (m *Model) appendContactSearch(text string) {
	text = strings.Map(func(r rune) rune {
		switch r {
		case '\n', '\t':
			return ' '
		}
		if r < 32 || (r >= 127 && r <= 159) {
			return -1
		}
		return r
	}, ansi.Strip(text))
	if m.contactSearch == "" {
		if m.contactSearchMode == "keyword" && strings.HasPrefix(text, "?") {
			m.contactSearchMode = "semantic"
			text = strings.TrimPrefix(text, "?")
		}
		if m.contactSearchMode == "semantic" {
			text = strings.TrimLeft(text, " ")
		}
	}
	m.contactSearch += text
	m.applyContactSearch()
}

// applyContactSearch keeps the requested mode even when only keyword results
// are available. Rendering the filter must never reissue a semantic query.
func (m *Model) applyContactSearch() {
	m.contactsIdx = 0
	m.contactKeywordFallback = false
	if m.contactSearch == "" {
		m.contactsFiltered = m.contactsList
		return
	}
	var out []models.ContactData
	if m.semanticContactSearch() {
		if m.classifier != nil {
			vec, embErr := ai.WithTaskKind(m.classifier, ai.TaskKindSemanticSearch).Embed(m.contactSearch)
			if embErr == nil {
				results, err := m.backend.SearchContactsSemantic(vec, 50, 0.3)
				if err != nil {
					logger.Warn("applyContactSearch semantic: %v", err)
				} else {
					for _, r := range results {
						out = append(out, r.Contact)
					}
				}
			}
		}
		m.contactKeywordFallback = len(out) == 0
	}
	if len(out) == 0 {
		q := strings.ToLower(m.contactSearch)
		for _, c := range m.contactsList {
			if strings.Contains(strings.ToLower(c.DisplayName), q) ||
				strings.Contains(strings.ToLower(c.Email), q) ||
				strings.Contains(strings.ToLower(c.Company), q) {
				out = append(out, c)
			}
		}
	}
	m.contactsFiltered = out
}

// runSingleContactEnrichment enriches one specific contact by email address.
func (m *Model) runSingleContactEnrichment(contact models.ContactData) tea.Cmd {
	mailbox, classifier := m.backend, m.classifier
	return func() tea.Msg {
		if classifier == nil {
			return ContactEnrichedMsg{Count: 0}
		}
		subjects, err := mailbox.GetRecentSubjectsByContact(contact.Email, 10)
		if err != nil {
			logger.Warn("runSingleContactEnrichment: GetRecentSubjectsByContact %s: %v", contact.Email, err)
			return ContactEnrichedMsg{Count: 0}
		}
		company, topics, err := ai.WithTaskKind(classifier, ai.TaskKindContactEnrich).EnrichContact(contact.Email, subjects)
		if err != nil {
			logger.Warn("runSingleContactEnrichment: EnrichContact %s: %v", contact.Email, err)
			return ContactEnrichedMsg{Count: 0}
		}
		if err := mailbox.UpdateContactEnrichment(contact.Email, company, topics); err != nil {
			logger.Warn("runSingleContactEnrichment: UpdateContactEnrichment %s: %v", contact.Email, err)
			return ContactEnrichedMsg{Count: 0}
		}
		return ContactEnrichedMsg{Count: 1}
	}
}

var importAppleContactsFromSystem = contacts.ImportFromAppleContacts

func (m *Model) importAppleContacts() tea.Cmd {
	return func() tea.Msg {
		// Contacts.framework is scoped to the OS user, even when HOME is isolated.
		if m.demoMode || os.Getenv("HERALD_DISABLE_APPLE_CONTACTS") == "1" {
			return AppleContactsImportedMsg{Count: 0}
		}
		addrs, err := importAppleContactsFromSystem()
		if err != nil || len(addrs) == 0 {
			return AppleContactsImportedMsg{Count: 0}
		}
		if err := m.backend.UpsertContacts(addrs, "from"); err != nil {
			logger.Warn("Apple Contacts import: %v", err)
			return AppleContactsImportedMsg{Count: 0}
		}
		return AppleContactsImportedMsg{Count: len(addrs)}
	}
}

// Show the familiar Tab alias alongside the preferred key only while bound.
func (m *Model) contactsPaneKeys(command string, style keyDisplayStyle) string {
	primary := m.commandKey("contacts", command)
	alias := "tab"
	if command == CommandPanePrev {
		alias = "shift+tab"
	}
	keys := displayShortcutKey(primary, style)
	if cmd, ok := m.keyboard.Resolve("contacts", keyboardModeNormal, alias); ok && cmd == command && alias != primary {
		keys = displayShortcutKey(alias, style) + "/" + keys
	}
	return keys
}

func (m *Model) focusContactPane(panel int) {
	if m.contactDetail == nil || m.contactPreviewEmail != nil {
		return
	}
	m.clearPreviewSelection()
	m.contactFocusPanel = panel
}

func (m *Model) cancelContactPreview() {
	if m.contactPreviewCancel != nil {
		m.contactPreviewCancel()
		m.contactPreviewCancel = nil
	}
}

func (m *Model) closeContactDetail() {
	m.clearPreviewSelection()
	m.contactFocusPanel = 0
	m.contactDetail = nil
	m.contactDetailEmails = nil
	m.contactDetailNotice = ""
	m.contactDetailIdx = 0
	m.resetContactMemoryDossier()
}

func (m *Model) closeContactPreview() {
	m.cancelContactPreview()
	m.contactPreviewEmail = nil
	m.contactPreviewBody = nil
	m.contactPreviewLoading = false
	m.contactPreviewScroll = 0
	m.clearPreviewSelection()
}

// handleContactsKey handles key events for the Contacts tab.
func (m *Model) handleContactsKey(msg tea.KeyPressMsg) (*Model, tea.Cmd) {
	if m.contactSearchMode != "" {
		switch msg.String() {
		case "esc":
			m.clearContactSearch()
		case "backspace", "ctrl+h":
			runes := []rune(m.contactSearch)
			if len(runes) > 0 {
				m.contactSearch = string(runes[:len(runes)-1])
			} else {
				m.contactSearchMode = "keyword"
			}
			m.applyContactSearch()
		case "enter":
			if m.contactSearch == "" {
				m.clearContactSearch()
			} else {
				m.contactFilterMode = m.contactSearchMode
				m.contactSearchMode = ""
			}
		default:
			if msg.Text != "" && msg.Mod&(tea.ModCtrl|tea.ModAlt|tea.ModSuper|tea.ModMeta) == 0 {
				m.appendContactSearch(msg.Text)
			}
		}
		return m, nil
	}

	key := shortcutKey(msg)
	command, hasCommand := m.scopedCommand("contacts", key)
	if m.contactPreviewEmail != nil {
		switch {
		case command == CommandBrowseBack:
			if m.previewSelection.activeOn(previewSelectionContacts) {
				m.clearPreviewSelection()
				return m, nil
			}
			m.closeContactPreview()
			return m, nil
		case command == CommandAttachmentsToggle:
			if m.contactsHasAttachments() {
				return m, m.toggleAttachmentLayout()
			}
			return m, nil
		case command == CommandAttachmentPrev, command == CommandAttachmentNext, command == CommandAttachmentSave:
			if !m.contactsHasAttachments() {
				return m, nil
			}
			files := &m.contactFiles
			switch command {
			case CommandAttachmentPrev:
				files.selectedAttachment = max(0, files.selectedAttachment-1)
			case CommandAttachmentNext:
				files.selectedAttachment = min(len(m.contactPreviewBody.Attachments)-1, files.selectedAttachment+1)
			case CommandAttachmentSave:
				files.openSave(m.contactPreviewEmail, m.contactPreviewBody)
			}
			return m, nil
		case key == "v":
			m.togglePreviewSelectionForSurface(previewSelectionContacts)
			return m, nil
		case hasCommand && command == CommandPaneLeft:
			if m.previewSelection.activeOn(previewSelectionContacts) {
				m.moveActivePreviewSelection(0, -1)
			}
			return m, nil
		case hasCommand && command == CommandPaneRight:
			if m.previewSelection.activeOn(previewSelectionContacts) {
				m.moveActivePreviewSelection(0, 1)
			}
			return m, nil
		case hasCommand && command == CommandPaneUp:
			if m.previewSelection.activeOn(previewSelectionContacts) {
				m.moveActivePreviewSelection(-1, 0)
			} else {
				m.scrollContactPreview(-1)
			}
			return m, nil
		case hasCommand && command == CommandPaneDown:
			if m.previewSelection.activeOn(previewSelectionContacts) {
				m.moveActivePreviewSelection(1, 0)
			} else {
				m.scrollContactPreview(1)
			}
			return m, nil
		case key == "y" || key == "Y":
			if cmd, handled := m.handlePreviewCopyKey(previewSelectionContacts, key); handled {
				return m, cmd
			}
			return m, nil
		case hasCommand && command == CommandPreviewPrint:
			model, cmd, _ := m.openPreviewPrintChooser(previewPrintSurfaceContacts)
			return model.(*Model), cmd
		}
	}
	switch {
	case hasCommand && command == CommandHelpSearch:
		if m.contactPreviewEmail != nil {
			m.closeContactPreview()
		}
		if m.contactDetail != nil {
			m.closeContactDetail()
		}
		m.clearContactSearch()
		m.contactSearchMode = "keyword"
	case key == "?":
		// Plain ? is reserved for global shortcut help; the app-level key
		// router handles it before Contacts sees this branch.
		return m, nil
	case command == CommandBrowseBack:
		if m.previewSelection.activeOn(previewSelectionContacts) {
			m.clearPreviewSelection()
			return m, nil
		}
		if m.contactDetail != nil {
			m.closeContactDetail()
			return m, nil
		}
		m.clearContactSearch()
	case command == CommandPaneNext || command == CommandPanePrev:
		m.cycleBrowsePanel(command == CommandPaneNext)
	case command == CommandPaneRight:
		m.focusContactPane(1)
	case command == CommandPaneLeft:
		m.focusContactPane(0)
	case key == "m":
		return m, m.toggleMouseCaptureMode()
	case key == "y" || key == "Y":
		if cmd, handled := m.handlePreviewCopyKey(previewSelectionContacts, key); handled {
			return m, cmd
		}
		return m, nil
	case hasCommand && command == CommandPaneDown:
		if m.contactFocusPanel == 0 {
			if m.contactsIdx < len(m.contactsFiltered)-1 {
				if m.contactDetail != nil {
					m.closeContactDetail()
				}
				m.contactsIdx++
			}
		} else {
			if m.contactDetailIdx < len(m.contactDetailEmails)-1 {
				m.contactDetailIdx++
			}
		}
	case hasCommand && command == CommandPaneUp:
		if m.contactFocusPanel == 0 {
			if m.contactsIdx > 0 {
				if m.contactDetail != nil {
					m.closeContactDetail()
				}
				m.contactsIdx--
			}
		} else {
			if m.contactDetailIdx > 0 {
				m.contactDetailIdx--
			}
		}
	case command == CommandContactsActivate:
		if m.contactFocusPanel == 0 {
			if len(m.contactsFiltered) > 0 && m.contactsIdx < len(m.contactsFiltered) {
				c := m.contactsFiltered[m.contactsIdx]
				m.contactDetail = &c
				m.contactDetailNotice = "Loading…"
				m.contactDetailEmails = nil
				m.contactDetailIdx = 0
				cmds := []tea.Cmd{m.loadContactDetail(c)}
				if cmd := m.loadContactMemoryDossier(c); cmd != nil {
					cmds = append(cmds, cmd)
				}
				return m, tea.Batch(cmds...)
			}
		} else {
			// Open selected email inline in the contact detail panel
			if len(m.contactDetailEmails) > 0 && m.contactDetailIdx < len(m.contactDetailEmails) {
				email := m.contactDetailEmails[m.contactDetailIdx]
				m.clearPreviewSelection()
				m.contactPreviewEmail = email
				m.contactPreviewBody = nil
				m.contactPreviewLoading = true
				m.contactPreviewScroll = 0
				m.contactFiles.selectedAttachment = 0
				return m, m.loadReaderBody(email.MessageRef(), previewSelectionContacts)
			}
		}
	case key == "e":
		var target *models.ContactData
		if m.contactFocusPanel == 1 && m.contactDetail != nil {
			target = m.contactDetail
		} else if len(m.contactsFiltered) > 0 && m.contactsIdx < len(m.contactsFiltered) {
			c := m.contactsFiltered[m.contactsIdx]
			target = &c
		}
		if target != nil {
			return m, m.runSingleContactEnrichment(*target)
		}
		return m, nil
	}
	return m, nil
}

// Keep the mode marker and the end being edited visible for long queries.
func (m *Model) contactFilterQuery(width int) string {
	prefix := m.commandHelpKey("contacts", CommandHelpSearch)
	if m.semanticContactSearch() {
		prefix += "?"
	}
	query := m.contactSearch
	if m.contactSearchMode != "" {
		query += "_"
	}
	room := width - ansi.StringWidth(prefix)
	if w := ansi.StringWidth(query); w > room && room > 1 {
		// Reserve space for the ellipsis and a double-width cluster at the cut.
		query = ansi.TruncateLeft(query, w-room+2, "…")
	}
	return truncateVisual(prefix+query, width)
}

// renderContactsTab renders the two-panel Contacts tab (left: list, right: detail).
func (m *Model) renderContactsTab(width, height int) string {
	if width < 20 {
		return "Terminal too narrow"
	}

	plan := m.buildLayoutPlan(width, height)
	leftW := plan.Contacts.ListWidth
	rightW := plan.Contacts.DetailWidth

	// plan.ContentHeight already accounts for title-row tab chrome, the content
	// separator, and status/divider/key-hint rows around the Contacts view.
	// Each panel also adds 2 border lines (top + bottom).
	contentH := plan.ContentHeight

	activeColor := m.theme.Chrome.TabActive.BackgroundColor()
	inactiveColor := m.theme.Focus.PanelBorder.ForegroundColor()

	leftBorderColor := inactiveColor
	if m.contactFocusPanel == 0 {
		leftBorderColor = activeColor
	}
	rightBorderColor := inactiveColor
	if m.contactFocusPanel == 1 {
		rightBorderColor = activeColor
	}

	makePanel := func(borderColor color.Color, w int) lipgloss.Style {
		return lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(borderColor).
			Width(w).
			Height(contentH).
			PaddingLeft(1)
	}

	// --- Left panel: contact list ---
	var leftSb strings.Builder

	filtering := m.contactSearchMode != "" || m.contactFilterMode != ""
	heading := fmt.Sprintf("Contacts (%d)", len(m.contactsFiltered))
	if filtering {
		mode := "Keyword"
		if m.semanticContactSearch() {
			mode = "Semantic"
		}
		heading = mode + " · " + countLabel(len(m.contactsFiltered), "match", "matches")
		if ansi.StringWidth(heading) > leftW-6 {
			heading = fmt.Sprintf("%s (%d)", mode, len(m.contactsFiltered))
		}
	}
	if m.contactFocusPanel == 0 {
		heading = "› " + heading
	}
	leftSb.WriteString(lipgloss.NewStyle().Bold(true).Foreground(m.theme.Chrome.TitleBar.ForegroundColor()).Render(truncateVisual(heading, leftW-4)) + "\n")
	maxRows := contentH - 3
	if filtering {
		leftSb.WriteString(m.theme.Contacts.KeywordSearch.Style().Render(m.contactFilterQuery(leftW-4)) + "\n")
		maxRows--
		if m.contactKeywordFallback {
			leftSb.WriteString(m.theme.Text.Muted.Style().Render(truncateVisual("Keyword fallback", leftW-4)) + "\n")
			maxRows--
		}
	}

	if len(m.contactsFiltered) == 0 {
		if !filtering {
			leftSb.WriteString(lipgloss.NewStyle().Foreground(m.theme.Text.Dim.ForegroundColor()).Render("  No contacts"))
		}
	} else {
		maxRows = max(1, maxRows)
		start := 0
		if m.contactsIdx >= maxRows {
			start = m.contactsIdx - maxRows + 1
		}
		end := start + maxRows
		if end > len(m.contactsFiltered) {
			end = len(m.contactsFiltered)
		}
		for i := start; i < end; i++ {
			c := m.contactsFiltered[i]

			// Bubble Tea v2/Lip Gloss v2 treat Width as the total panel width.
			// Border(2) + PaddingLeft(1) + right padding(1) leaves w-4 content cells.
			innerW := leftW - 4
			if innerW < 1 {
				innerW = 1
			}

			// Progressive column layout based on available width:
			// Wide (>=60): Name | Email | Company | Count
			// Medium (>=35): Name | Email | Count
			// Narrow (<35): Name | Count
			countW := 4
			showEmail := innerW >= 35
			showCompany := innerW >= 60

			displayName := c.DisplayName
			if displayName == "" {
				displayName = c.Email
			}
			countStr := fmt.Sprintf("%d", c.EmailCount)

			var line string
			if showCompany {
				companyW := 14
				separators := 6 // 3 x "  "
				nameW := (innerW - separators - countW - companyW) * 55 / 100
				if nameW < 8 {
					nameW = 8
				}
				emailW := innerW - separators - countW - companyW - nameW
				if emailW < 6 {
					emailW = 6
				}
				dn := ansi.Truncate(displayName, nameW, "…")
				em := ansi.Truncate(c.Email, emailW, "…")
				co := ""
				if c.Company != "" {
					co = ansi.Truncate(c.Company, companyW, "…")
				}
				dnPad := strings.Repeat(" ", nameW-ansi.StringWidth(dn))
				emPad := strings.Repeat(" ", emailW-ansi.StringWidth(em))
				coPad := strings.Repeat(" ", companyW-ansi.StringWidth(co))
				if i == m.contactsIdx {
					bg := activeColor
					ns := lipgloss.NewStyle().Foreground(m.theme.Chrome.TabActive.ForegroundColor()).Background(bg).Bold(true)
					es := m.theme.Contacts.SelectedEmail.Style().Background(bg)
					cs := m.theme.Contacts.SelectedCompany.Style().Background(bg)
					ks := lipgloss.NewStyle().Foreground(m.theme.Chrome.TabActive.ForegroundColor()).Background(bg).Bold(true)
					bs := lipgloss.NewStyle().Background(bg)
					line = ns.Render(dn) + bs.Render(dnPad+"  ") + es.Render(em) + bs.Render(emPad+"  ") + cs.Render(co) + bs.Render(coPad+"  ") + ks.Render(countStr)
				} else {
					ns := lipgloss.NewStyle().Foreground(m.theme.Text.Primary.ForegroundColor())
					es := lipgloss.NewStyle().Foreground(m.theme.Text.Muted.ForegroundColor())
					cs := m.theme.Contacts.Company.Style()
					line = ns.Render(dn) + dnPad + "  " + es.Render(em) + emPad + "  " + cs.Render(co) + coPad + "  " + ns.Render(countStr)
				}
			} else if showEmail {
				separators := 4 // 2 x "  "
				nameW := (innerW - separators - countW) * 45 / 100
				if nameW < 8 {
					nameW = 8
				}
				emailW := innerW - separators - countW - nameW
				if emailW < 6 {
					emailW = 6
				}
				dn := ansi.Truncate(displayName, nameW, "…")
				em := ansi.Truncate(c.Email, emailW, "…")
				dnPad := strings.Repeat(" ", nameW-ansi.StringWidth(dn))
				emPad := strings.Repeat(" ", emailW-ansi.StringWidth(em))
				if i == m.contactsIdx {
					bg := activeColor
					ns := lipgloss.NewStyle().Foreground(m.theme.Chrome.TabActive.ForegroundColor()).Background(bg).Bold(true)
					es := m.theme.Contacts.SelectedEmail.Style().Background(bg)
					ks := lipgloss.NewStyle().Foreground(m.theme.Chrome.TabActive.ForegroundColor()).Background(bg).Bold(true)
					bs := lipgloss.NewStyle().Background(bg)
					line = ns.Render(dn) + bs.Render(dnPad+"  ") + es.Render(em) + bs.Render(emPad+"  ") + ks.Render(countStr)
				} else {
					ns := lipgloss.NewStyle().Foreground(m.theme.Text.Primary.ForegroundColor())
					es := lipgloss.NewStyle().Foreground(m.theme.Text.Muted.ForegroundColor())
					line = ns.Render(dn) + dnPad + "  " + es.Render(em) + emPad + "  " + ns.Render(countStr)
				}
			} else {
				// Narrow: just name + count
				nameW := innerW - 2 - countW
				if nameW < 4 {
					nameW = 4
				}
				dn := ansi.Truncate(displayName, nameW, "…")
				dnPad := strings.Repeat(" ", nameW-ansi.StringWidth(dn))
				if i == m.contactsIdx {
					bg := activeColor
					s := lipgloss.NewStyle().Foreground(m.theme.Chrome.TabActive.ForegroundColor()).Background(bg).Bold(true)
					line = s.Render(dn + dnPad + "  " + countStr)
				} else {
					ns := lipgloss.NewStyle().Foreground(m.theme.Text.Primary.ForegroundColor())
					line = ns.Render(dn) + dnPad + "  " + ns.Render(countStr)
				}
			}
			leftSb.WriteString(line + "\n")
		}
	}

	leftPanel := makePanel(leftBorderColor, leftW).Render(leftSb.String())

	// --- Right panel: contact detail ---
	rightRows := m.contactsRightPanelSelectableRows(rightW, contentH)
	rightLines := renderPreviewSelectableRows(m.theme, rightRows, previewSelectionContacts, m.previewSelection, 0)
	content := strings.Join(rightLines, "\n")
	if m.contactPreviewEmail != nil {
		content = m.splitReaderText(content)
	}
	rightPanel := makePanel(rightBorderColor, rightW).Render(content)

	return lipgloss.JoinHorizontal(lipgloss.Top, leftPanel, panelGap, rightPanel)
}

func contactMemoryDossierMaxLines(contentH int) int {
	switch {
	case contentH >= 24:
		return 10
	case contentH >= 17:
		return 5
	case contentH >= 13:
		return 3
	default:
		return 0
	}
}

func (m *Model) contactMemoryDossierLines(width, maxLines int) []string {
	if maxLines <= 0 || width <= 0 {
		return nil
	}
	boldStyle := lipgloss.NewStyle().Bold(true).Foreground(m.theme.Chrome.TitleBar.ForegroundColor())
	dimStyle := lipgloss.NewStyle().Foreground(m.theme.Text.Dim.ForegroundColor())
	normalStyle := lipgloss.NewStyle().Foreground(m.theme.Text.Primary.ForegroundColor())
	if m.contactMemoryLoading {
		return []string{
			boldStyle.Render(truncateVisual("Herald Memories", width)),
			dimStyle.Render(truncateVisual("  Loading memories...", width)),
		}
	}
	if m.contactMemoryError != "" {
		return []string{
			boldStyle.Render(truncateVisual("Herald Memories", width)),
			dimStyle.Render(truncateVisual("  Memories unavailable: "+m.contactMemoryError, width)),
		}
	}
	dossier := m.contactMemoryDossier
	companyDossier := m.contactCompanyMemoryDossier
	hasPersonal := contactMemoryDossierHasContent(dossier)
	hasCompany := contactMemoryDossierHasContent(companyDossier)
	if !hasPersonal && !hasCompany {
		return nil
	}
	lines := []string{boldStyle.Render(truncateVisual("Herald Memories", width))}
	if !hasPersonal {
		lines = append(lines, dimStyle.Render(truncateVisual("  No personal evidence", width)))
	} else if dossier.RelationshipSummary != "" {
		lines = append(lines, normalStyle.Render(truncateVisual("  "+dossier.RelationshipSummary, width)))
	}
	if len(dossier.ActiveTracks) > 0 {
		lines = append(lines, dimStyle.Render(truncateVisual("  Track: "+contactTrackLine(dossier.ActiveTracks[0]), width)))
	}
	if len(dossier.OpenLoops) > 0 {
		lines = append(lines, dimStyle.Render(truncateVisual("  Open loop: "+contactMemorySummary(dossier.OpenLoops[0]), width)))
	}
	if len(dossier.VaultLinks) > 0 {
		lines = append(lines, dimStyle.Render(truncateVisual("  Vault: "+dossier.VaultLinks[0], width)))
	}
	if len(dossier.Evidence) > 0 {
		lines = append(lines, dimStyle.Render(truncateVisual("  Evidence: "+nudgeEvidenceLabel(dossier.Evidence[0]), width)))
	}
	if hasCompany {
		if companyDossier.Subject != "" {
			lines = append(lines, normalStyle.Render(truncateVisual("  Company: "+companyDossier.Subject, width)))
		}
		if len(companyDossier.ActiveTracks) > 0 {
			lines = append(lines, dimStyle.Render(truncateVisual("  Company track: "+contactTrackLine(companyDossier.ActiveTracks[0]), width)))
		}
		if len(companyDossier.VaultLinks) > 0 {
			lines = append(lines, dimStyle.Render(truncateVisual("  Company vault: "+companyDossier.VaultLinks[0], width)))
		}
		if len(companyDossier.Evidence) > 0 {
			lines = append(lines, dimStyle.Render(truncateVisual("  Company evidence: "+nudgeEvidenceLabel(companyDossier.Evidence[0]), width)))
		}
	}
	if len(lines) > maxLines {
		return lines[:maxLines]
	}
	return lines
}

func contactMemoryDossierHasContent(dossier memory.Dossier) bool {
	return strings.TrimSpace(dossier.RelationshipSummary) != "" ||
		len(dossier.RecentInteractions) > 0 ||
		len(dossier.ActiveTracks) > 0 ||
		len(dossier.OpenLoops) > 0 ||
		len(dossier.VaultLinks) > 0 ||
		len(dossier.ResearchNotes) > 0 ||
		len(dossier.Evidence) > 0
}

func contactTrackLine(track memory.Track) string {
	parts := memory.CompactStrings([]string{
		track.Topic,
		track.Status,
		firstNonEmptyString(track.Company, track.Domain),
	})
	return strings.Join(parts, " - ")
}

func contactMemorySummary(mem memory.Memory) string {
	return firstNonEmptyString(mem.Summary, mem.Claim, mem.Topic, mem.Kind)
}
