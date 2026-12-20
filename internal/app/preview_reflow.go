package app

import "unicode"

// Record a position within a document block, not a wrapped line number.
// Line breaks can consume inter-word spaces. Ignore those spaces, but
// count blank lines and image rows so they remain addressable.
type previewPosition struct {
	block  int
	offset int
}

func previewRowUnits(s string) int {
	n := 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			n++
		}
	}
	return max(n, 1)
}

func (layout *previewDocumentLayout) position(row int) previewPosition {
	row = clampInt(row, 0, len(layout.Rows)-1)
	p := previewPosition{block: layout.Rows[row].block}
	for i := row - 1; i >= 0 && layout.Rows[i].block == p.block; i-- {
		p.offset += previewRowUnits(layout.Rows[i].CopyPlain)
	}
	return p
}

func (layout *previewDocumentLayout) rowAt(p previewPosition) int {
	for i, row := range layout.Rows {
		if row.block < p.block {
			continue
		}
		if row.block > p.block {
			return max(0, i-1)
		}
		p.offset -= previewRowUnits(row.CopyPlain)
		if p.offset < 0 {
			return i
		}
	}
	return len(layout.Rows) - 1
}

// A keyboard selection is indexed in runes. Map its endpoints within
// the same text block. A boundary after a word must stay after that word
// even when its following space is now a line break.
func (layout *previewDocumentLayout) remapPoint(old *previewDocumentLayout, point previewSelectionPoint) previewSelectionPoint {
	row := clampInt(point.Row, 0, len(old.Rows)-1)
	pos := old.position(row)
	line := []rune(old.Rows[row].CopyPlain)
	col := clampInt(point.Col, 0, len(line))
	after := col > 0 && (col == len(line) || unicode.IsSpace(line[col]))
	if after {
		col--
	}
	for _, r := range line[:col] {
		if !unicode.IsSpace(r) {
			pos.offset++
		}
	}
	target := layout.rowAt(pos)
	inside := pos.offset - layout.position(target).offset
	var index int
	for _, r := range layout.Rows[target].CopyPlain {
		if !unicode.IsSpace(r) {
			if inside <= 0 {
				if after {
					index++
				}
				break
			}
			inside--
		}
		index++
	}
	return previewSelectionPoint{Row: target, Col: index}
}

// Keep the original position through repeated resizes, even if growing the
// viewport pulls the last page upward. A user scroll replaces the anchor.
func (m *Model) reflowPreview(next *previewDocumentLayout, height int) {
	prev := m.timeline.previewDocLayout
	if prev == nil || len(prev.Rows) == 0 || m.timeline.previewDocMessageID != m.timeline.bodyMessageID {
		return
	}
	offset := m.timeline.bodyScrollOffset
	if offset == prev.viewportTop {
		next.anchor = prev.anchor
	} else {
		next.anchor = prev.position(offset)
	}
	next.viewportTop = clampPreviewScrollOffset(next.rowAt(next.anchor), next.TotalRows, height)
	m.timeline.bodyScrollOffset = next.viewportTop

	// Mouse ranges refer to screen rows (including the header).
	if sel := &m.previewSelection; sel.activeOn(previewSelectionTimeline) && !sel.Mouse {
		sel.Anchor = next.remapPoint(prev, sel.Anchor)
		sel.Cursor = next.remapPoint(prev, sel.Cursor)
		sel.PreferredCol = sel.Cursor.Col
		m.syncTimelineVisualCompatibility()
	}
}
