package app

import (
	"fmt"
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
)

// The menu is independent of the editable forms. Browsing never initializes a
// provider, validates credentials, or changes a pending permission.
type settingsCategory struct {
	section                      settingsPanelSection
	label, description, keywords string
}

var settingsCategories = []settingsCategory{
	{settingsPanelSectionAccounts, "Accounts", "Connect mail and calendar accounts. Edit sign-in details and sending identities.", "imap smtp gmail oauth password aliases caldav"},
	{settingsPanelSectionAI, "AI", "Choose chat and embedding models, then review AI and background permissions.", "test connection test models ollama openai claude embeddings embed provider embed endpoint embed api key provider endpoint api key sharing consent"},
	{settingsPanelSectionMCP, "MCP access", "Manage permissions for attached MCP clients across all accounts. AI setup is optional.", "consent sharing tools integrations passkey enrollment yubikey security key"},
	{settingsPanelSectionSync, "Sync & Cleanup", "Set the poll interval and offline cache policy. Manage automation rules, custom prompts and cleanup.", "idle storage reclaim schedule"},
	{settingsPanelSectionMemories, "Memories", "Manage memory storage, extraction tasks, retention and Obsidian export.", "vault radar"},
	{settingsPanelSectionCalendar, "Calendar", "Choose the first day of the week. To connect a calendar, open Accounts.", "monday sunday"},
	{settingsPanelSectionKeyboard, "Keyboard", "Select a shortcut profile or a custom keymap.", "bindings default vim emacs"},
	{settingsPanelSectionThemeSelection, "Theme Selection", "Choose a theme and image style, or install a local theme file.", "appearance crt yaml"},
	{settingsPanelSectionThemeEditor, "Theme Editor", "Customize foreground and background colors, reset overrides or save a new theme.", "appearance colour palette"},
	{settingsPanelSectionSign, "Signature", "Edit the default signature for outgoing messages.", "compose footer"},
	{settingsPanelSectionLayout, "Layout", "Choose spacing and attachment list behavior.", "compact comfortable folded expanded show files"},
}

type settingsMenu struct {
	rankModels          [2]bool
	comparisons         [2]map[connectionTarget]*connectionCheck
	checks              connectionChecks
	keys                huh.SelectKeyMap
	filter              textinput.Model
	cursor, row         int
	details             bool
	edit                settingsValue
	input               *textinput.Model
	passkey             *passkeySettingsFlow
	change              bool
	pending             *inlineDraft
	lookup              *modelLookup
	picker              *modelPicker
	catalogs            map[aicheck.ModelSource]aicheck.Catalog
	parked              map[string]*inlineEdit
	ai, background, mcp bool
}

func (s *Settings) initMenu() {
	s.form = nil
	s.menu = settingsMenu{
		keys:       huh.NewDefaultKeyMap().Select,
		filter:     textinput.New(),
		ai:         s.cfg.CheckSharing("ai") == nil,
		background: s.cfg.CheckSharing("background") == nil,
		mcp:        s.cfg.CheckSharing("mcp") == nil,
	}
	s.menu.filter.Prompt = "/"
	s.menu.filter.Placeholder = "Filter settings"
	s.menu.filter.SetWidth(settingsRailWidth - 3)
	s.menu.filter.CharLimit = 512
}

func (n *settingsMenu) selectCategory(section settingsPanelSection) {
	for i, item := range settingsCategories {
		if item.section == section {
			n.cursor = i
			return
		}
	}
}

func (n *settingsMenu) matches() []settingsCategory {
	q := strings.ToLower(strings.TrimSpace(n.filter.Value()))
	if q == "" {
		return settingsCategories
	}
	var labels, details []settingsCategory
	for _, cat := range settingsCategories {
		_, field := settingsFieldMatch(cat.section, q)
		if strings.Contains(strings.ToLower(cat.label), q) {
			labels = append(labels, cat)
		} else if field != "" || strings.Contains(strings.ToLower(cat.description+" "+cat.keywords), q) {
			details = append(details, cat)
		}
	}
	return append(labels, details...)
}

// Fixed settings-modal navigation. Printable keys belong to the filter while
// it has focus, including j/k and the shortcuts used by other panels.
func (s *Settings) updateMenu(msg tea.Msg) tea.Cmd {
	n := &s.menu
	items := n.matches()
	if size, ok := msg.(tea.WindowSizeMsg); ok {
		if n.pending != nil && (s.width != size.Width || s.height != size.Height) {
			n.pending.scroll = 0
		}
		s.setSize(size.Width, size.Height)
		return nil
	}
	if s.menu.passkey != nil {
		return s.updatePasskeyEnrollment(msg)
	}
	if _, ok := msg.(passkeyEnrollmentFinishedMsg); ok {
		return nil
	}
	if result, ok := msg.(connectionCheckedMsg); ok {
		return n.finishModelCheck(result)
	}
	if _, ok := msg.(tea.KeyPressMsg); ok && n.checks != (connectionChecks{}) {
		defer s.refreshChecks()
	}
	if result, ok := msg.(modelsListedMsg); ok {
		s.finishModelLookup(result)
		if n.checks != (connectionChecks{}) {
			s.refreshChecks()
		}
		return nil
	}
	if n.picker != nil {
		return s.updateModelPicker(msg)
	}
	if n.input != nil {
		return s.updateInlineText(msg)
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		row, isText := s.textRow()
		if row.action == testConnectionAction {
			switch k.Code {
			case tea.KeyEnter, tea.KeyKpEnter:
				return s.testConnections()
			case tea.KeyEscape:
				if n.checks.running() {
					n.checks.cancelRunning()
					s.panelStatus = "Test cancelled."
					return nil
				}
			case tea.KeyRight, tea.KeyLeft:
				return nil
			}
		}
		if isText && row.isModel() && (k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter) {
			return s.openModelPicker(row)
		}
		arrow := k.Code == tea.KeyLeft || k.Code == tea.KeyRight
		if n.lookup != nil {
			if arrow {
				return nil
			}
			n.lookup.cancel()
			n.lookup = nil
			s.panelStatus = ""
			if k.Code == tea.KeyEscape {
				return nil
			}
		}
		if isText && row.isModel() {
			role := row.modelRole()
			switch {
			case arrow:
				return s.browseModel(row, k.Code)
			case key.Matches(k, modelTestKey):
				return s.startModelCheck(role, s.connectionTargets()[role])
			case k.Code == tea.KeyEscape && n.checks.cancelRole(role):
				s.panelStatus = "Test cancelled."
				return nil
			}
		}
		// Enter on another text field must never commit the previous field.
		if isText && (k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter || k.Code == tea.KeyRight || k.Code == tea.KeySpace) {
			return s.startInlineText(row)
		}
		if n.pending != nil {
			if handled, cmd := s.updateDraft(k); handled {
				return cmd
			}
		}
		if n.details && len(items) > 0 {
			return s.updateValues(k, items[n.cursor])
		}
		typing := n.filter.Focused()
		keys := n.keys
		switch {
		case k.Code == tea.KeyEscape:
			switch {
			case typing:
				n.filter.Blur()
				if len(items) == 0 {
					n.filter.Reset()
				}
			case n.filter.Value() != "":
				section := items[n.cursor].section
				n.filter.Reset()
				n.selectCategory(section)
			default:
				s.done = true
				return func() tea.Msg { return SettingsCancelledMsg{} }
			}
		case k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter || (!typing && (k.Code == tea.KeyRight || k.Code == tea.KeyTab)):
			if len(items) == 0 {
				return nil
			}
			cat := items[n.cursor]
			if n.pending != nil || k.Code == tea.KeyRight || k.Code == tea.KeyTab || cat.section == settingsPanelSectionAI || cat.section == settingsPanelSectionMemories || cat.section == settingsPanelSectionSync || (cat.section == settingsPanelSectionSign && len(s.savedValues(cat.section)) > 1) {
				n.filter.Blur()
				n.details = true
				n.row = 0
				q := strings.ToLower(strings.TrimSpace(n.filter.Value()))
				if q != "" {
					for i, r := range s.savedValues(cat.section) {
						if strings.Contains(strings.ToLower(r.label), q) {
							n.row = i
							break
						}
					}
				}
				s.panelStatus = ""
				return nil
			}
			var target settingsValue
			if cat.section == settingsPanelSectionLayout {
				target.field, _ = settingsFieldMatch(cat.section, strings.ToLower(n.filter.Value()))
			}
			return s.openValue(cat, target)
		case k.Code == tea.KeyUp || (!typing && key.Matches(k, keys.Up)):
			if len(items) > 0 {
				n.cursor = (n.cursor + len(items) - 1) % len(items)
			}
		case k.Code == tea.KeyDown || (!typing && key.Matches(k, keys.Down)):
			if len(items) > 0 {
				n.cursor = (n.cursor + 1) % len(items)
			}
		case typing:
			return n.updateFilter(msg)
		case key.Matches(k, keys.Filter):
			return n.filter.Focus()
		case key.Matches(k, keys.GotoTop):
			n.cursor = 0
		case key.Matches(k, keys.GotoBottom):
			n.cursor = len(items) - 1
		case k.Code == tea.KeyPgUp || key.Matches(k, keys.HalfPageUp):
			n.cursor = max(0, n.cursor-s.menuPageSize(k))
		case k.Code == tea.KeyPgDown || key.Matches(k, keys.HalfPageDown):
			n.cursor = min(len(items)-1, n.cursor+s.menuPageSize(k))
		}
		return nil
	}
	if n.filter.Focused() {
		return n.updateFilter(msg)
	}
	return nil
}

func (s *Settings) menuPageSize(k tea.KeyPressMsg) int {
	rows := s.panelLayout().formHeight - 2
	if k.Code == tea.KeyPgUp || k.Code == tea.KeyPgDown {
		return rows
	}
	return max(1, rows/2)
}

func (n *settingsMenu) updateFilter(msg tea.Msg) tea.Cmd {
	prev := n.filter.Value()
	var cmd tea.Cmd
	n.filter, cmd = n.filter.Update(msg)
	if prev != n.filter.Value() {
		n.cursor = 0
	}
	return cmd
}

func (n *settingsMenu) restoreFocus(section settingsPanelSection, previous settingsMenu) {
	if section == settingsPanelSectionMenu && len(previous.matches()) > 0 {
		section = previous.matches()[previous.cursor].section
	}
	n.filter = previous.filter
	n.filter.Blur()
	for i, item := range n.matches() {
		if item.section == section {
			n.cursor = i
			break
		}
	}
	n.details, n.row = previous.details, previous.row
}

func (s *Settings) updateValues(k tea.KeyPressMsg, cat settingsCategory) tea.Cmd {
	n := &s.menu
	rows := s.savedValues(cat.section)
	last := len(rows) - 1
	n.row = min(n.row, last)
	s.panelStatus = ""
	row := rows[n.row]
	if row.inline == "embedProvider" && (k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter) {
		s.adjustInline(row, tea.KeyRight)
		return nil
	}
	if row.inline == "fixedEndpoint" && (k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter || k.Code == tea.KeyRight || k.Code == tea.KeyLeft || k.Code == tea.KeySpace) {
		s.panelStatus = row.help
		return nil
	}
	if row.inline != "" && !row.isText() && (k.Code == tea.KeyLeft || k.Code == tea.KeyRight || k.Code == tea.KeySpace) {
		s.adjustInline(row, k.Code)
		return nil
	}
	if n.pending != nil && k.Code == tea.KeyRight {
		s.panelStatus = "Save or discard changes before opening an editor."
		return nil
	}
	if cat.section == settingsPanelSectionSync {
		if cmd := s.settingsCleanupShortcut(k); cmd != nil {
			return cmd
		}
	}
	switch {
	case k.Code == tea.KeyEscape || k.Code == tea.KeyLeft || k.Code == tea.KeyTab:
		n.details = false
	case key.Matches(k, n.keys.Up):
		n.row = max(0, n.row-1)
	case key.Matches(k, n.keys.Down):
		n.row = min(last, n.row+1)
	case key.Matches(k, n.keys.GotoTop):
		n.row = 0
	case key.Matches(k, n.keys.GotoBottom):
		n.row = last
	case k.Code == tea.KeyPgUp:
		n.row = max(0, n.row-s.menuPageSize(k))
	case k.Code == tea.KeyPgDown:
		n.row = min(last, n.row+s.menuPageSize(k))
	case k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter || k.Code == tea.KeyRight:
		return s.openValue(cat, rows[n.row])
	case key.Matches(k, n.keys.Filter):
		n.details = false
		return n.filter.Focus()
	}
	return nil
}

func (s *Settings) openValue(cat settingsCategory, row settingsValue) tea.Cmd {
	n := &s.menu
	if row.action == passkeyEnrollmentAction {
		return s.openPasskeyEnrollment()
	}
	n.edit = row
	n.change = false
	if cat.section == settingsPanelSectionAI {
		switch row.action {
		case "ai", "background":
			if configAIProvider(s.aiProvider) == aiProviderDisabled {
				s.panelStatus = "Choose a provider first."
				return nil
			}
			if row.action == "background" && !n.ai && !n.background {
				s.panelStatus = "Turn on AI sharing first."
				return nil
			}
		}
	}
	if cat.section == settingsPanelSectionAccounts && row.action != "" {
		s.accountsMenuChoice = row.action
	}
	if cat.section == settingsPanelSectionSign {
		s.signatureText = s.cfg.Compose.Signature.Text
		if row.action == "sourceSignature" {
			s.signatureText = s.cfg.Sources[row.field].Compose.Signature.Text
			row.field = 0 // menu.edit retains the source index, the editor always starts at the text field.
		}
	}
	s.panelSection = cat.section
	s.panelStatus = ""
	n.filter.Blur()
	s.saveButton = true
	s.buildForm()
	if cat.section == settingsPanelSectionAccounts && row.action != "" && s.openSelectedAccountFromList() {
		return s.Init()
	}
	cmd := s.Init()
	for range row.field {
		s.form.NextField()
	}
	return cmd
}

const settingsRailWidth = 20
const settingsRailSpace = settingsRailWidth + 3

func (s *Settings) renderCategoryRail(height int, editing bool) string {
	items, selected := s.menu.matches(), s.menu.cursor
	title := defaultTheme.Setup.Title.Style().Render("Settings")
	if editing {
		items = settingsCategories
		active := s.panelSection
		if active == settingsPanelSectionAccount || s.isIdentitySection() {
			active = settingsPanelSectionAccounts
		}
		for i, cat := range items {
			if cat.section == active {
				selected = i
				break
			}
		}
	} else if s.menu.filter.Focused() || s.menu.filter.Value() != "" {
		title = s.menu.filter.View()
	}
	rows := []string{title}
	if height >= len(items)+3 {
		rows = append(rows, "")
	}
	visible := max(1, height-len(rows)-1)
	start := min(max(0, selected-visible/2), max(0, len(items)-visible))
	for i := start; i < min(len(items), start+visible); i++ {
		label := "  " + items[i].label
		if i == selected {
			style := defaultTheme.Focus.SelectionActive.Style()
			if editing || s.menu.details {
				style = defaultTheme.Setup.SummaryLabel.Style()
			}
			if s.menu.details && !editing {
				label = defaultTheme.Setup.Title.Style().Render("  " + items[i].label)
			} else {
				if !s.menu.changedSection(items[i].section) {
					style = style.Width(settingsRailWidth)
				}
				label = style.Render("› " + items[i].label)
			}
		}
		if s.menu.changedSection(items[i].section) {
			label += settingsValueStyle("Unsaved").Render(" •")
		}
		rows = append(rows, label)
	}
	for len(rows) < height-1 {
		rows = append(rows, "")
	}
	count := fmt.Sprintf("%d/%d", selected+1, len(items))
	if len(items) == 0 {
		count = "0/0"
	}
	if !editing && s.menu.filter.Value() != "" {
		count = fmt.Sprintf("%d matches", len(items))
		if len(items) == 1 {
			count = "1 match"
		}
	}
	rows = append(rows, defaultTheme.Text.Muted.Style().Render(count))
	return lipgloss.NewStyle().Width(settingsRailWidth).PaddingRight(1).BorderRight(true).
		BorderStyle(lipgloss.NormalBorder()).BorderForeground(defaultTheme.Setup.Border.ForegroundColor()).
		Render(strings.Join(rows, "\n"))
}

func (s *Settings) renderMenu() string {
	layout := s.panelLayout()
	width, height := layout.formWidth-settingsRailSpace, layout.formHeight
	items := s.menu.matches()
	lines := []string{defaultTheme.Setup.Title.Style().Render("No matching settings"), ""}
	if s.menu.passkey != nil {
		lines = s.renderPasskeyEnrollment(width)
	} else if d := s.menu.pending; d != nil && d.discarding {
		lines = []string{defaultTheme.Setup.Title.Style().Render("Discard changes?"), "", fmt.Sprintf("%d unsaved changes", len(d.edits)), "", "Y  Discard all", "N  Keep editing"}
	} else if d != nil && d.reviewing {
		lines = []string{defaultTheme.Setup.Title.Style().Render("Review changes"), ""}
		review, _ := s.inlineReview()
		lines = append(lines, review...)
	} else if len(items) > 0 {
		lines = s.renderValues(items[s.menu.cursor], width, height)
	} else {
		lines = append(lines, wrapText("Edit the filter or press Esc to clear it.", width)...)
	}
	detail := lipgloss.NewStyle().Width(width).Height(height).Render(strings.Join(lines[:min(height, len(lines))], "\n"))
	body := lipgloss.JoinHorizontal(lipgloss.Top, s.renderCategoryRail(height, false), " ", detail)
	help := "↑ up • ↓ down • → values • enter open • / filter • esc exit"
	if layout.formWidth < 60 {
		help = "↑↓ move • → values • / filter • enter open • esc exit"
	}
	switch {
	case s.menu.passkey != nil:
		help = "enter enroll • esc cancel"
		if s.menu.passkey.running {
			help = "esc cancel enrollment"
		}
	case s.menu.picker != nil:
		help = s.menu.picker.help()
	case s.menu.lookup != nil:
		help = "esc cancel lookup • enter search • ↑↓ move"
	case s.menu.input != nil:
		help = inlineTextHelp
	case s.menu.pending != nil:
		help = s.draftHelp()
	case s.menu.details:
		help = s.valueHelp()
	case len(items) == 1 && s.menu.filter.Focused():
		help = "enter open • esc exit filter"
	case len(items) == 1 && s.menu.filter.Value() != "":
		help = "enter open • esc clear filter"
	case len(items) == 0:
		help = "esc exit filter"
	case s.menu.filter.Focused():
		help = "↑ up • ↓ down • enter open • esc exit filter"
	case s.menu.filter.Value() != "":
		help = "↑ up • ↓ down • enter open • esc clear filter"
	}
	divider := defaultTheme.Setup.Border.Style().Render(strings.Repeat("─", layout.formWidth))
	return s.framePanel(body + "\n" + divider + "\n" + defaultTheme.Chrome.FormHelp.Style().Render(ansi.Truncate(help, layout.formWidth, "")))
}

func (s *Settings) valueHelp() string {
	cat := s.menu.matches()[s.menu.cursor]
	rows := s.savedValues(cat.section)
	if row := rows[min(s.menu.row, len(rows)-1)]; row.action == testConnectionAction {
		return s.connectionHelp()
	} else if row.inline != "" {
		return s.inlineHelp(row)
	}
	return "↑↓ move • enter edit • tab categories • esc back"
}
