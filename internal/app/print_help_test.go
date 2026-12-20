package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/printing"
)

func openTestPrintDialog(t *testing.T, w, h int, contacts bool) (*Model, *fakePreviewPrinter) {
	t.Helper()
	m, printer := printTestModel()
	t.Cleanup(m.cleanup)
	if contacts {
		m.activeTab = tabContacts
		m.contactFocusPanel = 1
		m.contactPreviewBody = m.timeline.body
		m.contactPreviewEmail = m.timeline.selectedEmail
		m.timeline.selectedEmail, m.timeline.body = nil, nil
	}
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m.Update(keyRunes("p"))
	if !m.previewPrintChooser || m.previewPrintRemote {
		t.Fatal("expected Print Preview, external images off")
	}
	return m, printer
}

func TestPrintHelpReturn(t *testing.T) {
	for _, size := range [][2]int{{120, 40}, {80, 24}, {80, 18}, {60, 15}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, p := openTestPrintDialog(t, size[0], size[1], true)
			email, body := m.contactPreviewEmail, m.contactPreviewBody
			m.Update(keyRunes("i"))
			view := stripANSI(m.View().Content)
			requireHintSegments(t, view, "[ ON ]", "Esc cancel", "?: help", "system print dialog")
			assertFitsWidth(t, size[0], view)
			assertFitsHeight(t, size[1], view)
			if !strings.Contains(view, "╰") {
				t.Fatal("print chooser bottom border clipped")
			}
			m.Update(keyRunes("?"))
			view = stripANSI(m.View().Content)
			requireHintSegments(t, view, "Shortcut Help - Print Preview", "back to Print", "Remote Images")
			if strings.Contains(view, "switch tabs") {
				t.Fatal("Print Help advertised inactive workspaces")
			}
			m.Update(keyRunes("/"))
			for _, r := range "print" {
				m.Update(keyRunes(string(r)))
			}
			view = stripANSI(m.View().Content)
			requireHintSegments(t, view, "Search shortcuts · print", "Original Visual", "Remote Images")
			for _, k := range []string{"1", "2", "3", "4", "5", "i"} {
				m.Update(keyRunes(k))
			}
			if m.helpSearch != "print12345i" || !m.previewPrintRemote || !m.previewPrintChooser || m.previewPrintBusy {
				t.Fatal("typing reached the chooser")
			}
			m.Update(keyCode(tea.KeyEnter))
			m.Update(keyRunes("1"))
			if !m.showHelp || !m.previewPrintChooser || m.previewPrintBusy || len(p.requests) != 0 {
				t.Fatal("digit in filtered Help reached the printer")
			}
			m.Update(keyCode(tea.KeyEsc))
			if m.showHelp || !m.previewPrintRemote || !m.previewPrintChooser {
				t.Fatal("Back lost print choice")
			}
			m.Update(keyCode(tea.KeyEsc))
			if m.previewPrintChooser || m.contactPreviewBody != body || m.contactPreviewEmail != email || m.contactFocusPanel != 1 || m.activeTab != tabContacts {
				t.Fatal("Back lost Contacts message")
			}
		})
	}
}

func TestPrintHelpOwnsInput(t *testing.T) {
	m, p := openTestPrintDialog(t, 80, 18, true)
	m.Update(keyCode(tea.KeyF1))
	if m.activeTab != tabContacts || !m.previewPrintChooser {
		t.Fatal("function key reached workspace behind Print")
	}
	m.Update(tea.MouseClickMsg{X: 14, Y: 0, Button: tea.MouseLeft})
	if m.activeTab != tabContacts {
		t.Fatal("click reached tabs behind Print")
	}
	m.Update(keyCode(tea.KeyF12))
	m.Update(keyRunes("/"))
	m.Update(tea.PasteMsg{Content: "print"})
	requireHintSegments(t, stripANSI(m.View().Content), "Search shortcuts · print", "Original Visual")
	m.Update(tea.MouseClickMsg{X: 14, Y: 0, Button: tea.MouseLeft})
	m.Update(keyCode(tea.KeyEsc))
	if !m.showHelp || m.helpSearchActive || m.helpSearch != "" || m.activeTab != tabContacts {
		t.Fatal("search exit must restore Help only")
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.showHelp || !m.previewPrintChooser || m.previewPrintRemote {
		t.Fatal("Help exit changed Print defaults")
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.previewPrintChooser || m.contactPreviewEmail == nil || len(p.requests) != 0 {
		t.Fatal("print cancel failed")
	}
}

func TestPrintHelpFullScreen(t *testing.T) {
	m, p := openTestPrintDialog(t, 80, 24, false)
	m.timeline.fullScreen = true
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f7: help.open\n")); err != nil {
		t.Fatal(err)
	}
	view := stripANSI(m.View().Content)
	requireHintSegments(t, view, "F7: help", "Esc cancel", "system print dialog")
	if strings.Contains(view, "Ctrl+R: reply") || strings.Contains(view, "exit full-screen") {
		t.Fatal("reader actions leaked into Print")
	}
	m.Update(keyCode(tea.KeyF7))
	requireHintSegments(t, stripANSI(m.View().Content), "Shortcut Help - Print Preview", "back to Print")
	m.Update(keyCode(tea.KeyEsc))
	if !m.timeline.fullScreen || !m.previewPrintChooser || m.showHelp {
		t.Fatal("lost full-screen print chooser")
	}
	_, cmd := m.Update(keyRunes("3"))
	if cmd == nil || !m.previewPrintBusy {
		t.Fatal("explicit choice must still open the system dialog")
	}
	for _, msg := range collectCommandMessagesForTest(cmd) {
		if result, ok := msg.(PreviewPrintMsg); ok {
			m.Update(result)
		}
	}
	if len(p.requests) != 1 || p.requests[0].Theme != printing.ThemeGitHub || p.requests[0].AllowRemoteImages {
		t.Fatal("unexpected print request")
	}
}

func TestHelpAboveOtherDialogs(t *testing.T) {
	for _, name := range []string{"Accounts", "Report Problem"} {
		t.Run(name, func(t *testing.T) {
			m, _ := printTestModel()
			t.Cleanup(m.cleanup)
			m.showAccountSwitcher = name == "Accounts"
			m.showProblemReport = name == "Report Problem"
			m.Update(keyRunes("?"))
			if !strings.Contains(stripANSI(m.View().Content), "Shortcut Help - "+name) {
				t.Fatalf("Help hidden below %s", name)
			}
			m.Update(keyRunes("/"))
			m.Update(tea.PasteMsg{Content: "cancel"})
			m.Update(keyCode(tea.KeyEsc))
			m.Update(keyCode(tea.KeyEsc))
			if m.showHelp || (!m.showAccountSwitcher && !m.showProblemReport) {
				t.Fatalf("lost %s", name)
			}
			m.Update(keyCode(tea.KeyEsc))
			if m.showAccountSwitcher || m.showProblemReport || m.timeline.selectedEmail == nil {
				t.Fatalf("did not restore reader from %s", name)
			}
		})
	}
}

func TestPrintHelpSizeWarningCoversDialog(t *testing.T) {
	m, _ := openTestPrintDialog(t, 80, 24, true)
	m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
	if !strings.Contains(stripANSI(m.View().Content), "too narrow") {
		t.Fatal("missing size warning")
	}
	m.Update(keyRunes("1"))
	if !m.previewPrintChooser || m.previewPrintBusy {
		t.Fatal("a number reached invisible Print Preview")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m.Update(keyRunes("?"))
	m.Update(keyRunes("/"))
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 12})
	m.Update(tea.PasteMsg{Content: "hidden"})
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	if !m.helpSearchActive || m.helpSearch != "" {
		t.Fatal("paste reached invisible query")
	}
}
