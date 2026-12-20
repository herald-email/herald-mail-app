package app

import (
	"fmt"
	"strings"
)

// Anchor scrolling to a field and its wrapped line. A larger viewport may
// temporarily fit everything without losing the previous reading position.
type calendarDetailPosition struct {
	field int
	line  int
	end   bool
}

type calendarDetailPage struct {
	pinned  []string
	lines   []string
	starts  []int
	first   int
	visible int
}

func (p *calendarDetailPage) setBody(fields []string, height int, pos calendarDetailPosition) {
	for _, field := range fields {
		p.starts = append(p.starts, len(p.lines))
		p.lines = append(p.lines, strings.Split(field, "\n")...)
	}
	p.visible = min(len(p.lines), max(1, height-len(p.pinned)))
	if len(p.lines) == 0 {
		return
	}
	last := len(p.lines) - p.visible
	if pos.end || pos.field >= len(p.starts) {
		p.first = last
		return
	}
	limit := last
	if pos.field+1 < len(p.starts) {
		limit = min(limit, p.starts[pos.field+1]-1)
	}
	p.first = min(limit, p.starts[pos.field]+pos.line)
}

func (p calendarDetailPage) content() string {
	return strings.Join(append(p.pinned, p.lines[p.first:p.first+p.visible]...), "\n")
}

func (p calendarDetailPage) indicator() string {
	if len(p.lines) == 0 {
		return ""
	}
	return fmt.Sprintf("Lines %d–%d of %d", p.first+1, p.first+p.visible, len(p.lines))
}

func (m *Model) calendarDetailDimensions() (width, height int) {
	plan := m.buildLayoutPlan(m.windowWidth, m.windowHeight)
	width = m.windowWidth
	if width <= 0 {
		width = 80
	}
	if plan.ChatVisible {
		width -= m.chatLayoutDeduction(m.windowWidth)
	}
	return max(40, width), max(4, calendarPanelOuterHeight(plan))
}

func (m *Model) scrollCalendarDetail(command string) {
	if command == CommandCalendarDetailHome {
		m.calendarDetailPosition = calendarDetailPosition{}
		return
	}
	if command == CommandCalendarDetailEnd {
		m.calendarDetailPosition = calendarDetailPosition{end: true}
		return
	}
	width, height := m.calendarDetailDimensions()
	page := m.calendarEventPage(width-4, height-2, true)
	last := len(page.lines) - page.visible
	if last <= 0 {
		return
	}
	step := max(1, page.visible-1)
	line := page.first
	switch command {
	case CommandPaneUp:
		line--
	case CommandPaneDown:
		line++
	case CommandCalendarPageUp:
		line -= step
	case CommandCalendarPageDown:
		line += step
	}
	line = clampInt(line, 0, last)
	field := 0
	for field+1 < len(page.starts) && page.starts[field+1] <= line {
		field++
	}
	m.calendarDetailPosition = calendarDetailPosition{field: field, line: line - page.starts[field], end: line == last}
}
