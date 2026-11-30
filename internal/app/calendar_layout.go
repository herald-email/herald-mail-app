package app

// calendarPanelWidths is shared by rendering and hit testing. Contextual panes
// yield space to the schedule until explicitly focused on compact terminals.
func (m *Model) calendarPanelWidths(plan LayoutPlan) (rail, main, detail int) {
	width := m.windowWidth
	if width <= 0 {
		width = 80
	}
	if plan.ChatVisible {
		width -= m.chatLayoutDeduction(m.windowWidth)
	}
	width = max(1, width)
	if width < 180 && m.calendarFocus == calendarFocusDetail {
		return 0, 0, width
	}
	if width >= 180 {
		rail, detail = 32, 40
	} else if width >= 110 || m.calendarFocus == calendarFocusRail {
		rail = min(28, max(0, width-32-panelGapWidth))
	}
	gaps := 0
	if rail > 0 {
		gaps += panelGapWidth
	}
	if detail > 0 {
		gaps += panelGapWidth
	}
	return rail, max(1, width-rail-detail-gaps), detail
}
