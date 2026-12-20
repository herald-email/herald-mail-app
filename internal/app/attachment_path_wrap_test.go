package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestSaveHelpKeepsFilenameTogether(t *testing.T) {
	// The first displayed path takes 63 cells. Help allows at most 62.
	const dir = "/tmp/herald-attachment-tests/Downloads/"
	for _, tc := range []struct {
		label, path, display string
		contacts, wide       bool
	}{
		{"one letter over", dir + "📬X-checklist.txt", dir + "[U+1F4EC]X-checklist.txt", false, false},
		{"numbered", dir + "📬  📄X-checklist (1).txt", dir + "[U+1F4EC]  [U+1F4C4]X-checklist (1).txt", true, false},
		{"joined", "~/Downloads/📬  mail/👩‍💻  notes  draft.csv", "~/Downloads/[U+1F4EC]  mail/[U+1F469 U+200D U+1F4BB]  notes  draft.csv", true, false},
		{"wide", dir + "東京👩‍💻  quarterly report.csv", dir + "東京👩‍💻  quarterly report.csv", false, true},
		{"exact fit", dir + "📬-checklist.txt", dir + "[U+1F4EC]-checklist.txt", false, false},
		{"fits", "~/Downloads/📬.txt", "~/Downloads/[U+1F4EC].txt", false, false},
	} {
		t.Run(tc.label, func(t *testing.T) {
			m, _ := openSecondSave(t, tc.contacts, false)
			m.theme.WideEmoji = tc.wide
			m.Update(keyCtrl('u'))
			m.Update(tea.PasteMsg{Content: tc.path})
			m.Update(keyCode(tea.KeyLeft))
			f := m.activeReaderAttachments()
			if tc.wide {
				f.detail = "Test error"
			}
			caret := f.attachmentSaveInput.Position()
			m.Update(keyCode(tea.KeyF12))
			for _, size := range [][2]int{{120, 40}, {220, 50}, {80, 24}, {50, 15}, {80, 24}, {120, 40}} {
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				if m.belowMinimumSize() {
					continue
				}
				width := m.shortcutHelpLayout().contentW
				rows := saveHelpPathRows(t, m, width)
				if got := strings.Join(rows, ""); got != tc.display {
					t.Fatalf("path changed at %d columns: %q", size[0], got)
				}
				name := tc.display[strings.LastIndex(tc.display, "/")+1:]
				fits := ansi.StringWidth(tc.display) <= width-20
				if !strings.HasSuffix(rows[len(rows)-1], name) || (fits && len(rows) != 1) {
					t.Errorf("unexpected filename wrap at %d columns: %q", size[0], rows)
				}
			}
			m.Update(keyCode(tea.KeyEsc))
			if m.showHelp || !f.attachmentSavePrompt || f.attachmentSaveInput.Value() != tc.path || f.attachmentSaveInput.Position() != caret {
				t.Fatal("Help or resizing changed the editable path or caret")
			}
		})
	}
}

func TestSaveHelpOverwideFilename(t *testing.T) {
	m, _ := openSecondSave(t, false, false)
	f := m.activeReaderAttachments()
	f.detail = "Test error"
	for _, path := range []string{
		strings.Repeat("a", 55) + " (1).csv",
		"~/" + strings.Repeat("東", 57) + "report.gz",
		strings.Repeat("x", 59) + ".pdf",
	} {
		f.attachmentSaveInput.SetValue(path)
		rows := saveHelpPathRows(t, m, 82)
		if strings.Join(rows, "") != path || ansi.StringWidth(rows[len(rows)-1]) < 8 {
			t.Errorf("expected complete path with readable final line: %q", rows)
		}
	}
}

func saveHelpPathRows(t *testing.T, m *Model, width int) []string {
	t.Helper()
	const indent = 20
	var rows []string
	for _, line := range m.shortcutHelpLines(width) {
		line = ansi.Strip(line)
		if strings.HasPrefix(line, "  Path ") || len(rows) > 0 && strings.HasPrefix(line, strings.Repeat(" ", indent)) {
			if ansi.StringWidth(line) > width {
				t.Fatalf("Help overflow at %d cells: %q", width, line)
			}
			rows = append(rows, line[indent:])
		}
	}
	if len(rows) == 0 {
		t.Fatal("no destination in Help")
	}
	return rows
}
