package app

import "strings"

// Keep one result per category, even if several of its controls match.
// Category names rank ahead of matches inside a category.
var settingsFields = []struct {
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
		"Allow AI data sharing", "Allow background AI processing",
	}},
	{settingsPanelSectionMCP, "MCP access", []string{"Allow MCP clients to read all accounts", "Also allow MCP actions", "Enroll passkey"}},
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

func settingsFieldMatch(section settingsPanelSection, q string) (int, string) {
	if q != "" {
		for _, cat := range settingsFields {
			if cat.section == section {
				for i, label := range cat.fields {
					if strings.Contains(strings.ToLower(label), q) {
						return i, label
					}
				}
			}
		}
	}
	return 0, ""
}
