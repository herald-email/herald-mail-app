package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestTimelineGrowthGivesRowsToMessages(t *testing.T) {
	for _, width := range []int{80, 120, 220} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			m := makeMouseTimelineModel(t)
			m.timeline.emails = nil
			for i := 0; i < 48; i++ {
				label := fmt.Sprintf("Letter%02d", i)
				m.timeline.emails = append(m.timeline.emails, &models.EmailData{MessageID: label, Subject: label, Sender: "Sender"})
			}
			for h := 18; h <= 28; h++ {
				m.Update(tea.WindowSizeMsg{Width: width, Height: h})
				view := stripANSI(m.View().Content)
				assertFitsHeight(t, h, view)
				count := strings.Count(view, "Letter")
				want := h - 6
				if h >= 27 {
					want-- // The divider fits without taking away any of the first 20 messages.
				}
				if count != want || m.mousePanelHeight() != count+3 {
					t.Fatalf("%dx%d displays %d messages, want %d, mouse panel %d\n%s", width, h, count, want, m.mousePanelHeight(), view)
				}
				requireHintSegments(t, strings.Split(view, "\n")[h-1], "?: help", "Enter: open", "Ctrl+N: new", "Ctrl+R: reply", "Del: delete", "/: search")
			}
		})
	}
}

func TestReaderReflowPreservesPlaceAndFile(t *testing.T) {
	m := makeMouseTimelineModel(t)
	m.timeline.selectedEmail = m.timeline.emails[0]
	m.timeline.bodyMessageID = m.timeline.selectedEmail.MessageID
	var text strings.Builder
	for i := 0; i < 400; i++ {
		fmt.Fprintf(&text, "word%03d ", i)
	}
	m.timeline.body = &models.EmailBody{TextPlain: text.String(), Attachments: []models.Attachment{{Filename: "one.txt"}, {Filename: "second.csv"}}}
	m.timeline.selectedAttachment = 1
	m.setFocusedPanel(panelPreview)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.timeline.bodyScrollOffset = 43
	m.View()
	anchor := strings.Fields(m.timeline.previewDocLayout.Rows[43].CopyPlain)[0]
	for cycle := range 2 {
		for _, size := range [][2]int{{80, 25}, {120, 40}, {220, 50}, {50, 15}, {120, 24}, {80, 18}, {80, 24}} {
			w, h := size[0], size[1]
			m.Update(tea.WindowSizeMsg{Width: w, Height: h})
			view := stripANSI(m.View().Content)
			if w < 60 {
				continue
			}
			if !strings.Contains(view, anchor) || m.timeline.selectedAttachment != 1 {
				t.Fatalf("%v cycle %d lost %q or second file, offset %d\n%s", size, cycle, anchor, m.timeline.bodyScrollOffset, view)
			}
			if w == 80 && h == 24 && m.timeline.bodyScrollOffset != 43 {
				t.Fatalf("returned to line %d instead of 43", m.timeline.bodyScrollOffset)
			}
			if w == 80 && h == 25 {
				requireHintSegments(t, strings.Split(view, "\n")[h-1], "?: help", "Esc: close", "Del: delete", "Y: copy")
				if strings.Contains(stripANSI(m.renderStatusBar()), "…") {
					t.Errorf("truncated status detail: %s", stripANSI(m.renderStatusBar()))
				}
			}
		}
	}
}

func TestReaderProseLeavesCodeAndTablesWide(t *testing.T) {
	prose := strings.Repeat("This paragraph needs a comfortable line length for reading. ", 6)
	code := strings.Repeat("name", 25)
	table := "| first | second | third |\n| --- | --- | --- |\n|" + strings.Repeat(strings.Repeat("abc ", 12)+"|", 3)
	for _, extra := range []string{"", "\n\n~~~text\n" + code + "\n~~~", "\n\n" + table} {
		rows := layoutPreviewTextBlock(prose+extra, 130)
		wide := false
		for _, row := range rows {
			n := ansi.StringWidth(row.Content)
			if n > 90 {
				if strings.Contains(row.CopyPlain, "paragraph") {
					t.Errorf("prose spans %d cells", n)
				}
				wide = true
			}
		}
		if extra != "" && !wide {
			t.Errorf("structured rows lost available width: %s", extra)
		}
	}
}

func TestReaderReflowKeepsKeyboardSelection(t *testing.T) {
	m := makeMouseTimelineModel(t)
	m.timeline.selectedEmail = m.timeline.emails[0]
	m.timeline.bodyMessageID = m.timeline.selectedEmail.MessageID
	var text strings.Builder
	for i := 0; i < 160; i++ {
		fmt.Fprintf(&text, "word%03d ", i)
	}
	m.timeline.body = &models.EmailBody{TextPlain: text.String()}
	m.setFocusedPanel(panelPreview)
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.timeline.bodyScrollOffset = 11
	m.View()
	rows := m.timelinePreviewSelectableRows()
	m.beginPreviewSelection(previewSelectionTimeline, 12, 8, rows)
	m.previewSelection.Selecting = true
	m.previewSelection.Cursor.Col += 7
	m.syncTimelineVisualCompatibility()
	for _, w := range []int{80, 120, 220, 80} {
		m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		m.View()
		a, b := m.previewSelection.Anchor, m.previewSelection.Cursor
		if a.Row != b.Row || a.Row >= m.timeline.previewDocLayout.TotalRows {
			t.Fatalf("cursor range %+v to %+v off target at %d", a, b, w)
		}
		line := m.timeline.previewDocLayout.Rows[a.Row].CopyPlain
		if b.Col > len(line) || a.Col > b.Col || line[a.Col:b.Col] != "word049" {
			t.Fatalf("selection %+v to %+v no longer points to word049 in %q at %d", a, b, line, w)
		}
	}
}
