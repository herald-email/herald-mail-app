package app

import (
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const inlineTextHelp = "enter stage • ↑↓ stage & move • ctrl+s save all • esc cancel"

func (r settingsValue) isText() bool {
	if r.isEndpoint() || r.isAPIKey() {
		return true
	}
	switch r.inline {
	case "chat", "embeddings", "directory", "sources", "vault":
		return true
	}
	return false
}

// Start from the raw editable value, excluding display labels and saved secrets.
func (s *Settings) startInlineText(row settingsValue) tea.Cmd {
	value := row.value
	if row.inline == "embeddings" {
		c := s.providerConfig()
		value = c.EffectiveEmbeddingModel()
	}
	if d := s.menu.changeFor(row.inline); d != nil {
		value = d.choice
	}
	input := textinput.New()
	input.Prompt = ""
	if row.isAPIKey() {
		// Never prefill a saved or staged secret. Blank keeps it unchanged.
		value = ""
		input.EchoMode = textinput.EchoPassword
		input.EchoCharacter = '•'
		input.Placeholder = "New key"
	} else if row.isEndpoint() && (value == "Hidden URL" || strings.HasSuffix(value, "/…")) {
		value = ""
	}
	styles := input.Styles()
	styles.Cursor.Blink = false
	styles.Focused.Text = settingsValueStyle("").Underline(true)
	input.SetStyles(styles)
	input.SetValue(ansi.Strip(value))
	input.CursorEnd()
	s.menu.input = &input
	s.menu.edit = row
	s.panelStatus = ""
	return input.Focus()
}

func (s *Settings) inlineTextView(width int) string {
	input := *s.menu.input
	input.SetWidth(max(1, width-1))
	input.SetCursor(input.Position())
	return ansi.Truncate(input.View(), width, "")
}

func (s *Settings) stageInlineText() bool {
	n := &s.menu
	row := n.edit
	value := strings.TrimSpace(n.input.Value())
	if row.inline == "sources" {
		value = strings.Join(settingsParseCSV(value, nil), ", ")
	}
	if row.isAPIKey() && value == "" {
		n.input = nil
		s.panelStatus = ""
		return true
	}
	if value == "" && row.inline != "vault" {
		s.panelStatus = row.label + " is required."
		return false
	}
	d := &inlineEdit{value: value, choice: value, section: n.matches()[n.cursor].section}
	switch {
	case row.isAPIKey():
		d.value = "Replaced"
		if row.inline == "openaiKey" || row.inline == "embedOpenAIKey" {
			c := s.providerConfig()
			s.applyConnections(&c)
			d.keyEndpoint = firstNonEmptyString(c.OpenAI.BaseURL, defaultOpenAIBaseURL)
			if row.inline == "embedOpenAIKey" {
				d.keyEndpoint = c.EmbeddingEndpoint()
			}
		}
		if row.inline == "openaiKey" && value == s.cfg.OpenAI.APIKey && !s.needsOpenAIKey() ||
			row.inline == "claudeKey" && value == s.cfg.Claude.APIKey {
			n.undo(row.inline)
		} else {
			n.put(row.inline, d)
		}
	case row.isEndpoint():
		if _, ok := endpointURL(value); !ok {
			s.panelStatus = "Use an HTTP(S) URL without credentials, query or fragment."
			return false
		}
		original := firstNonEmptyString(s.cfg.OpenAI.BaseURL, defaultOpenAIBaseURL)
		switch row.inline {
		case "ollamaEndpoint":
			original = firstNonEmptyString(s.cfg.Ollama.Host, defaultOllamaHost)
		case "embedOpenAIEndpoint", "embedOllamaEndpoint":
			c := s.providerConfig()
			s.applyChatConnections(&c)
			original = firstNonEmptyString(c.EmbeddingEndpoint(), defaultOllamaHost)
		}
		previous := original
		if old := n.changeFor(row.inline); old != nil {
			previous = old.choice
		}
		if value != previous {
			n.resetConsentDraft()
			if value == original {
				n.undo(row.inline)
			} else {
				d.value = endpointLabel(value)
				d.review = "Changing the endpoint resets AI and background consent."
				n.put(row.inline, d)
			}
		}
	case row.isModel():
		s.stageModel(row, value)
	default:
		n.stage(row, d)
	}
	n.input = nil
	s.panelStatus = ""
	return true
}

func (s *Settings) updateInlineText(msg tea.Msg) tea.Cmd {
	n := &s.menu
	if k, ok := msg.(tea.KeyPressMsg); ok {
		s.panelStatus = ""
		save := k.Code == 's' && k.Mod == tea.ModCtrl
		switch {
		case k.Code == tea.KeyEscape:
			n.input = nil
			return nil
		case save || k.Code == tea.KeyEnter || k.Code == tea.KeyKpEnter || k.Code == tea.KeyTab || k.Code == tea.KeyDown || k.Code == tea.KeyUp:
			if !s.stageInlineText() {
				return nil
			}
			if save {
				if n.pending == nil {
					s.panelStatus = "No changes."
					return nil
				}
				_, cmd := s.updateDraft(k)
				return cmd
			}
			if k.Code == tea.KeyUp || k.Code == tea.KeyDown || k.Code == tea.KeyTab {
				return s.updateValues(k, n.matches()[n.cursor])
			}
			return nil
		}
	}
	updated, cmd := n.input.Update(msg)
	*n.input = updated
	return cmd
}

func (s *Settings) textRow() (settingsValue, bool) {
	n := &s.menu
	if !n.details || n.pending != nil && (n.pending.reviewing || n.pending.discarding) {
		return settingsValue{}, false
	}
	rows := s.savedValues(n.matches()[n.cursor].section)
	row := rows[min(n.row, len(rows)-1)]
	return row, row.isText()
}
