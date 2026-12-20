package app

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestRenderEmailPreview_AttachmentsHaveDividerAndBodyGap(t *testing.T) {
	m := makeSizedModel(t, 160, 40)
	m.activeTab = tabTimeline
	m.focusedPanel = panelPreview
	m.timeline.previewWidth = 80
	m.timeline.selectedEmail = &models.EmailData{
		MessageID: "msg-attach",
		Sender:    "sender@example.com",
		Subject:   "Attachment spacing",
		Date:      time.Date(2026, 5, 7, 12, 0, 0, 0, time.UTC),
		Folder:    "INBOX",
	}
	m.timeline.bodyMessageID = "msg-attach"
	m.timeline.body = &models.EmailBody{
		TextPlain: "Body starts here.\n\nSecond paragraph.",
		Attachments: []models.Attachment{
			{Filename: "invoice.pdf", MIMEType: "application/pdf", Size: 1024},
			{Filename: "report.pdf", MIMEType: "application/pdf", Size: 2048},
		},
	}

	m.theme = ThemeByName("sonokai-signal")
	for _, full := range []bool{false, true} {
		m.timeline.fullScreen = full
		render := m.renderEmailPreview
		if full {
			render = m.renderFullScreenEmail
		}
		raw := render()
		lines := strings.Split(stripANSI(raw), "\n")
		title := indexLineContaining(lines, "Attachments (2)")
		last := indexLineContaining(lines, "report.pdf")
		body := indexLineContaining(lines, "Body starts here")
		if title < 0 || last != title+2 || body < last+2 || !strings.Contains(lines[last+1], "──────") {
			t.Errorf("full=%v: expected a titled list and lower rule before the body: %q", full, lines[:min(10, len(lines))])
			continue
		}
		if !full && body < last+3 {
			t.Error("wide split lost the gap between the rule and the message")
		}
		for _, word := range []string{"Attachments (2)", "invoice.pdf", "report.pdf", "save"} {
			line := rawLineContaining(raw, word)
			if line == stripANSI(line) {
				t.Errorf("full=%v: %s needs visible styling", full, word)
			}
		}
	}
}

func TestReaderFileControlsFollowFocus(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.layoutPrefs.Attachments = "expanded"
	m.activeTab = tabTimeline
	m.theme = ThemeByName("sonokai-signal")
	m.timeline.selectedEmail = &models.EmailData{MessageID: "files"}
	m.timeline.bodyMessageID = "files"
	m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "一.pdf"}, {Filename: "two.txt"}}}
	check := func(want, absent string) {
		t.Helper()
		lines := m.timelineAttachmentLines(35, false)
		if len(lines) == 0 {
			t.Fatal("missing attachments")
		}
		heading := ansi.Strip(lines[0])
		if !strings.Contains(heading, want) || strings.Contains(heading, absent) || !strings.Contains(ansi.Strip(lines[len(lines)-1]), "──────") {
			t.Errorf("want %q, no %q and a bottom rule, got %q", want, absent, ansi.Strip(strings.Join(lines, "\n")))
		}
		for _, line := range lines {
			if ansi.StringWidth(line) > 35 || strings.Contains(line, "\n") {
				t.Fatalf("wrapped row %q", line)
			}
		}
	}
	m.focusedPanel = panelTimeline
	check("Tab", "save")
	m.focusedPanel = panelPreview
	check("[/]", "Tab")
	m.timeline.body.Attachments = m.timeline.body.Attachments[:1]
	check("save", "[/]")
	m.currentFolder = virtualFolderAllMailOnly
	check("read only", "save")
	m.currentFolder = "INBOX"
	m.timeline.attachmentSavePrompt = true
	check("cancel", "[/]")
	m.timeline.attachmentSavePrompt = false
	m.timeline.body.Attachments = nil
	if lines := m.timelineAttachmentLines(35, false); len(lines) > 0 {
		t.Errorf("unexpected empty file block: %v", lines)
	}
}

func indexLineContaining(lines []string, needle string) int {
	for i, line := range lines {
		if strings.Contains(line, needle) {
			return i
		}
	}
	return -1
}

func rawLineContaining(rendered, needle string) string {
	for _, line := range strings.Split(rendered, "\n") {
		if strings.Contains(stripANSI(line), needle) {
			return line
		}
	}
	return ""
}
