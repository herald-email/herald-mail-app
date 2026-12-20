package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestTimelineReadingCursorAndMailStates(t *testing.T) {
	for _, theme := range []Theme{inheritedTheme, ThemeByName("sonokai-signal")} {
		for _, plain := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/plain=%v", theme.Name, plain), func(t *testing.T) {
				m := makeSizedModel(t, 120, 30)
				m.timeline.unicodeCore = true
				theme.PlainMailSymbols = plain
				m.applyTheme(theme)
				m.showSidebar = false
				m.setFocusedPanel(panelTimeline)
				cursor := &models.EmailData{MessageID: "a", Sender: "Alice", Subject: "Contract", IsStarred: true, HasAttachments: true}
				m.timeline.emails = []*models.EmailData{
					cursor,
					{MessageID: "b", Sender: "Bruno", Subject: "Schedule", IsStarred: true},
					{MessageID: "c", Sender: "Carol", Subject: "Report", IsRead: true},
				}
				m.timeline.selectedMessageIDs = map[string]bool{timelineSelectionKey(cursor): true}
				m.updateTableDimensions(120, 30)
				m.updateTimelineTable()
				m.timelineTable.SetCursor(0)
				view := m.renderTimelineView()
				line := ansi.Strip(rawLineContaining(view, "Alice"))
				cursorMark, flags, file := "›", "●★", "📎"
				if plain {
					cursorMark, flags, file = ">", "![S]", "[file]"
				}
				for _, mark := range []string{cursorMark + "✓", flags, file} {
					if !strings.Contains(line, mark) {
						t.Errorf("missing %q on current row %q", mark, line)
					}
				}
				screen := uv.NewScreenBuffer(120, 30)
				uv.NewStyledString(view).Draw(screen, screen.Bounds())
				for _, l := range screen.Lines {
					text := l.String()
					if strings.Contains(text, "Alice") {
						// Ultraviolet stores wide grapheme styles only on their leading cell.
						for x := 1; x <= m.timelineTable.Width(); x += max(1, l[x].Width) {
							style := l[x].Style
							if (theme.Name == "inherited" && style.Attrs&uv.AttrReverse == 0) || (theme.Name != "inherited" && style.Bg == nil) {
								t.Errorf("selection gap at column %d in %q", x, text)
								break
							}
						}
					}
					for word, bold := range map[string]bool{"Bruno": true, "Schedule": false, "Carol": false} {
						if idx := strings.Index(text, word); idx >= 0 {
							style := l[ansi.StringWidth(text[:idx])].Style
							if (style.Attrs&uv.AttrBold != 0) != bold {
								t.Errorf("%s bold should be %v", word, bold)
							}
						}
					}
				}
			})
		}
	}
}

func TestTimelineReadingMailPreservesUserGraphemes(t *testing.T) {
	m := makeSizedModel(t, 220, 50)
	m.timeline.emails = []*models.EmailData{
		{MessageID: "a", Sender: "Jose\u0301 👩‍💻 <a@example.org>", Subject: "£30 🎉\r\n\x1b[31mFees\x1b[0m\u202e!"},
	}
	m.updateTimelineTable()
	row := m.timelineTable.Rows()[0]
	if !strings.Contains(ansi.Strip(row[1]), "Jose\u0301 👩‍💻") || row[2] != "£30 🎉 Fees!" {
		t.Fatalf("unsafe or lost user text in %q", row)
	}
}

func TestTimelineReadingAttachmentsAcrossViews(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	for _, size := range [][2]int{{80, 24}, {220, 50}} {
		for _, full := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d/full=%v", size[0], full), func(t *testing.T) {
				w, h := size[0], size[1]
				m := makeSizedModel(t, w, h)
				m.layoutPrefs.Attachments = "expanded"
				email := &models.EmailData{MessageID: "mail", Sender: "Casey", Subject: "Itinerary", IsStarred: true, HasAttachments: true}
				m.timeline.emails = []*models.EmailData{email}
				m.timeline.selectedEmail = email
				m.timeline.bodyMessageID = email.MessageID
				m.timeline.body = &models.EmailBody{
					To:          strings.Repeat("passenger@example.org, ", 8),
					TextPlain:   "First stop\nSecond stop\nThird stop\nFourth stop\nFifth stop\n" + strings.Repeat("Details\n", 50),
					Attachments: []models.Attachment{{Filename: "checklist.txt"}, {Filename: "routing.csv"}},
				}
				m.timeline.fullScreen = full
				m.updateTableDimensions(w, h)
				m.updateTimelineTable()
				m.setFocusedPanel(panelPreview)
				if full {
					m.setFocusedPanel(panelTimeline)
				}
				view := func() string {
					if full {
						return m.renderFullScreenEmail()
					}
					return m.renderEmailPreview()
				}
				got := ansi.Strip(view())
				for _, word := range []string{"Casey", "Itinerary", "checklist.txt", "routing.csv", "First stop", "Fifth stop", "save"} {
					if !strings.Contains(got, word) {
						t.Errorf("missing %q in\n%s", word, got)
						break
					}
				}
				if full {
					footer := strings.Split(strings.TrimSpace(got), "\n")
					if last := footer[len(footer)-1]; !strings.Contains(last, "save") || !strings.Contains(last, "[") || !strings.Contains(last, "exit") {
						t.Errorf("missing file or exit key in %q", last)
					}
				}
				m.Update(keyRunes("]"))
				m.Update(keyRunes("s"))
				if !m.timeline.attachmentSavePrompt || !strings.HasSuffix(m.timeline.attachmentSaveInput.Value(), "routing.csv") {
					t.Fatal("save must target the selected second file")
				}
				prompt := ansi.Strip(view())
				if !strings.Contains(prompt, "Save to:") || !strings.Contains(prompt, "First stop") || strings.Count(prompt, "\n")+1 > h {
					t.Errorf("save prompt displaced body or not shown\n%s", prompt)
				}
				m.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
				if m.timeline.attachmentSavePrompt || m.timeline.fullScreen != full {
					t.Fatal("cancel should return to same reader")
				}
			})
		}
	}
}

// The recipient list and metadata must leave room for a file picker and a
// useful part of the message, even when the selected file is off the first page.
func TestTimelineReadingCrowdedMessage(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.layoutPrefs.Attachments = "expanded"
	email := &models.EmailData{MessageID: "busy", Sender: "Herald Attachments", Subject: "Step 3: Open and save attachments", HasAttachments: true}
	m.timeline.emails = []*models.EmailData{email}
	m.timeline.selectedEmail = email
	m.timeline.bodyMessageID = email.MessageID
	m.timeline.body = &models.EmailBody{
		To:        strings.Repeat("A. Reader <reader@example.org>, ", 60),
		TextPlain: "Walkthrough\nMore information\n" + strings.Repeat("Details\n", 50),
	}
	for i := 1; i <= 12; i++ {
		m.timeline.body.Attachments = append(m.timeline.body.Attachments, models.Attachment{Filename: fmt.Sprintf("file-%02d.txt", i)})
	}
	m.updateTableDimensions(80, 24)
	m.updateTimelineTable()
	m.setFocusedPanel(panelPreview)
	m.timeline.selectedAttachment = 11
	for _, full := range []bool{false, true} {
		m.timeline.fullScreen = full
		var view string
		var selectable []previewSelectableRow
		if full {
			view = m.renderFullScreenEmail()
			selectable = m.timelineFullScreenSelectableRows()
		} else {
			view = m.renderEmailPreview()
			selectable = m.timelineSplitPreviewSelectableRows()
		}
		plain := ansi.Strip(view)
		for _, want := range []string{"attachments", "12/12 file-12.txt", "Walkthrough", "More information"} {
			if !strings.Contains(plain, want) {
				t.Errorf("full=%v missing %q in %q", full, want, plain)
			}
		}
		if strings.Count(view, "\n")+1 > 24 {
			t.Errorf("full=%v reader taller than window", full)
		}
		bodyRow := indexLineContaining(strings.Split(plain, "\n"), "Walkthrough")
		if !full {
			bodyRow--
		} // panel border
		if bodyRow < 0 || bodyRow >= len(selectable) || !strings.Contains(selectable[bodyRow].Plain, "Walkthrough") {
			t.Errorf("full=%v body and mouse selection disagree at row %d", full, bodyRow)
		}
	}
}
