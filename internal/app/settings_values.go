package app

import (
	"fmt"
	"strings"

	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
)

// The saved value stays available while a change is previewed.
type settingsValue struct {
	label, value, help string
	action             string
	field              int
	inline             string
}

func settingSwitch(enabled bool) string {
	if enabled {
		return "On"
	}
	return "Off"
}

func renderSettingValue(value string, width int) string {
	value = ansi.Truncate(strings.Join(strings.Fields(ansi.Strip(value)), " "), width, "…")
	return settingsValueStyle(value).Render(value)
}

func providerName(name string) string {
	switch name {
	case "openai":
		return "OpenAI"
	case "claude", "anthropic":
		return "Claude"
	case "disabled":
		return "Disabled"
	default:
		return "Ollama"
	}
}

func (s *Settings) savedValues(section settingsPanelSection) []settingsValue {
	cfg := s.cfg
	var rows []settingsValue
	add := func(label, value, help, action string, field int, inline string) {
		rows = append(rows, settingsValue{label, value, help, action, field, inline})
	}
	switch section {
	case settingsPanelSectionAccounts:
		for _, account := range cfg.AccountGroups() {
			add(firstNonEmptyString(account.Address, account.AccountID), account.Capability, "Edit account and sending identities.", "account:"+account.AccountID, 0, "")
		}
		add("Add account", "", "Connect mail and calendar accounts. Edit sending identities.", settingsAccountEditAddMail, 0, "")
		add("Add calendar", "", "Connect a standalone calendar.", settingsAccountEditAddCalendar, 0, "")
	case settingsPanelSectionLayout:
		add("Spacing", s.layoutPrefs.Mode, "Compact or Comfortable.", "", 0, "")
		add("Attachments", s.layoutPrefs.Attachments, "Fold or expand the attachment list.", "", 1, "")
	case settingsPanelSectionAI:
		s.addProviderRows(add)
	case settingsPanelSectionMCP:
		add("Client access", settingSwitch(s.menu.mcp), "herald settings mcp", "", 0, "mcp")
		add("Enroll passkey", "Open", "Register 1Password or a FIDO2 security key for remote MCP in the browser.", passkeyEnrollmentAction, 0, "")
	case settingsPanelSectionSync:
		seconds := cfg.Sync.Interval
		if seconds <= 0 {
			seconds = 60
		}
		poll := fmt.Sprintf("%ds", seconds)
		if seconds%60 == 0 {
			poll = fmt.Sprintf("%d min", seconds/60)
		}
		add("Poll interval", poll, "Fallback interval when IDLE is unavailable.", "", 0, "poll")
		add("IMAP IDLE", settingSwitch(s.syncIDLE), "Use server notifications when supported.", "", 1, "idle")
		add("Offline cache", cachePolicyLabel(s.cacheStoragePolicy), "Choose which messages and attachments stay on this device.", "", 3, "cache")
		schedule := settingSwitch(false)
		if cfg.Cleanup.ScheduleHours > 0 {
			schedule = fmt.Sprintf("Every %d h", cfg.Cleanup.ScheduleHours)
		}
		add("Auto-cleanup", schedule, "Set the cleanup schedule in hours.", "", 5, "cleanup")
		add("Cleanup tools", "W  P  C", "W  Automation rules   P  Custom prompts   C  Cleanup rules", "", 2, "")
		add("Reclaim space", "Review", "Estimate removable cached data before pruning.", "", 4, "")
	case settingsPanelSectionMemories:
		add("Memories", settingSwitch(s.memoryEnabled), "Configure local memory storage and review record counts.", "", 0, "memories")
		add("Directory", s.memoryDirectory, "Change the directory for memory records.", "", 1, "directory")
		add("Sources", s.memorySourceFolders, "Choose the source folders for memories.", "", 2, "sources")
		add("Obsidian", settingSwitch(s.memoryObsidianEnabled), "Manage vault output and preview requirements.", "", 3, "obsidian")
		if s.memoryObsidianEnabled || s.menu.changeFor("obsidian") != nil || s.menu.changeFor("vault") != nil {
			add("Vault", s.memoryVaultPath, "Edit the Obsidian vault path.", "", 0, "vault")
		}
		if s.memoryObsidianEnabled {
			add("Vault options", "Configure", "Edit links, tags and destinations.", "vault", 0, "")
		}
		add("Memory tasks", fmt.Sprintf("%d of %d", len(s.memoryTaskChoices), len(settingsMemoryTaskOptions())), "Choose which tasks may use memories.", "tasks", 0, "")
		add("Extraction", settingsMemoryUpdateCadence(s.memoryUpdateCadence), "Change when records are extracted.", "extraction", 0, "cadence")
		add("Retention", settingsMemoryRetentionLabel(s.memoryRetentionDaysStr), "Edit retention and confidence thresholds.", "advanced", 0, "retention")
	case settingsPanelSectionCalendar:
		add("Week starts on", s.calendarWeekStart, "Set the first day of the week.", "", 0, "calendar")
	case settingsPanelSectionKeyboard:
		add("Profile", s.keyboardProfile, "Change shortcuts or load a custom keymap.", "", 0, "keyboard")
	case settingsPanelSectionThemeSelection:
		add("Theme", themeDisplayName(s.themeName), "Select a theme or install a local file.", "", 0, "theme")
		add("Image style", s.imageStyle, "Adjust the appearance of inline images.", "", 1, "image")
	case settingsPanelSectionThemeEditor:
		add("Color overrides", fmt.Sprintf("%d", len(s.themeOverrides)), "Edit individual colors and preview the changes.", "", 0, "")
	case settingsPanelSectionSign:
		signature := func(label, raw, action string, index int) {
			text := ansi.Strip(normalizeSignatureText(raw))
			preview := "Empty"
			if strings.TrimSpace(text) != "" {
				if action == "" {
					preview = "1 line"
					if n := strings.Count(text, "\n") + 1; n > 1 {
						preview = fmt.Sprintf("%d lines", n)
					}
				} else {
					preview = firstNonEmptyString(strings.TrimSpace(strings.TrimPrefix(text, "-- ")), text)
				}
			} else {
				text = "No default signature."
			}
			add(label, preview, text, action, index, "")
		}
		signature("Default", cfg.Compose.Signature.Text, "", 0)
		for i, source := range cfg.Sources {
			if (source.Kind == "" || source.Kind == "mail") && strings.TrimSpace(source.Compose.Signature.Text) != "" {
				signature(firstNonEmptyString(source.DisplayName, source.ID, source.AccountID, "Mail account"), source.Compose.Signature.Text, "sourceSignature", i)
			}
		}
	}
	return rows
}

func (s *Settings) renderValues(cat settingsCategory, width, height int) []string {
	rows := s.savedValues(cat.section)
	active := s.menu.details
	current := 0
	if active {
		current = min(s.menu.row, len(rows)-1)
	}
	title := defaultTheme.Setup.Title.Style().Render(cat.label)
	var review []string
	if s.menu.input == nil && s.menu.picker == nil {
		review, _ = s.inlineReview()
	}
	if active && rows[current].isModel() && s.menu.input == nil && s.menu.picker == nil {
		row := rows[current]
		if len(review) == 0 {
			detail := row.help
			if s.menu.changeFor(row.inline) != nil {
				detail = "Saved: " + ansi.Strip(row.value)
			}
			review = append(review, defaultTheme.Text.Muted.Style().Render(ansi.Truncate(detail, width, "…")))
		}
		c := s.menu.checks[row.modelRole()]
		if c != nil && c.err != nil {
			review = append([]string{settingsValueStyle("Off").Render(c.err.Error())}, review...)
		}
		review = append(review, defaultTheme.Text.Muted.Style().Render(modelTestNotice))
	}
	if active && rows[current].action == testConnectionAction {
		review = s.menu.checks.lines(width)
	}
	if s.menu.pending != nil {
		title += "  " + settingsValueStyle("Unsaved").Render(fmt.Sprintf("%d unsaved", len(s.menu.pending.edits)))
	}
	lines := []string{title}
	if s.panelStatus != "" && s.menu.picker == nil {
		lines = append(lines, wrapText(s.panelStatus, width)...)
	}
	// Prefer the complete connection list over decorative spacing when
	// two roles and their permissions just fit a standard terminal.
	if s.menu.picker == nil && height >= 9 && len(lines)+len(rows)+max(1, len(review))+2 <= height {
		lines = append(lines, "")
	}
	available := max(1, height-len(lines))
	if len(review) > 0 {
		gap := 1
		if len(rows)+len(review) >= available {
			gap = 0
		}
		available = max(1, available-len(review)-gap)
	}
	start := min(max(0, current-available/2), max(0, len(rows)-available))
	// When comparing tests, keep the other model visible if both rows
	// fit, even when a warning or error reduces the number of visible rows.
	if active && rows[current].isModel() && s.menu.checks[0] != nil && s.menu.checks[1] != nil {
		for i, row := range rows {
			if row.isModel() && i < start && current-i < available {
				start = i
			}
		}
	}
	var dropdown []string
	if s.menu.picker != nil {
		dropdown = s.renderModelPicker(width, height)
		available = max(1, available-len(dropdown))
		// Keep the provider and model anchored as the result count changes.
		start = max(0, current-min(1, available-1))
	}
	labelWidth := min(20, width/2)
	for i := start; i < min(start+available, len(rows)); i++ {
		r := rows[i]
		label := ansi.Truncate(strings.Join(strings.Fields(ansi.Strip(r.label)), " "), labelWidth-2, "…")
		left := "  " + label
		if active && current == i {
			left = defaultTheme.Focus.SelectionActive.Style().Render("› " + label)
		}
		valueWidth := width - labelWidth - 1
		var timing string
		if r.isModel() && !(s.menu.input != nil && current == i) {
			if t := s.menu.checks[r.modelRole()].timing(); t != "" && valueWidth >= ansi.StringWidth(t)+5 {
				timing = "  " + t
				valueWidth -= ansi.StringWidth(timing)
			}
		}
		value := renderSettingValue(r.value, valueWidth)
		d := s.menu.changeFor(r.inline)
		if r.inline == "background" && r.value == "On" && !s.menu.aiEnabled() && d == nil {
			d = &inlineEdit{value: "Off"}
		}
		if s.menu.input != nil && current == i {
			value = s.inlineTextView(valueWidth)
		} else if d != nil {
			next := renderSettingValue(d.value, valueWidth)
			if ansi.StringWidth(value)+3+ansi.StringWidth(next) <= valueWidth {
				value += " → " + next
			} else {
				value = next
			}
		}
		lines = append(lines, left+strings.Repeat(" ", max(1, labelWidth+1-ansi.StringWidth(left)))+value+timing)
		if i == current && dropdown != nil {
			lines = append(lines, dropdown...)
		}
	}
	if dropdown != nil {
		return lines
	}
	if len(review) > 0 {
		if len(lines)+len(review) < height {
			lines = append(lines, "")
		}
		return append(lines, review...)
	}
	help := cat.description
	if active {
		help = rows[current].help
	}
	if cat.section == settingsPanelSectionSign {
		help = rows[current].help
		if len(rows) > 1 && !active {
			help = "Account rows override the default. Tab selects a row.\n\n" + help
		}
	}
	if cat.section == settingsPanelSectionMCP && !active {
		help = "Clients can access data across all accounts.\nherald settings mcp\nRight arrow opens permissions and passkey enrollment."
	}
	if cat.section == settingsPanelSectionAI && !active {
		help = "Choose a row to edit. MCP access has its own settings."
	}
	if s.menu.input != nil {
		help = "Ctrl+U clears the field. Esc restores the previous value."
		switch row := rows[current]; {
		case row.isAPIKey():
			help = "Paste a key. Blank keeps the current key."
		case row.isEndpoint():
			help = "Enter an HTTP or HTTPS base URL without credentials or query parameters."
		case row.inline == "embeddings":
			c := s.providerConfig()
			help = providerName(c.EffectiveEmbeddingProvider()) + " embedding model. " + help
		}
	} else if active && rows[current].isText() && s.menu.changeFor(rows[current].inline) != nil {
		help = "Saved: " + ansi.Strip(rows[current].value)
	}
	if len(lines)+1 < height {
		lines = append(lines, "")
		for _, line := range wrapLines(help, width) {
			lines = append(lines, defaultTheme.Text.Muted.Style().Render(line))
		}
	}
	return lines
}

// A focused edit must not apply an AI setup preset or reissue other grants.
func (s *Settings) aiValueGroup() *huh.Group {
	var f huh.Field
	switch s.menu.edit.action {
	case "reasoning":
		f = reasoningField(&s.agentReasoningEffort)
	case "ai", "background":
		title := "Allow AI data sharing?"
		desc := "Providers can receive mail, attachments, contacts, calendars and prompts from all accounts."
		if s.menu.edit.action == "background" {
			title = "Allow background AI processing?"
			desc = "Automatically index, classify and enrich mail and contacts across all accounts."
		}
		if s.menu.currentGrant() {
			title = "Turn off " + s.menu.edit.label + "?"
			desc = "Keep on leaves your existing permission unchanged."
			if s.menu.edit.action == "ai" {
				desc += " Turning off AI also stops background AI."
			}
		}
		yes, no := "Allow", "No"
		if s.menu.currentGrant() {
			yes, no = "Turn off", "Keep on"
		}
		f = huh.NewConfirm().Title(title).Description(desc + "\n" + s.cfg.SharingRecipientOrigins()).Affirmative(yes).Negative(no).Value(&s.menu.change)
	default:
		return nil
	}
	return huh.NewGroup(f, huh.NewConfirm().Title("Save changes").Affirmative("Save").Negative("Cancel").Value(&s.saveButton)).Title("AI")
}

func (n *settingsMenu) currentGrant() bool {
	switch n.edit.action {
	case "ai":
		return n.ai
	case "background":
		return n.background
	}
	return n.mcp
}

func (s *Settings) editedAIConfig() *config.Config {
	cfg := *s.cfg
	switch s.menu.edit.action {
	case "reasoning":
		cfg.AI.Agent.ReasoningEffort = s.agentReasoningEffort
	case "ai", "background":
		if s.menu.change {
			setPanelSharing(&cfg, s.menu.edit.action, !s.menu.currentGrant())
		}
	default:
		return nil
	}
	return &cfg
}
