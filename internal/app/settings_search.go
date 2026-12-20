package app

import (
	"strings"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
)

// Keep one result per category, even if several of its controls match.
// Category names rank ahead of matches inside a category.
var settingsCategories = []struct {
	section settingsPanelSection
	title   string
	fields  []string
}{
	{settingsPanelSectionAccounts, "Accounts", []string{
		"Add account", "Add calendar", "Identities", "Display Name", "Email address",
		"IMAP Host", "IMAP Port", "SMTP Host", "SMTP Port", "Password", "Gmail OAuth",
		"App Password", "Calendar Provider", "Google Calendar identity", "CalDAV URL",
		"CalDAV Username", "CalDAV Password", "Calendar Username", "Calendar Password", "Disconnect",
	}},
	{settingsPanelSectionAI, "AI", []string{
		"AI Setup", "Chat Model", "Custom Chat Model", "Embedding Model", "Custom Embedding Model",
		"Ollama Host", "Claude API Key", "Claude Model", "OpenAI Base URL", "OpenAI API Key",
		"OpenAI Model", "Chat Reasoning Effort", "Embedding Role", "Chat Role", "Embedding Base URL",
		"OpenAI Embedding Model", "Ollama Embedding Model", "Custom Ollama Embedding Model",
		"Allow AI data sharing", "Allow background AI processing", "Allow MCP clients to read all accounts",
		"Also allow MCP actions",
	}},
	{settingsPanelSectionSync, "Sync & Cleanup", []string{
		"Poll Interval (minutes)", "Enable IMAP IDLE", "Cleanup Tools", "Offline Cache",
		"Reclaim offline cache storage", "Auto-Cleanup Schedule (hours)",
	}},
	{settingsPanelSectionMemories, "Memories", []string{
		"Herald Memories", "Memory directory", "Source folders", "Obsidian-friendly output",
		"Obsidian vault path", "Memory tasks", "Show YAML headers", "Frontmatter mode", "Link mode",
		"Tag mode", "People destination", "Companies destination", "Job search destination",
		"Projects destination", "Threads destination", "Research destination", "Daily briefing destination",
		"Inbox destination", "Automatic extraction trigger", "Prompt template inventory",
		"Low-confidence memories", "Chat retrieval threshold", "Dossier threshold", "Obsidian write threshold",
		"Compose Radar threshold", "Match threshold", "Stale after days", "Retention days",
	}},
	{settingsPanelSectionCalendar, "Calendar", []string{"Week starts on"}},
	{settingsPanelSectionKeyboard, "Keyboard", []string{"Keyboard Profile", "Custom Keymap"}},
	{settingsPanelSectionThemeSelection, "Theme Selection", []string{
		"Current Theme", "Image style", "Mail symbols and emoji", "Wide emoji in Timeline", "Install local theme YAML",
	}},
	{settingsPanelSectionThemeEditor, "Theme Editor", []string{
		"Theme Role", "Foreground", "Background", "Live preview", "Reset selected role",
		"Reset all theme overrides", "Save As New Theme",
	}},
	{settingsPanelSectionSign, "Signature", []string{"Email Signature"}},
	{settingsPanelSectionLayout, "Layout", []string{
		"Spacing (Compact, Comfortable)", "Attachments (show files, folded, expanded)",
	}},
}

// Huh's built-in Select filter searches only its visible option text.
// Keep its selection, viewport and form navigation, but own the literal
// query so the resting menu can stay short and empty matches are explicit.
type settingsMenu struct {
	*huh.Select[string]
	input       textinput.Model
	editing     bool
	panel       *Settings
	original    string
	matches     int
	layoutField int
}

func (s *Settings) newSettingsMenu() *settingsMenu {
	m := &settingsMenu{Select: huh.NewSelect[string]().Value(&s.panelMenuChoice), input: textinput.New(), panel: s}
	m.input.Prompt = "/"
	m.input.SetValue(s.panelMenuFilter)
	m.refresh(false)
	return m
}

func (m *settingsMenu) refresh(first bool) {
	q := strings.ToLower(m.input.Value())
	var categories, fields []huh.Option[string]
	m.layoutField = 0
	for _, cat := range settingsCategories {
		if strings.Contains(strings.ToLower(cat.title), q) {
			categories = append(categories, huh.NewOption(cat.title, string(cat.section)))
			continue
		}
		for i, label := range cat.fields {
			if strings.Contains(strings.ToLower(label), q) {
				fields = append(fields, huh.NewOption(cat.title+" › "+label, string(cat.section)))
				if cat.section == settingsPanelSectionLayout {
					m.layoutField = i
				}
				break
			}
		}
	}
	options := append(categories, fields...)
	m.matches = len(options)
	if m.matches == 0 {
		m.panel.panelMenuChoice = ""
		return
	}
	if first || !settingsListHasOption(options, m.panel.panelMenuChoice) {
		m.panel.panelMenuChoice = options[0].Value
	}
	m.Options(options...)
	// Huh measures the selected row against the previous viewport content.
	// Populate the new rows before scrolling a restored category into view.
	_ = m.Select.View()
	m.Height(min(len(options)+1, max(3, m.panel.formHeight()-1)))
}

func (m *settingsMenu) active() bool       { return m.editing || m.input.Value() != "" }
func (m *settingsMenu) GetFiltering() bool { return m.editing }

func (m *settingsMenu) WithWidth(width int) huh.Field {
	m.input.SetWidth(max(5, width-32))
	m.input.SetCursor(m.input.Position())
	m.Select.WithWidth(width)
	return m
}

func (m *settingsMenu) KeyBinds() []key.Binding {
	if !m.active() {
		return m.Select.KeyBinds()
	}
	esc := "clear filter"
	if m.editing && m.matches > 0 {
		esc = "apply filter"
		if m.input.Value() == "" {
			esc = "exit filter"
		}
	}
	keys := []key.Binding{key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", esc))}
	if m.matches > 0 {
		keys = append(keys, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open")))
	}
	return keys
}

func (m *settingsMenu) View() string {
	if !m.active() {
		return m.Title("Settings").Description(strings.TrimSpace(m.panel.panelStatus)).View()
	}
	header := "Filter settings · " + countLabel(m.matches, "match", "matches") + "  " + m.input.View()
	if m.matches == 0 {
		return defaultTheme.Chrome.TitleBar.Style().Render(header) + "\n\n  No matching settings"
	}
	return m.Title(header).Description("").View()
}

func (m *settingsMenu) Update(msg tea.Msg) (huh.Model, tea.Cmd) {
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.String() {
		case "/":
			if !m.editing {
				m.original = m.panel.panelMenuChoice
				m.editing = true
				return m, m.input.Focus()
			}
		case "esc":
			if m.active() {
				if !m.editing || m.matches == 0 {
					if m.matches == 0 {
						m.panel.panelMenuChoice = m.original
					}
					m.input.Reset()
					m.refresh(false)
				}
				m.editing = false
				m.input.Blur()
				return m, nil
			}
		case "enter", "up", "down":
			if m.matches == 0 {
				return m, nil
			}
			_, cmd := m.Select.Update(msg)
			return m, cmd
		}
	}
	if m.editing {
		old := m.input.Value()
		var cmd tea.Cmd
		m.input, cmd = m.input.Update(msg)
		if m.input.Value() != old {
			m.refresh(true)
		}
		return m, cmd
	}
	_, cmd := m.Select.Update(msg)
	return m, cmd
}
