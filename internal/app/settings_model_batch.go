package app

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const modelBatchLimit = 3

type modelBatch struct {
	queue   []string
	pending map[string]bool
	total   int
}

// The query can change while requests are in flight. Keep a separate queue
// and count any requests already in flight for these IDs toward the batch.
func (n *settingsMenu) startModelBatch() tea.Cmd {
	p := n.picker
	b := &modelBatch{pending: make(map[string]bool), total: len(p.matches)}
	for _, id := range p.matches {
		if c := n.pickerCheck(id); c == nil || c.cancel == nil {
			b.queue = append(b.queue, id)
		}
		b.pending[id] = true
	}
	p.batch = b
	n.rankModels[p.row.modelRole()] = true
	return n.advanceModelBatch()
}

// Only the update loop touches the queue. Canceling or closing the picker
// drops queued work and cancels the requests it owns.
func (n *settingsMenu) advanceModelBatch() tea.Cmd {
	p := n.picker
	b := p.batch
	if b == nil {
		return nil
	}
	if len(b.pending) == 0 {
		p.batch = nil
		return nil
	}
	slots := modelBatchLimit - len(p.running)
	if c := n.checks[p.row.modelRole()]; c != nil && c.cancel != nil {
		slots--
	}
	var cmds []tea.Cmd
	for slots > 0 && len(b.queue) > 0 {
		id := b.queue[0]
		b.queue = b.queue[1:]
		cmds = append(cmds, n.startCandidate(id))
		slots--
	}
	return tea.Batch(cmds...)
}

func (n *settingsMenu) rankMatches(keepFocus bool) {
	p := n.picker
	if !n.rankModels[p.row.modelRole()] || len(p.matches) == 0 {
		return
	}
	focus := p.matches[p.cursor]
	// Untested models retain catalog order between successes and failures.
	type score struct {
		group   int
		elapsed time.Duration
	}
	scores := make(map[string]score, len(p.matches))
	for _, id := range p.matches {
		if c := n.pickerCheck(id); c != nil && c.cancel == nil {
			if c.err != nil {
				scores[id] = score{group: 1}
			} else {
				scores[id] = score{group: -1, elapsed: c.elapsed}
			}
		}
	}
	slices.SortStableFunc(p.matches, func(a, b string) int {
		x, y := scores[a], scores[b]
		if x.group != y.group {
			return cmp.Compare(x.group, y.group)
		}
		if x.group == 0 {
			return 0
		}
		return cmp.Or(cmp.Compare(x.elapsed, y.elapsed), strings.Compare(a, b))
	})
	if keepFocus || focus == p.current && p.search.Value() == "" || strings.EqualFold(focus, strings.TrimSpace(p.search.Value())) {
		p.cursor = slices.Index(p.matches, focus)
	} else {
		p.cursor = 0
	}
}

func (p *modelPicker) help() string {
	switch {
	case p.confirmBatch:
		return "enter test matches • esc cancel"
	case p.batch != nil:
		return fmt.Sprintf("%d/%d done • ↑↓ move • enter select • esc cancel", p.batch.total-len(p.batch.pending), p.batch.total)
	default:
		return "↑↓ • ctrl+t test • ctrl+b all • enter select • ctrl+e ID • esc back"
	}
}
