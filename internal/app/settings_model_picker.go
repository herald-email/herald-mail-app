package app

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
)

type modelPicker struct {
	confirmBatch     bool
	batch            *modelBatch
	source           aicheck.ModelSource
	running          map[string]*connectionCheck
	row              settingsValue
	current          string
	search           textinput.Model
	options, matches []string
	preferred        []string
	cursor           int
}

func (s *Settings) openModelPicker(row settingsValue) tea.Cmd {
	n := &s.menu
	input := textinput.New()
	input.Prompt = "/ "
	input.Placeholder = "Search models"
	input.CharLimit = 512
	styles := input.Styles()
	styles.Cursor.Blink = false
	styles.Focused.Prompt = settingsValueStyle("")
	input.SetStyles(styles)
	input.Focus()
	p := &modelPicker{row: row, current: row.value, search: input, source: s.modelSource(row), running: make(map[string]*connectionCheck)}
	if d := n.changeFor(row.inline); d != nil {
		p.current = d.choice
	}
	n.picker = p
	if n.lookup != nil {
		return nil
	}
	s.panelStatus = ""
	return s.browseModel(row, tea.KeyEnter)
}

// Keep every provider ID searchable even when a deployment's name makes
// its capabilities ambiguous. Cycling still uses the shorter role list.
func (p *modelPicker) populate(catalog aicheck.Catalog) {
	p.preferred = catalog.Chat
	if p.row.inline == "embeddings" {
		p.preferred = catalog.Embeddings
	}
	p.options = slices.Clone(p.preferred)
	for _, id := range catalog.All {
		if _, ok := slices.BinarySearch(p.preferred, id); !ok {
			p.options = append(p.options, id)
		}
	}
	p.filter()
}

func (p *modelPicker) filter() {
	q := strings.ToLower(strings.TrimSpace(p.search.Value()))
	p.cursor = 0
	p.matches = p.matches[:0]
	for _, id := range p.options {
		if !strings.Contains(strings.ToLower(id), q) {
			continue
		}
		if (q == "" && id == p.current) || strings.EqualFold(id, q) {
			p.cursor = len(p.matches)
		}
		p.matches = append(p.matches, id)
	}
}

func (s *Settings) closeModelPicker() {
	if req := s.menu.lookup; req != nil {
		req.cancel()
		s.menu.lookup = nil
	}
	for _, check := range s.menu.picker.running {
		check.cancel()
	}
	s.menu.picker = nil
	s.panelStatus = ""
}

// The result key includes the role, endpoint and credentials. Never
// transfer a timing to a different deployment with the same model ID.
func (n *settingsMenu) pickerCheck(id string) *connectionCheck {
	p := n.picker
	if c := p.running[id]; c != nil {
		return c
	}
	role := p.row.modelRole()
	target := connectionTarget{source: p.source, model: id}
	if c := n.checks[role]; c != nil && c.target == target && c.cancel != nil {
		return c
	}
	if p.batch != nil && p.batch.pending[id] {
		return nil
	}
	return n.comparisons[role][target]
}

func (n *settingsMenu) testCandidate() tea.Cmd {
	p := n.picker
	if len(p.matches) == 0 || p.batch != nil {
		return nil
	}
	id := p.matches[p.cursor]
	if c := n.pickerCheck(id); c != nil && c.cancel != nil {
		return nil
	}
	return n.startCandidate(id)
}

func (n *settingsMenu) startCandidate(id string) tea.Cmd {
	p := n.picker
	check, cmd := newModelCheck(p.row.modelRole(), connectionTarget{source: p.source, model: id})
	p.running[id] = check
	return cmd
}

func (s *Settings) chooseCandidate(id string) {
	p := s.menu.picker
	role := p.row.modelRole()
	selected := s.menu.pickerCheck(id)
	s.stageModel(p.row, id)
	if selected != nil {
		if old := s.menu.checks[role]; old != selected {
			s.menu.checks.cancelRole(role)
		}
		// If selected mid-request, let the model row finish its own check.
		delete(p.running, id)
		s.menu.checks[role] = selected
	}
	s.closeModelPicker()
}

func (s *Settings) updateModelPicker(msg tea.Msg) tea.Cmd {
	p := s.menu.picker
	if p.confirmBatch {
		if k, ok := msg.(tea.KeyPressMsg); ok {
			switch k.Code {
			case tea.KeyEscape:
				p.confirmBatch = false
			case tea.KeyEnter, tea.KeyKpEnter:
				p.confirmBatch = false
				return s.menu.startModelBatch()
			}
		}
		return nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok {
		switch k.Code {
		case tea.KeyEscape:
			s.closeModelPicker()
			return nil
		case tea.KeyEnter, tea.KeyKpEnter:
			if len(p.matches) > 0 {
				s.chooseCandidate(p.matches[p.cursor])
			}
			return nil
		case tea.KeyUp, tea.KeyDown, tea.KeyPgUp, tea.KeyPgDown:
			step := 1
			if k.Code == tea.KeyPgUp || k.Code == tea.KeyPgDown {
				step = pickerPageSize(s.panelLayout().formHeight)
			}
			if k.Code == tea.KeyUp || k.Code == tea.KeyPgUp {
				step = -step
			}
			p.cursor = max(0, min(p.cursor+step, len(p.matches)-1))
			return nil
		case 'b':
			if k.Mod == tea.ModCtrl {
				p.confirmBatch = p.batch == nil && len(p.matches) > 0
				return nil
			}
		case 't':
			if k.Mod == tea.ModCtrl {
				return s.menu.testCandidate()
			}
		case 'e':
			if k.Mod == tea.ModCtrl {
				s.closeModelPicker()
				cmd := s.startInlineText(p.row)
				if q := strings.TrimSpace(p.search.Value()); q != "" {
					s.menu.input.SetValue(q)
					s.menu.input.CursorEnd()
				}
				return cmd
			}
		}
	}
	old := p.search.Value()
	var cmd tea.Cmd
	p.search, cmd = p.search.Update(msg)
	if p.search.Value() != old {
		p.filter()
		s.menu.rankMatches(false)
	}
	return cmd
}

func pickerPageSize(height int) int {
	// Leave room for the title, selected setting, search, borders and test notice.
	return max(1, min(10, height-7))
}

func (s *Settings) renderModelPicker(width, height int) []string {
	p := s.menu.picker
	count := len(p.matches)
	pos := 0
	if count > 0 {
		pos = p.cursor + 1
	}
	counter := fmt.Sprintf("%d/%d", pos, count)
	boxed := height >= 6 && width >= 24
	inner := width
	if boxed {
		inner -= 4
	}
	input := p.search
	input.SetWidth(max(1, inner-len(counter)-4))
	input.SetCursor(input.Position())
	field := ansi.Truncate(input.View(), max(1, inner-len(counter)-1), "")
	lines := []string{field + strings.Repeat(" ", max(1, inner-ansi.StringWidth(field)-len(counter))) + defaultTheme.Text.Muted.Style().Render(counter)}
	size := pickerPageSize(height)
	start := max(0, min(p.cursor-size/2, count-size))
	for i := start; i < min(count, start+size); i++ {
		id := p.matches[i]
		label := ""
		if id == p.current {
			label = " current"
		} else if _, ok := slices.BinarySearch(p.preferred, id); !ok {
			label = " other"
		}
		timing := ""
		if c := s.menu.pickerCheck(id); c != nil {
			timing = "  " + c.timing()
		} else if p.batch != nil && p.batch.pending[id] {
			timing = defaultTheme.Text.Muted.Style().Render("  Queued")
		}
		if timing != "" {
			if inner-ansi.StringWidth(label+timing) < 10 {
				label = ""
			}
		}
		prefix := "  "
		if i == p.cursor {
			prefix = "› "
		}
		line := prefix + ansi.Truncate(id, max(1, inner-2-ansi.StringWidth(label+timing)), "…")
		line += strings.Repeat(" ", max(0, inner-ansi.StringWidth(line)-ansi.StringWidth(label+timing))) + label
		if i == p.cursor {
			line = defaultTheme.Focus.SelectionActive.Style().Render(line)
		} else if id == p.current {
			line = settingsValueStyle("On").Render(line)
		} else if label != "" {
			line = defaultTheme.Text.Muted.Style().Render(line)
		}
		lines = append(lines, line+timing)
	}
	if count > 0 && height >= 7 {
		notice := defaultTheme.Text.Muted.Style().Render(ansi.Truncate(modelTestNotice, inner, "…"))
		if p.confirmBatch {
			notice = settingsValueStyle("Unsaved").Render(ansi.Truncate(fmt.Sprintf("Test %d matches? API charges may apply.", count), inner, "…"))
		} else if c := s.menu.pickerCheck(p.matches[p.cursor]); c != nil && c.err != nil {
			notice = settingsValueStyle("Off").Render(ansi.Truncate(c.err.Error(), inner, "…"))
		} else if s.menu.rankModels[p.row.modelRole()] {
			notice = defaultTheme.Text.Muted.Style().Render(ansi.Truncate("Fastest first · API charges may apply.", inner, "…"))
		}
		lines = append(lines, notice)
	}
	if count == 0 {
		status := s.panelStatus
		if status == "" {
			status = "No matches"
			if len(p.options) == 0 {
				status = "No models returned."
			}
		}
		lines = append(lines, wrapLines(status, inner)...)
	}
	if !boxed {
		return lines
	}
	box := lipgloss.NewStyle().Width(width).Padding(0, 1).Border(lipgloss.RoundedBorder()).BorderForeground(defaultTheme.Setup.Border.ForegroundColor())
	return strings.Split(box.Render(strings.Join(lines, "\n")), "\n")
}
