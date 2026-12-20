package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func TestReaderEmojiHyperlinkTarget(t *testing.T) {
	const open = "\x1b]8;;https://example.org/📬/東京\x1b\\"
	const closeLink = "\x1b]8;;\x1b\\"
	line := open + "\x1b[1m📄東京\x1b[0m" + closeLink
	if got := timelineCompatibleText(line, "[]"); got != open+"\x1b[1m[]東京\x1b[0m"+closeLink {
		t.Errorf("changed link target or styling: %q", got)
	}
}

func TestReaderEmojiSelection(t *testing.T) {
	for _, cluster := range []string{"📬", "👩‍💻", "🇯🇵", "❤️", "e\u0301"} {
		t.Run(cluster, func(t *testing.T) {
			text := "東" + cluster + "a"
			rows := plainSelectableRows([]string{text})
			next := previewColumnToRuneIndex(text, ansi.StringWidth("東"+cluster))
			if next != len([]rune(text))-1 {
				t.Errorf("click after %s selected rune %d instead of the following letter", cluster, next)
			}
			var sel previewSelectionState
			sel.begin(previewSelectionTimeline, 0, 1, rows)
			sel.toggleSelecting()
			if got := previewSelectionPlain(rows, sel); got != cluster || previewSelectionHTML(rows, sel) != cluster {
				t.Errorf("incomplete selection: %q", got)
			}
			if styled := renderPreviewSelectionText(defaultTheme, text, 0, sel); !strings.Contains(styled, cluster) {
				t.Errorf("highlight split the character: %q", styled)
			}
			sel.move(rows, 0, 1)
			if sel.Cursor.Col != len([]rune(text))-1 {
				t.Error("Right should move to the next character")
			}
			sel.move(rows, 0, -1)
			if sel.Cursor.Col != 1 {
				t.Error("Left should return to the character start")
			}
		})
	}
}

func TestReaderEmojiBodyCopy(t *testing.T) {
	m := compactReaderFixture(t, 120, 40)
	m.timeline.body.TextPlain = "Mail 👩‍💻 and 📬 東京\u202e"
	got := previewAllPlain(m.timelineSplitPreviewSelectableRows())
	if !strings.Contains(got, "Mail 👩‍💻 and 📬 東京") || strings.ContainsRune(got, '\u202e') {
		t.Fatalf("copy should keep the emoji join and omit the bidi override: %q", got)
	}
}

func TestReaderEmojiEditDestination(t *testing.T) {
	for _, tc := range []struct {
		name     string
		contacts bool
	}{{"Timeline", false}, {"Contacts", true}} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := openSecondSave(t, tc.contacts, false)
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			f := m.activeReaderAttachments()
			const prefix = "~/Downloads/"
			const emoji = "👩‍💻"
			const path = prefix + emoji + ".csv"
			m.Update(keyCtrl('u'))
			m.Update(tea.PasteMsg{Content: path})
			for range len(".csv") {
				m.Update(keyCode(tea.KeyLeft))
			}
			m.Update(keyCode(tea.KeyLeft))
			if f.attachmentSaveInput.Position() != len(prefix) {
				t.Errorf("Left stopped inside %s at rune %d", emoji, f.attachmentSaveInput.Position())
			}
			m.theme.WideEmoji = true
			if !strings.Contains(m.View().Content, emoji) {
				t.Error("caret broke the joined filename")
			}
			m.Update(keyCode(tea.KeyRight))
			m.Update(keyCode(tea.KeyBackspace))
			if got := f.attachmentSaveInput.Value(); got != prefix+".csv" {
				t.Fatalf("Backspace left a broken character: %q", got)
			}
			m.Update(tea.PasteMsg{Content: emoji + "🇯🇵"})
			m.Update(keyCtrl('b'))
			m.Update(keyCode(tea.KeyDelete))
			m.Update(keyRunes("X"))
			if got := f.attachmentSaveInput.Value(); got != prefix+emoji+"X.csv" {
				t.Fatalf("edited path = %q", got)
			}
			m.theme.WideEmoji = false
			m.Update(keyCode(tea.KeyF12))
			m.Update(keyCode(tea.KeyEsc))
			for _, w := range []int{80, 50, 120} {
				m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
				_ = m.View()
			}
			_, cmd := m.Update(keyCode(tea.KeyEnter))
			if cmd == nil {
				t.Fatal("missing save command")
			}
			m.Update(cmd())
			if data, err := os.ReadFile(filepath.Join(dir, emoji+"X.csv")); err != nil || string(data) != "only second" {
				t.Fatalf("literal destination not written: %q %v", data, err)
			}
		})
	}
}

func TestReaderEmojiSplitDisplay(t *testing.T) {
	const literal = "New 📬 mail 東京 👩‍💻"
	const compact = "New [] mail 東京 []"
	for _, tc := range []struct {
		name     string
		contacts bool
	}{{"Timeline", false}, {"Contacts", true}} {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := openSecondSave(t, tc.contacts, false)
			m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			body := m.timeline.body
			if tc.contacts {
				body = m.contactPreviewBody
			}
			body.TextPlain = literal
			body.Attachments[1].Filename = "📄-report.csv"
			const path = "~/Downloads/📬-file.csv"
			m.Update(keyCtrl('u'))
			m.Update(tea.PasteMsg{Content: path})
			m.clearTimelinePreviewDocumentCache()
			check := func(text, name, dest string) {
				t.Helper()
				view := stripANSI(m.View().Content)
				for _, part := range []string{text, name, dest} {
					if !strings.Contains(view, part) {
						t.Fatalf("missing %q in reader:\n%s", part, view)
					}
				}
				if m.activeReaderAttachments().attachmentSaveInput.Value() != path || body.TextPlain != literal || body.Attachments[1].Filename != "📄-report.csv" {
					t.Fatal("rendering changed source data")
				}
			}
			check(compact, "[]-report.csv", "~/Downloads/[]-file.csv")
			requireHintSegments(t, stripANSI(m.View().Content), "[] = emoji", "Esc: cancel", "F12: help")
			m.Update(keyCode(tea.KeyF12))
			requireHintSegments(t, stripANSI(m.View().Content), "~/Downloads/[U+1F4EC]-file.csv", "emoji")
			m.Update(keyCode(tea.KeyEsc))
			var copied string
			if tc.contacts {
				copied = previewAllPlain(m.contactsPreviewSelectableRows())
			} else {
				copied = previewAllPlain(m.timelineSplitPreviewSelectableRows())
				m.timeline.fullScreen = true
				if full := stripANSI(m.renderFullScreenEmail()); !strings.Contains(full, literal) || !strings.Contains(full, path) {
					t.Fatalf("full reader lost originals:\n%s", full)
				}
				m.timeline.fullScreen = false
			}
			if !strings.Contains(copied, literal) {
				t.Fatalf("copy lost mail: %q", copied)
			}
			m.theme.WideEmoji = true
			check(literal, "📄-report.csv", path)
			if strings.Contains(m.View().Content, "[] = emoji") {
				t.Fatal("unnecessary marker explanation in Wide mode")
			}
			m.theme.WideEmoji = false
			m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
			check(literal, "📄-report.csv", path)
		})
	}
}

func TestReaderEmojiSaveHelpPath(t *testing.T) {
	m, _ := openSecondSave(t, false, false)
	m.Update(keyCtrl('u'))
	const path = "~/Downloads/👩‍💻  notes  draft.csv"
	m.Update(tea.PasteMsg{Content: path})
	m.Update(keyCode(tea.KeyF12))
	view := strings.Join(m.shortcutHelpLines(100), "\n")
	if !strings.Contains(view, "~/Downloads/[U+1F469 U+200D U+1F4BB]  notes  draft.csv") || strings.Contains(view, "👩") {
		t.Errorf("Help needs an unambiguous name with exact spaces: %q", view)
	}
	m.theme.WideEmoji = true
	m.activeReaderAttachments().detail = "Synthetic error"
	lines := m.shortcutHelpLines(34)
	if !strings.Contains(strings.Join(lines, "\n"), "~/Downloads/👩‍💻") {
		t.Fatalf("wide Help split a joined character at the edge: %q", lines)
	}
}

func TestReaderEmojiDefaultPath(t *testing.T) {
	m, dir := openSecondSave(t, false, false)
	m.Update(keyCode(tea.KeyEsc))
	const name = "📬 notes  draft.csv"
	m.timeline.body.Attachments[1].Filename = "../" + name
	m.Update(keyRunes("s"))
	if got := m.timeline.attachmentSaveInput.Value(); got != filepath.Join(dir, name) {
		t.Errorf("expected original basename inside Downloads, got %q", got)
	}
}
