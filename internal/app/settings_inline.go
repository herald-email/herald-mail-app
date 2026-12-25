package app

import (
	"crypto/rand"
	"fmt"
	"math"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
)

// Each row owns a proposed scalar. Reverting a row removes that change
// completely, including any legacy fields that differ from their defaults.
type inlineEdit struct {
	value, review, choice string
	keyEndpoint           string // Bind a replacement credential to the endpoint visible when entered.
	number                int
	allow                 bool
	section               settingsPanelSection
}

type inlineDraft struct {
	edits                 map[string]*inlineEdit
	scroll                int
	reviewing, discarding bool
}

func (n *settingsMenu) changeFor(kind string) *inlineEdit {
	if n.pending == nil {
		return nil
	}
	return n.pending.edits[kind]
}

func (n *settingsMenu) undo(kind string) {
	d := n.pending
	if d == nil {
		return
	}
	delete(d.edits, kind)
	if kind == "ai" && (!n.ai || n.recipientsChanged()) {
		delete(d.edits, "background")
	}
	d.scroll = 0
	if len(d.edits) == 0 {
		n.pending = nil
	}
}

func (n *settingsMenu) aiEnabled() bool {
	if d := n.changeFor("ai"); d != nil {
		return d.allow
	}
	return n.ai && !n.recipientsChanged()
}

func cachePolicyLabel(policy string) string {
	switch policy {
	case config.CacheStoragePolicyLightweight:
		return "Previews"
	case config.CacheStoragePolicyPreserveAll:
		return "Full archive"
	default:
		return "Bodies only"
	}
}

func setPanelSharing(cfg *config.Config, kind string, allow bool) {
	cfg.Sharing.Revision = rand.Text()
	switch kind {
	case "ai":
		cfg.Sharing.AI, cfg.Sharing.Background = "", ""
		if allow && cfg.AI.Provider != "disabled" && cfg.ValidateAIRecipients() == nil {
			cfg.Sharing.AI = cfg.SharingFingerprint("ai")
		}
	case "background":
		cfg.Sharing.Background = ""
		if allow && cfg.CheckSharing("ai") == nil {
			cfg.Sharing.Background = cfg.SharingFingerprint("background")
		}
	case "mcp":
		cfg.SetMCPSharing(allow)
	}
}

func (r settingsValue) isSwitch() bool {
	switch r.inline {
	case "ai", "background", "mcp", "idle", "memories", "obsidian":
		return true
	}
	return false
}

func (s *Settings) adjustInline(row settingsValue, code rune) {
	n := &s.menu
	d := n.changeFor(row.inline)
	if d == nil {
		d = &inlineEdit{value: row.value, section: n.matches()[n.cursor].section}
	}
	if row.inline == "embedProvider" {
		choice := config.EmbeddingProviderOpenAI
		if s.inlineEmbeddingProvider() == choice {
			choice = config.EmbeddingProviderOllama
		}
		s.switchProvider(row, choice)
		return
	}
	if row.inline == "provider" {
		if code != tea.KeySpace {
			// Read both role bindings before replacing the active provider.
			next := *d
			s.stepInline(&next, row.inline, code)
			s.switchProvider(row, next.choice)
		}
		return
	}
	if row.isSwitch() {
		on := code == tea.KeyRight || code == tea.KeySpace && d.value == "Off"
		if settingSwitch(on) == row.value {
			n.undo(row.inline)
			return
		}
		if !s.previewSwitch(d, row.inline, on) {
			return
		}
		if row.inline == "ai" && !on && !n.background {
			n.undo("background")
		}
	} else if code != tea.KeySpace {
		s.stepInline(d, row.inline, code)
	}
	n.stage(row, d)
}

func (n *settingsMenu) stage(row settingsValue, d *inlineEdit) {
	if d.value == row.value {
		n.undo(row.inline)
		return
	}
	n.put(row.inline, d)
}

func (n *settingsMenu) put(kind string, d *inlineEdit) {
	if n.pending == nil {
		n.pending = &inlineDraft{edits: make(map[string]*inlineEdit)}
	}
	n.pending.edits[kind] = d
	n.pending.scroll = 0
}

func (s *Settings) previewSwitch(d *inlineEdit, kind string, on bool) bool {
	d.value = settingSwitch(on)
	switch kind {
	case "idle":
		d.review = "Restart Herald to use the new sync preference."
	case "ai", "background", "mcp":
		if on && kind != "mcp" && s.inlineProvider() == aiProviderDisabled {
			s.panelStatus = "Choose a provider first."
			return false
		}
		if on && kind == "background" && !s.menu.aiEnabled() {
			s.panelStatus = "Turn on AI sharing first."
			return false
		}
		d.allow = on
		if on {
			cfg := s.providerConfig()
			s.applyConnections(&cfg)
			if kind != "mcp" {
				if err := cfg.ValidateAIRecipients(); err != nil {
					s.panelStatus = err.Error()
					return false
				}
			}
			switch kind {
			case "mcp":
				d.review = "Attached MCP clients can read cached mail, history, contacts, calendars and memories across all accounts and forward results to their AI providers. Actions require separate permission and local approval."
			case "ai":
				d.review = "Share mail, attachments, contacts, calendars and prompts across all accounts with\n" + cfg.SharingRecipientOrigins() + "\nAccounts — " + cfg.SharingAccounts()
			case "background":
				d.review = "Automatically index and classify mail and enrich contacts across all accounts with\n" + cfg.SharingRecipientOrigins() + "\nAccounts — " + cfg.SharingAccounts()
			}
		} else if kind == "ai" {
			d.review = "Turning off AI sharing also stops background AI."
		}
	}
	return true
}

func (s *Settings) stepInline(d *inlineEdit, kind string, code rune) {
	cfg := s.cfg
	delta := 1
	if code == tea.KeyLeft {
		delta = -1
	}
	// Read the live choice only for the first keypress. Subsequent steps
	// start at the preview, including when a config field had no value.
	step := func(initial string, options []huh.Option[string]) string {
		current := firstNonEmptyString(d.choice, initial)
		if len(options) == 0 {
			return current
		}
		for i, opt := range options {
			if current == opt.Value {
				return options[(i+delta+len(options))%len(options)].Value
			}
		}
		if delta < 0 {
			return options[len(options)-1].Value
		}
		return options[0].Value
	}
	switch kind {
	case "provider":
		d.choice = step(configAIProvider(s.aiProvider), huh.NewOptions("ollama", "openai", "claude", aiProviderDisabled))
	case "reasoning":
		d.choice = step(s.agentReasoningEffort, settingsReasoningOptions())
		d.value = d.choice
	case "poll":
		seconds := cfg.Sync.Interval
		if s.menu.changeFor(kind) != nil {
			seconds = d.number * 60
		}
		if seconds <= 0 {
			seconds = 60
		}
		minutes := seconds/60 + delta
		if delta < 0 && seconds%60 != 0 {
			minutes++
		}
		minutes = max(1, minutes)
		_, ok := config.PollSeconds(minutes)
		if !ok {
			return
		}
		d.number = minutes
		d.value = fmt.Sprintf("%d min", minutes)
		d.review = "Restart Herald to use the new sync preference."
	case "cleanup":
		if s.menu.changeFor(kind) == nil {
			d.number = cfg.Cleanup.ScheduleHours
		}
		if delta > 0 && d.number == math.MaxInt {
			return
		}
		d.number = max(0, d.number+delta)
		d.value = "Off"
		if d.number > 0 {
			d.value = fmt.Sprintf("Every %d h", d.number)
		}
		d.review = "This schedule runs automatic cleanup rules."
	case "cache":
		d.choice = step(s.cacheStoragePolicy, huh.NewOptions(config.CacheStoragePolicyLightweight, config.CacheStoragePolicyNoAttachments, config.CacheStoragePolicyPreserveAll))
		d.value = cachePolicyLabel(d.choice)
		switch d.choice {
		case config.CacheStoragePolicyLightweight:
			d.review = "Saving can remove cached bodies and attachments from this device."
		case config.CacheStoragePolicyNoAttachments:
			d.review = "Keep bodies and inline previews. Cached attachments may be removed."
		case config.CacheStoragePolicyPreserveAll:
			d.review = "Keep full messages and attachments on this device."
		}
	case "cadence":
		d.choice = step(s.memoryUpdateCadence, settingsMemoryCadenceOptions())
		d.value = d.choice
	case "retention":
		days := d.number
		if s.menu.changeFor(kind) == nil {
			days = settingsParseNonNegativeIntOr(s.memoryRetentionDaysStr, 0)
		}
		if delta > 0 && days == math.MaxInt {
			return
		}
		days = max(0, days+delta)
		d.number = days
		d.value = settingsMemoryRetentionLabel(strconv.Itoa(days))
		d.review = "Shorter retention can expire older memories."
	case "calendar":
		d.choice = step(s.calendarWeekStart, huh.NewOptions(config.CalendarWeekStartMonday, config.CalendarWeekStartSunday))
		d.value = d.choice
	case "keyboard":
		options := huh.NewOptions(keyboardProfileDefault, keyboardProfileVim, keyboardProfileEmacs)
		if strings.TrimSpace(s.customKeymap) != "" {
			options = append(options, huh.NewOption("Custom", keyboardProfileCustom))
		}
		d.choice = step(s.keyboardProfile, options)
		d.value = d.choice
	case "theme":
		d.choice = step(s.themeName, settingsThemeOptions())
		d.value = themeDisplayName(d.choice)
	case "image":
		d.choice = step(s.imageStyle, settingsImageStyleOptions())
		d.value = d.choice
	}
}

// Build one config only after the requested grants have been reviewed. The
// other edits affect disjoint fields and never reissue an unchanged grant.
func (s *Settings) saveInlineDraft() tea.Cmd {
	edits := s.menu.pending.edits
	cfg := s.providerConfig()
	s.applyConnections(&cfg)
	if problem := s.connectionError(&cfg); problem != "" {
		s.menu.pending.reviewing = false
		s.menu.pending.scroll = 0
		s.panelStatus = problem
		return nil
	}
	if (edits["ai"] != nil && edits["ai"].allow || edits["background"] != nil && edits["background"].allow) && cfg.ValidateAIRecipients() != nil {
		s.menu.pending.reviewing = false
		s.panelStatus = cfg.ValidateAIRecipients().Error()
		return nil
	}
	for kind, d := range edits {
		switch kind {
		case "chat":
			switch s.inlineProvider() {
			case "openai":
				cfg.OpenAI.Model = d.choice
			case "claude", "anthropic":
				cfg.Claude.Model = d.choice
			default:
				cfg.Ollama.Model = d.choice
			}
		case "embeddings":
			cfg.Semantic.Model = d.choice
			if cfg.EffectiveEmbeddingProvider() == config.EmbeddingProviderOpenAI {
				cfg.OpenAI.EmbeddingModel = d.choice
			} else {
				cfg.Ollama.EmbeddingModel = d.choice
			}
		case "directory":
			cfg.Memories.Directory = d.choice
		case "sources":
			cfg.Memories.Sources.Folders = settingsParseCSV(d.choice, nil)
		case "vault":
			cfg.Memories.Obsidian.VaultPath = d.choice
		case "idle":
			cfg.Sync.Idle, cfg.Sync.IDLEEnabled = d.value == "On", d.value == "On"
		case "memories":
			cfg.Memories.SetEnabled(d.value == "On")
		case "obsidian":
			cfg.Memories.Obsidian.Enabled = d.value == "On"
		case "poll":
			cfg.Sync.PollIntervalMinutes = d.number
			cfg.Sync.Interval, _ = config.PollSeconds(d.number)
		case "cleanup":
			cfg.Cleanup.ScheduleHours = d.number
		case "cache":
			cfg.Cache.StoragePolicy = d.choice
		case "retention":
			cfg.Memories.UpdateRules.RetentionDays = d.number
		case "cadence":
			cfg.Memories.UpdateRules.Cadence = d.choice
		case "calendar":
			cfg.Calendar.WeekStart = d.choice
		case "keyboard":
			cfg.Keyboard.Profile = d.choice
		case "reasoning":
			cfg.AI.Agent.ReasoningEffort = d.choice
		case "theme":
			cfg.Theme.Name = d.choice
		case "image":
			cfg.Theme.ImageStyle = d.choice
		case "mcp":
			cfg.SetMCPSharing(d.allow)
		}
	}
	if ai := edits["ai"]; ai != nil {
		setPanelSharing(&cfg, "ai", ai.allow)
	}
	if bg := edits["background"]; bg != nil {
		if ai := edits["ai"]; bg.allow && ai != nil && ai.allow {
			// CheckSharing consults the old file until the atomic save completes.
			cfg.Sharing.Background = cfg.SharingFingerprint("background")
		} else {
			setPanelSharing(&cfg, "background", bg.allow)
		}
	}
	s.done = true
	validate := (edits["chat"] != nil || edits["embeddings"] != nil || s.menu.recipientsChanged()) && s.requiresOllamaModelValidation(&cfg)
	return func() tea.Msg {
		return SettingsSavedMsg{Config: &cfg, ReturnToMenu: true, Inline: true, ValidateOllamaModels: validate}
	}
}

func (d *inlineDraft) grantsAccess() bool {
	for _, edit := range d.edits {
		if edit.allow {
			return true
		}
	}
	return false
}

func (s *Settings) selectedEdit() *inlineEdit {
	n := &s.menu
	if !n.details || n.pending == nil {
		return nil
	}
	cat := n.matches()[n.cursor]
	return n.changeFor(s.savedValues(cat.section)[n.row].inline)
}

func (s *Settings) changeSummary(width int) string {
	var changes, notes []string
	edits := s.menu.pending.edits
	for _, cat := range settingsCategories {
		if !s.menu.changedSection(cat.section) {
			continue
		}
		for _, row := range s.savedValues(cat.section) {
			d := edits[row.inline]
			if d == nil {
				continue
			}
			label := row.label
			if row.inline == "mcp" {
				label = "MCP client access"
			}
			valueWidth := width
			if row.isText() {
				// Wrap long paths and model names in the scrollable review.
				valueWidth = max(width, ansi.StringWidth(row.value), ansi.StringWidth(d.value))
			}
			line := fmt.Sprintf("%-19s %s →", label, renderSettingValue(row.value, valueWidth))
			next := renderSettingValue(d.value, valueWidth)
			if row.isText() && ansi.StringWidth(line)+1+ansi.StringWidth(next) > width {
				changes = append(changes, line, next)
			} else {
				changes = append(changes, line+" "+next)
			}
			if edits["embedProvider"] != nil && (row.inline == "embeddings" || row.isEndpoint() && strings.HasPrefix(row.inline, "embed")) {
				continue // the provider warning already covers cache and permission resets
			}
			if d.review != "" && !(row.inline == "idle" && edits["poll"] != nil) {
				note := d.review
				if row.inline == "ai" && d.allow && edits["background"] != nil && edits["background"].allow {
					note = "Share mail, attachments, contacts, calendars and prompts across all accounts."
				}
				notes = append(notes, ansi.Strip(note))
			}
		}
	}
	if len(notes) > 0 {
		changes = append(changes, "")
	}
	return strings.Join(append(changes, notes...), "\n")
}

func (n *settingsMenu) changedSection(section settingsPanelSection) bool {
	if n.pending != nil {
		for _, d := range n.pending.edits {
			if d.section == section {
				return true
			}
		}
	}
	return false
}

func (s *Settings) inlineReview() ([]string, int) {
	d := s.menu.pending
	if d == nil {
		return nil, 0
	}
	layout := s.panelLayout()
	width := max(1, layout.formWidth-settingsRailSpace)
	height := max(1, layout.formHeight-4)
	var review string
	if d.reviewing {
		review = s.changeSummary(width)
		height = max(1, layout.formHeight-2)
	} else if row := s.selectedEdit(); row != nil {
		review = ansi.Strip(row.review)
	}
	if review == "" {
		return nil, 0
	}
	lines := strings.Split(ansi.Hardwrap(ansi.Wrap(review, width, ""), width, true), "\n")
	limit := max(0, len(lines)-height)
	start := min(d.scroll, limit)
	return lines[start:min(len(lines), start+height)], limit
}

// Handle draft controls before shortcuts that could leave the settings panel.
// Unconsumed movement keys continue through the normal menu navigation.
func (s *Settings) updateDraft(k tea.KeyPressMsg) (bool, tea.Cmd) {
	n := &s.menu
	d := n.pending
	save := k.Code == 's' && k.Mod == tea.ModCtrl
	enter := k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter
	if d.discarding {
		switch k.Code {
		case 'y', 'Y':
			n.pending = nil
			n.parked = nil
			s.panelStatus = "Changes discarded."
		case tea.KeyEscape, 'n', 'N':
			d.discarding = false
		}
		return true, nil
	}
	if !d.reviewing && !n.filter.Focused() && k.Code == 'r' && k.Mod == 0 {
		d.reviewing = true
		d.scroll = 0
		return true, nil
	}
	if k.Code == tea.KeyEscape {
		switch {
		case d.reviewing:
			d.reviewing = false
			d.scroll = 0
		case s.selectedEdit() != nil:
			s.panelStatus = ""
			row := s.savedValues(n.matches()[n.cursor].section)[n.row]
			if row.inline == "embedProvider" {
				s.switchProvider(row, s.linkedEmbeddingProvider())
			} else if row.inline == "provider" {
				s.switchProvider(row, configAIProvider(s.aiProvider))
			} else {
				if row.isEndpoint() {
					n.resetConsentDraft()
				}
				n.undo(row.inline)
			}
		case !n.details && !n.filter.Focused() && n.filter.Value() == "":
			d.discarding = true
		default:
			return false, nil
		}
		return true, nil
	}
	if save || enter && (n.details || d.reviewing) {
		if !d.reviewing && d.grantsAccess() && (len(d.edits) > 1 || s.selectedEdit() == nil) {
			d.reviewing = true
			d.scroll = 0
			return true, nil
		}
		_, limit := s.inlineReview()
		if d.scroll < limit {
			d.scroll++
			return true, nil
		}
		return true, s.saveInlineDraft()
	}
	if d.reviewing || n.details {
		_, limit := s.inlineReview()
		switch k.Code {
		case tea.KeyDown, tea.KeyPgDown:
			if d.scroll < limit {
				d.scroll++
				return true, nil
			}
		case tea.KeyUp, tea.KeyPgUp:
			if d.scroll > 0 {
				d.scroll--
				return true, nil
			}
		}
		if d.reviewing {
			return true, nil
		}
	}
	d.scroll = 0
	return false, nil
}

func (s *Settings) draftHelp() string {
	d := s.menu.pending
	if d.discarding {
		return "y discard all • n/esc keep editing"
	}
	if d.reviewing {
		_, limit := s.inlineReview()
		if d.scroll < limit {
			return "↑↓ review • enter more • esc back"
		}
		if d.grantsAccess() {
			return "enter allow & save all • esc back"
		}
		return "enter save all • esc back"
	}
	if !s.menu.details {
		if s.menu.filter.Focused() {
			return "↑↓ move • enter open • esc exit filter • ctrl+s save all"
		}
		back := "esc discard"
		if s.menu.filter.Value() != "" {
			back = "esc clear filter"
		}
		return "tab values • r review • ctrl+s save all • " + back
	}
	row := s.selectedEdit()
	focused, ok := s.textRow()
	if focused.action == testConnectionAction {
		return s.connectionHelp()
	}
	if ok {
		back := "esc back"
		if row != nil {
			back = "esc undo"
		}
		if focused.isModel() {
			return s.modelHelp(focused)
		}
		if focused.isAPIKey() {
			return "enter replace • ↑↓ move • r review • ctrl+s save • " + back
		}
		if d.grantsAccess() {
			return "enter edit • ↑↓ move • ctrl+s review • " + back
		}
		return "enter edit • ↑↓ move • r review • ctrl+s save all • " + back
	}
	if row != nil {
		_, limit := s.inlineReview()
		if d.scroll < limit {
			return "↑↓ review • enter more • esc cancel"
		}
	}
	action := "save all"
	if d.grantsAccess() {
		action = "review"
		if len(d.edits) == 1 && row != nil {
			action = "allow"
		}
	}
	back := "esc back"
	if row != nil {
		back = "esc cancel row"
	}
	if r, _ := s.textRow(); r.inline == "provider" || r.inline == "embedProvider" {
		return "←→ provider • r review • ctrl+s " + action + " • " + back
	}
	if len(d.edits) > 1 {
		return "tab • r review • enter " + action + " • ctrl+s " + action + " • " + back
	}
	return "↑↓ move • tab back • enter " + action + " • ctrl+s " + action + " • " + back
}

func (s *Settings) inlineHelp(row settingsValue) string {
	switch row.inline {
	case "chat", "embeddings":
		return s.modelHelp(row)
	case "openaiKey", "claudeKey", "embedOpenAIKey":
		return "↑↓ move • enter replace key • tab back"
	case "embedProvider":
		return "↑↓ move • ←→ embed provider • tab back"
	case "provider":
		return "↑↓ move • ←→ provider • enter setup • tab back"
	case "fixedEndpoint":
		return "↑↓ move • fixed endpoint • tab back"
	}
	if row.isText() {
		return "↑↓ move • enter edit text • tab back"
	}
	if row.isSwitch() {
		return "↑↓ move • ← off → on • space toggle • enter edit • tab back"
	}
	return "↑↓ move • ←→ adjust • enter edit • tab back"
}
