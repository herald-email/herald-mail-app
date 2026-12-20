package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"gopkg.in/yaml.v3"
)

func timelineWidthFixture(t *testing.T, width int, plain bool) *Model {
	t.Helper()
	m := makeSizedModel(t, width, 24)
	m.showSidebar = false
	m.setFocusedPanel(panelTimeline)
	m.timeline.emails = []*models.EmailData{
		{MessageID: "1", Sender: "李 春", Subject: "東京 会議 • 日程確認", HasAttachments: true, IsStarred: true},
		{MessageID: "2", Sender: "Amélie", Subject: "📬 Mail for José 🌐", IsRead: true},
		{MessageID: "3", Sender: "Bao", Subject: "報告 📄 週次ファイル", IsStarred: true},
		{MessageID: "4", Sender: "Dee", Subject: "Build 🔧 ready", HasAttachments: true, IsRead: true},
		{MessageID: "5", Sender: "Alex", Subject: "Plain note", IsRead: true},
	}
	m.timeline.selectedMessageIDs = map[string]bool{timelineSelectionKey(m.timeline.emails[0]): true}
	theme := m.theme
	theme.PlainMailSymbols = plain
	m.applyTheme(theme)
	m.updateTableDimensions(width, 24)
	m.timelineTable.SetCursor(0)
	return m
}

func TestTimelineColumnUnknownTerminal(t *testing.T) {
	for _, plain := range []bool{false, true} {
		t.Run(fmt.Sprintf("plain=%v", plain), func(t *testing.T) {
			m := timelineWidthFixture(t, 80, plain)
			view := stripANSI(m.renderTimelineView())
			flags, file := "›✓  ●★", "+ 東京"
			if plain {
				flags, file = ">✓  ![S]", "[file] 東京"
			}
			if !strings.Contains(view, flags) || !strings.Contains(view, file) || strings.Contains(view, "📎") {
				t.Fatalf("uncertain-width marker or lost states:\n%s", view)
			}
			if !plain && !strings.Contains(view, "Subject (+ file)") {
				t.Fatal("compact file indicator has no visible explanation")
			}
			for _, text := range []string{"東京 会議 • 日程確認", "李 春", "Amélie", "[emoji] Mail for José [emoji]", "報告 [emoji] 週次ファイル", "Build [emoji] ready", "Plain note"} {
				if !strings.Contains(view, text) {
					t.Fatalf("missing compatible text %q:\n%s", text, view)
				}
			}
			// Width substitution belongs only to drawing the list. The source,
			// stored row data, and the reader must still contain the original.
			email := m.timeline.emails[1]
			if email.Subject != "📬 Mail for José 🌐" || !strings.Contains(strings.Join(renderPreviewHeaderLines(email, nil, "", false, 80, true), "\n"), email.Subject) {
				t.Fatal("fallback changed the actual subject or its reader")
			}
			found := false
			for _, r := range m.timelineTable.Rows() {
				if r[2] == email.Subject {
					found = true
				}
			}
			if !found {
				t.Fatal("literal subject disappeared from cached table rows")
			}
			for _, h := range []int{18, 24, 26} {
				m.updateTableDimensions(80, h)
				for i := range m.timeline.emails {
					m.timelineTable.SetCursor(i)
					m.timeline.emails[i].IsStarred = !m.timeline.emails[i].IsStarred
					m.timeline.emails[i].HasAttachments = !m.timeline.emails[i].HasAttachments
					m.updateTimelineTable()
					for _, line := range strings.Split(stripANSI(m.renderTimelineView()), "\n") {
						if want := m.timelineTable.Width() + 2; ansi.StringWidth(line) != want {
							t.Fatalf("border mismatch, width %d want %d: %q", ansi.StringWidth(line), want, line)
						}
					}
				}
			}
		})
	}
}

func TestTimelineColumnCapabilityRefresh(t *testing.T) {
	m := timelineWidthFixture(t, 80, false)
	m.timelineTable.SetCursor(3)
	for _, mode := range []ansi.ModeSetting{ansi.ModePermanentlyReset, ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet} {
		m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: mode})
		view := stripANSI(m.renderTimelineView())
		wide := mode != ansi.ModePermanentlyReset
		if strings.Contains(view, "📬 Mail for José 🌐") != wide || strings.Contains(view, "📎 東京") != wide || strings.Contains(view, "Subject (+ file)") == wide || m.timelineTable.Cursor() != 3 || len(m.timeline.selectedMessageIDs) != 1 {
			t.Fatalf("unreliable capability handling (%v):\n%s", mode, view)
		}
	}
	theme := m.theme
	theme.PlainMailSymbols = true
	m.applyTheme(theme)
	view := stripANSI(m.renderTimelineView())
	if !strings.Contains(view, "📬 Mail for José 🌐") || !strings.Contains(view, "[file] 東京") || strings.Contains(view, "📎") || strings.Contains(view, "(+ file)") {
		t.Fatalf("user's plain marker preference lost:\n%s", view)
	}
}

func TestTimelineColumnFocusAndGrouping(t *testing.T) {
	for _, w := range []int{60, 80, 120, 220} {
		m := timelineWidthFixture(t, w, false)
		for _, panel := range []int{panelTimeline, panelPreview, panelTimeline} {
			if panel == panelPreview {
				m.timeline.selectedEmail = m.timeline.emails[0]
				m.updateTableDimensions(w, 24)
			}
			m.setFocusedPanel(panel)
			line := stripANSI(strings.Split(m.renderTimelineView(), "\n")[0])
			label := "Focus: List"
			if panel == panelPreview {
				label = "Focus: Reader"
			}
			if !strings.Contains(line, label) || !strings.Contains(line, "Thread") || !strings.Contains(line, "G") || ansi.StringWidth(line) > w {
				t.Fatalf("focus or grouping missing at %d: %q", w, line)
			}
		}
	}
}

func TestTimelineColumnWideEmojiSetting(t *testing.T) {
	var cfg config.Config
	if err := yaml.Unmarshal([]byte("theme:\n  wide_emoji: true\n"), &cfg); err != nil {
		t.Fatal(err)
	}
	s := openSettingsPanelCategoryForTest(t, NewSettings(SettingsModePanel, &cfg), "Theme Selection")
	for range 3 {
		s = updateSettingsForTest(t, s, huh.NextField())
	}
	view := renderSettingsViewForTest(t, s, 80, 18)
	if !strings.Contains(view, "Wide emoji in Timeline") {
		t.Fatalf("no field at 80x18:\n%s", view)
	}
	saved, err := yaml.Marshal(s.buildConfig().Theme)
	if err != nil || !strings.Contains(string(saved), "wide_emoji: true") {
		t.Fatalf("lost emoji setting: %v %s", err, saved)
	}
	m := timelineWidthFixture(t, 80, false)
	m.applyThemeConfig(s.buildConfig())
	if err := m.SetLaunchTheme("herald-light"); err != nil {
		t.Fatal(err)
	}
	view = stripANSI(m.renderTimelineView())
	if !strings.Contains(view, "📬 Mail for José 🌐") || !strings.Contains(view, "📎 東京") {
		t.Fatalf("width preference ignored:\n%s", view)
	}
	s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyRight))
	saved, _ = yaml.Marshal(s.buildConfig().Theme)
	if strings.Contains(string(saved), "wide_emoji: true") {
		t.Fatal("Right did not select Auto")
	}
	s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEsc))
	saved, _ = yaml.Marshal(s.buildConfig().Theme)
	if !strings.Contains(string(saved), "wide_emoji: true") {
		t.Fatal("Esc did not restore width preference")
	}
}

func TestTimelineColumnSplitHeader(t *testing.T) {
	m := timelineWidthFixture(t, 80, false)
	m.timeline.selectedEmail = m.timeline.emails[2]
	m.updateTableDimensions(80, 24)
	m.setFocusedPanel(panelPreview)
	if got := stripANSI(m.renderEmailPreview()); !strings.Contains(got, "報告 [] 週次ファイル") {
		t.Fatalf("unstable split header:\n%s", got)
	}
	rows := m.timelineSplitPreviewSelectableRows()
	found := false
	for _, row := range rows {
		if strings.Contains(row.Plain, "報告 📄 週次ファイル") {
			found = true
		}
	}
	if !found {
		t.Fatal("copy lost original emoji")
	}
	m.timeline.fullScreen = true
	if !strings.Contains(stripANSI(m.renderFullScreenEmail()), "報告 📄 週次ファイル") {
		t.Fatal("full reader lost original emoji")
	}
	m.timeline.fullScreen = false
	m.Update(tea.ModeReportMsg{Mode: ansi.ModeUnicodeCore, Value: ansi.ModeSet})
	if !strings.Contains(stripANSI(m.renderEmailPreview()), "報告 📄 週次ファイル") {
		t.Fatal("capable split reader lost original emoji")
	}
}

func TestTimelineColumnFocusOwners(t *testing.T) {
	m := timelineWidthFixture(t, 80, false)
	m.Update(keyRunes("S"))
	if !m.showSettings || strings.Contains(stripANSI(m.View().Content), "Focus: List") {
		t.Fatal("inactive Timeline claims focus under Settings")
	}
	_, cmd := m.Update(keyCode(tea.KeyEsc))
	if cmd == nil {
		t.Fatal("Settings did not request cancellation")
	}
	m.Update(cmd())
	m.Update(keyRunes("/"))
	if got := stripANSI(m.renderTimelineView()); !strings.Contains(got, "Focus: Search") {
		t.Fatal("search input needs an accurate focus label")
	}
}

func TestTimelineColumnPictographs(t *testing.T) {
	for _, text := range []string{"星★の書類", "a\u0301", "🄯", "✉ Welcome", "▶ Update", "No changes", "│ ✓ › ● ★ ↳"} {
		if got := timelineCompatibleText(text, "[]"); got != text {
			t.Fatalf("stable text changed from %q to %q", text, got)
		}
	}
	for _, text := range []string{"📬", "👩‍💻", "🏳️‍🌈", "🇯🇵", "❤️"} {
		if got := timelineCompatibleText(text, "[]"); got != "[]" {
			t.Errorf("split grapheme %q became %q", text, got)
		}
	}
}
