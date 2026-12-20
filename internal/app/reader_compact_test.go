package app

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func compactReaderFixture(t *testing.T, width, height int) *Model {
	t.Helper()
	m := makeSizedModel(t, width, height)
	email := &models.EmailData{MessageID: "compact-mail", Sender: "Mina Park <mina@example.org>", Subject: "Project notes", Date: time.Date(2026, 4, 24, 12, 0, 0, 0, time.Local), HasAttachments: true}
	m.timeline.emails = []*models.EmailData{email}
	m.timeline.selectedEmail = email
	m.timeline.bodyMessageID = email.MessageID
	m.timeline.body = &models.EmailBody{To: "Alex <alex@example.org>", CC: "Jo <jo@example.org>", BCC: "Private", TextPlain: "First paragraph\nSecond paragraph\nThird paragraph\nFourth paragraph\n" + strings.Repeat("More text\n", 24), Attachments: []models.Attachment{{Filename: "invoice.pdf"}, {Filename: "routing.csv"}}}
	m.updateTableDimensions(width, height)
	m.setFocusedPanel(panelPreview)
	return m
}

func TestCompactReaderFolded(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, size := range [][2]int{{80, 18}, {80, 24}, {220, 24}} {
		for _, full := range []bool{false, true} {
			t.Run(fmt.Sprintf("%dx%d/full=%v", size[0], size[1], full), func(t *testing.T) {
				m := compactReaderFixture(t, size[0], size[1])
				m.timeline.fullScreen = full
				render := m.renderEmailPreview
				selectable := m.timelineSplitPreviewSelectableRows
				if full {
					m.setFocusedPanel(panelTimeline)
					render = m.renderFullScreenEmail
					selectable = m.timelineFullScreenSelectableRows
				}
				got := ansi.Strip(render())
				for _, piece := range []string{"Mina Park", "Project notes", "Apr 24", "To:", "Cc:", "F9", "First paragraph", "Fourth paragraph"} {
					if !strings.Contains(got, piece) {
						t.Errorf("missing %q in short reader:\n%s", piece, got)
						break
					}
				}
				if strings.Contains(got, "Private") || strings.Contains(got, "AI tags: none") || strings.Contains(got, "hide future mail") {
					t.Error("unexpected secondary details in the compact header")
				}
				lines := m.timelineAttachmentLines(35, full)
				if len(lines) != 1 || !strings.Contains(strings.ToLower(ansi.Strip(lines[0])), "file") || !strings.Contains(ansi.Strip(lines[0]), "2") || !strings.Contains(ansi.Strip(lines[0]), "show") {
					t.Fatalf("expected a single file count and toggle, got %q", ansi.Strip(strings.Join(lines, "\n")))
				}
				row := indexLineContaining(strings.Split(got, "\n"), "First paragraph")
				if !full {
					row--
				}
				rows := selectable()
				if row < 0 || row >= len(rows) || !strings.Contains(rows[row].Plain, "First paragraph") {
					t.Error("body does not align with mouse selection")
				}
				if !full && m.renderEmailPreviewFrame().DocumentStartLine != row {
					t.Error("native image origin displaced")
				}
				m.Update(keyRunes("]"))
				m.Update(keyRunes("s"))
				if !m.timeline.attachmentSavePrompt || !strings.HasSuffix(m.timeline.attachmentSaveInput.Value(), "routing.csv") {
					t.Fatal("save should target the second file while folded")
				}
				m.timeline.attachmentSaveWarning = "/a/very/long/path/leading/to/the/selected/file/routing.csv already exists. Suggested: /another/long/path/routing-1.csv"
				m.timeline.attachmentSaveInput.SetValue("~/Downloads/routing-1.csv")
				prompt := ansi.Strip(render())
				for _, piece := range []string{"routing.csv", "Save to:", "routing-1.csv", "already exists", "Esc", "First paragraph"} {
					if !strings.Contains(prompt, piece) {
						t.Errorf("save prompt missing %q:\n%s", piece, prompt)
						break
					}
				}
				if strings.Contains(prompt, "F9") {
					t.Error("file toggle should be hidden during text entry")
				}
				assertFitsHeight(t, size[1], prompt)
				assertFitsWidth(t, size[0], prompt)
				m.Update(keyCode(tea.KeyEscape))
				if m.timeline.attachmentSavePrompt || len(m.timelineAttachmentLines(35, full)) != 1 || m.timeline.selectedAttachment != 1 {
					t.Fatal("Esc should restore the folded list and the selected file")
				}
			})
		}
	}
}

func TestCompactReaderFileHints(t *testing.T) {
	m := compactReaderFixture(t, 80, 24)
	m.setFocusedPanel(panelTimeline)
	for _, width := range []int{28, 35, 78} {
		line := ansi.Strip(m.timelineAttachmentLines(width, false)[0])
		if !strings.Contains(line, "F9") || !strings.Contains(line, "Tab") || strings.Contains(line, "save") || ansi.StringWidth(line) > width {
			t.Errorf("file discovery at %d: %q", width, line)
		}
	}
	m.setFocusedPanel(panelPreview)
	line := ansi.Strip(m.timelineAttachmentLines(35, false)[0])
	if !strings.Contains(line, "[/]") || !strings.Contains(line, "save") {
		t.Errorf("missing navigation or save hint: %q", line)
	}
	m.currentFolder = virtualFolderAllMailOnly
	line = ansi.Strip(m.timelineAttachmentLines(35, false)[0])
	if !strings.Contains(line, "read only") || strings.Contains(line, "save") {
		t.Errorf("read-only file row: %q", line)
	}
	m.timeline.body.Attachments = nil
	if rows := m.timelineAttachmentLines(35, false); len(rows) != 0 {
		t.Error("no attachment should have no file row")
	}
}

func TestCompactReaderInvitation(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.timeline.body.Attachments[0].Filename = "invite.ics"
	m.timeline.body.ListUnsubscribe = "mailto:leave@example.org"
	m.timeline.selectedEmail.IsStarred = true
	m.classifications = map[string]string{"compact-mail": "important"}
	got := ansi.Strip(m.renderEmailPreview())
	for _, piece := range []string{"i ", "calendar", "unsubscribe", "Starred", "important", "First paragraph"} {
		if !strings.Contains(got, piece) {
			t.Errorf("missing %q in compact invitation:\n%s", piece, got)
			break
		}
	}
}

func TestCompactReaderOverridesAndRemaps(t *testing.T) {
	m := compactReaderFixture(t, 80, 24)
	if err := m.keyboard.ApplyCustomKeymap([]byte(`extends: default
bindings:
  timeline:
    normal:
      f10: mail.attachments_toggle
`)); err != nil {
		t.Fatal(err)
	}
	m.layoutPrefs.Attachments = "expanded"
	for _, full := range []bool{false, true} {
		rows := m.timelineAttachmentLines(35, full)
		heading := ansi.Strip(rows[0])
		for _, key := range []string{"F10", "hide", "[/]", "save"} {
			if !strings.Contains(heading, key) {
				t.Errorf("missing %q in expanded view %q", key, heading)
			}
		}
		if len(rows) < 3 || !strings.Contains(ansi.Strip(rows[2]), "routing.csv") {
			t.Error("missing second file in explicitly expanded list")
		}
	}
	m.layoutPrefs.Attachments = "folded"
	m.layoutPrefs.Mode = "comfortable"
	m.Update(tea.WindowSizeMsg{Width: 220, Height: 50})
	if rows := m.timelineAttachmentLines(90, false); len(rows) != 1 || !strings.Contains(ansi.Strip(rows[0]), "F10 show") {
		t.Error("folded preference did not override tall view")
	}
	if !strings.Contains(ansi.Strip(m.renderEmailPreview()), "AI tags: none") {
		t.Error("comfortable mode should keep the detailed metadata")
	}
}

func TestCompactReaderFileVerbAndPath(t *testing.T) {
	m := compactReaderFixture(t, 80, 18)
	m.timeline.selectedAttachment = 1
	heading := ansi.Strip(m.timelineAttachmentLines(35, false)[0])
	if !strings.Contains(heading, "[/] pick") || !strings.Contains(heading, "s save") || !strings.Contains(heading, "F9 show") {
		t.Errorf("missing action verb in %q", heading)
	}
	m.timeline.attachmentSavePrompt = true
	m.timeline.attachmentSaveInput.Focus()
	path := "/tmp/herald-reader/Downloads/herald-demo-routing.csv"
	m.timeline.attachmentSaveInput.SetValue(path)
	m.timeline.attachmentSaveInput.CursorEnd()
	lines := m.timelineAttachmentLines(35, false)
	if !strings.Contains(ansi.Strip(strings.Join(lines, "")), "Save to: "+path) {
		t.Errorf("path lost its folder: %q", ansi.Strip(strings.Join(lines, "\n")))
	}
	m.timeline.attachmentSaveInput.SetValue(strings.Repeat("東京/", 60) + "routing.csv")
	for _, pos := range []int{0, 123, len([]rune(m.timeline.attachmentSaveInput.Value()))} {
		m.timeline.attachmentSaveInput.SetCursor(pos)
		lines = m.timelineAttachmentLines(35, false)
		if len(lines) > 4 {
			t.Fatalf("save editor displaced body at %d: %d lines", pos, len(lines))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > 35 || strings.Contains(line, "\n") {
				t.Fatalf("save path exceeds reader at %d: %q", pos, ansi.Strip(line))
			}
		}
	}
}

func TestFoldedSaveHasRoomForBoundary(t *testing.T) {
	m := compactReaderFixture(t, 80, 24)
	m.timeline.attachmentSavePrompt = true
	m.timeline.attachmentSaveInput.SetValue("/tmp/selected.pdf")
	lines := m.timelineAttachmentLines(35, false)
	if !strings.Contains(ansi.Strip(lines[len(lines)-1]), "────") {
		t.Error("save destination and body need a lower rule at 24 rows")
	}
}
