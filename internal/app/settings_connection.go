package app

import (
	"context"
	"errors"
	"fmt"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/aicheck"
)

const testConnectionAction = "testConnection"
const modelTestNotice = "Sample text only. API charges may apply."

// Fixed shortcut inside the settings editor, after search and text input.
var modelTestKey = key.NewBinding(key.WithKeys("t"), key.WithHelp("t", "test"))

func (r settingsValue) modelRole() int {
	if r.inline == "embeddings" {
		return 1
	}
	return 0
}

type connectionTarget struct {
	source aicheck.ModelSource
	model  string
}

type connectionCheck struct {
	target  connectionTarget
	token   <-chan struct{}
	cancel  context.CancelFunc
	elapsed time.Duration
	err     error
}

type connectionChecks [2]*connectionCheck

type connectionCheckedMsg struct {
	model   string
	role    int
	token   <-chan struct{}
	elapsed time.Duration
	err     error
}

// Use the values displayed by the model rows, including a provider's
// default when there is no explicit model in the draft.
func (s *Settings) connectionTargets() [2]connectionTarget {
	var targets [2]connectionTarget
	for _, row := range s.savedValues(settingsPanelSectionAI) {
		if !row.isModel() {
			continue
		}
		role := row.modelRole()
		model := row.value
		if d := s.menu.changeFor(row.inline); d != nil {
			model = d.choice
		}
		targets[role] = connectionTarget{s.modelSource(row), model}
	}
	return targets
}

func (s *Settings) testConnections() tea.Cmd {
	if s.menu.checks.running() {
		return nil
	}
	targets := s.connectionTargets()
	return tea.Batch(s.startModelCheck(0, targets[0]), s.startModelCheck(1, targets[1]))
}

func (s *Settings) startModelCheck(role int, target connectionTarget) tea.Cmd {
	if c := s.menu.checks[role]; c != nil && c.cancel != nil {
		return nil
	}
	s.panelStatus = ""
	check, cmd := newModelCheck(role, target)
	s.menu.checks[role] = check
	return cmd
}

// Picker probes use the same protocol and credentials as the selected
// model without replacing its result or staging a draft.
func newModelCheck(role int, target connectionTarget) (*connectionCheck, tea.Cmd) {
	ctx, cancel := context.WithCancel(context.Background())
	check := &connectionCheck{target: target, cancel: cancel, token: ctx.Done()}
	return check, func() tea.Msg {
		defer cancel()
		result := connectionCheckedMsg{role: role, model: target.model, token: ctx.Done()}
		if _, valid := endpointURL(target.source.Endpoint); !valid {
			result.err = errors.New("Check endpoint URL")
		} else {
			result.elapsed, result.err = ai.ProbeModel(ctx, target.source, target.model, role == 1)
		}
		return result
	}
}

func (n *settingsMenu) finishModelCheck(msg connectionCheckedMsg) tea.Cmd {
	c := n.checks[msg.role]
	if c == nil || c.token != msg.token {
		p := n.picker
		if p == nil || p.row.modelRole() != msg.role {
			return nil
		}
		c = p.running[msg.model]
		if c == nil || c.token != msg.token {
			return nil
		}
		delete(p.running, msg.model)
	}
	if c.cancel == nil {
		return nil
	}
	c.cancel = nil
	c.elapsed, c.err = msg.elapsed, msg.err
	if n.comparisons[msg.role] == nil {
		n.comparisons[msg.role] = make(map[connectionTarget]*connectionCheck)
	}
	n.comparisons[msg.role][c.target] = c
	if p := n.picker; p != nil && p.row.modelRole() == msg.role && p.source == c.target.source {
		if p.batch != nil {
			delete(p.batch.pending, c.target.model)
		}
		n.rankMatches(true)
		return n.advanceModelBatch()
	}
	return nil
}

func (c *connectionCheck) durationLabel() string {
	if c.elapsed < time.Millisecond {
		return "<1 ms"
	}
	return fmt.Sprintf("%d ms", c.elapsed.Round(time.Millisecond).Milliseconds())
}

func (c *connectionCheck) timing() string {
	if c == nil {
		return ""
	}
	if c.cancel != nil {
		return settingsValueStyle("Unsaved").Render("Testing…")
	}
	icon, style := "✓", "On"
	if c.err != nil {
		icon, style = "✗", "Off"
	}
	if c.elapsed > 0 {
		icon += " " + c.durationLabel()
	}
	return settingsValueStyle(style).Render(icon)
}

func (s *Settings) modelHelp(row settingsValue) string {
	if c := s.menu.checks[row.modelRole()]; c != nil && c.cancel != nil {
		return "esc cancel test • ↑↓ move"
	}
	hint := modelTestKey.Help()
	help := "←→ models • enter search • " + hint.Key + " " + hint.Desc
	if d := s.menu.pending; d != nil {
		save := "save"
		if d.grantsAccess() {
			save = "review"
		}
		back := "back"
		if s.menu.changeFor(row.inline) != nil {
			back = "undo"
		}
		return help + " • r review • ctrl+s " + save + " • esc " + back
	}
	return help + " • space type • tab back"
}

func (checks connectionChecks) running() bool {
	for _, c := range checks {
		if c != nil && c.cancel != nil {
			return true
		}
	}
	return false
}

func (checks *connectionChecks) cancelRole(role int) bool {
	if c := checks[role]; c != nil && c.cancel != nil {
		c.cancel()
		checks[role] = nil
		return true
	}
	return false
}

func (checks *connectionChecks) cancelRunning() {
	for i := range checks {
		checks.cancelRole(i)
	}
}

func (s *Settings) refreshChecks() {
	n := &s.menu
	if s.done || s.panelSection != settingsPanelSectionMenu || !n.details {
		n.checks.cancelRunning()
	}
	for i, target := range s.connectionTargets() {
		if c := n.checks[i]; c != nil && c.target != target {
			if c.cancel != nil {
				c.cancel()
			}
			n.checks[i] = nil
		}
	}
}

func (checks connectionChecks) label() string {
	if checks.running() {
		return "Testing…"
	}
	if checks[0] == nil || checks[1] == nil {
		return "Chat + embeddings"
	}
	if checks[0].err != nil || checks[1].err != nil {
		return "Retry"
	}
	return "Both passed"
}

func (s *Settings) connectionHelp() string {
	if s.menu.checks.running() {
		return "esc cancel test • ↑↓ move"
	}
	if s.menu.pending != nil {
		return "enter test both • r review • ctrl+s save • tab back"
	}
	return "enter test both • ↑↓ move • tab back"
}

func (checks connectionChecks) lines(width int) []string {
	var lines []string
	if checks != (connectionChecks{}) {
		for i, label := range []string{"Chat", "Embeddings"} {
			c := checks[i]
			value := "Not tested"
			style := defaultTheme.Text.Muted.Style()
			switch {
			case c == nil:
			case c.cancel != nil:
				value = "Testing…"
				style = settingsValueStyle("Unsaved")
			case c.err != nil:
				value = c.err.Error()
				style = settingsValueStyle("Off")
			default:
				suffix := "  " + c.durationLabel()
				value = ansi.Truncate("OK · "+ansi.Strip(c.target.model), max(1, width-14-ansi.StringWidth(suffix)), "…") + suffix
				style = settingsValueStyle("On")
			}
			lines = append(lines, fmt.Sprintf("  %-12s", label)+style.Render(ansi.Truncate(value, max(1, width-14), "…")))
		}
	}
	return append(lines, defaultTheme.Text.Muted.Style().Render(modelTestNotice))
}
