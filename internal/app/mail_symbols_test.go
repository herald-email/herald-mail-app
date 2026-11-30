package app

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestMailMarkersReserveStableCellsAcrossStates(t *testing.T) {
	for _, read := range []bool{false, true} {
		for _, starred := range []bool{false, true} {
			email := &models.EmailData{IsRead: read, IsStarred: starred}
			got := timelineSenderIndicators(defaultTheme, email)
			if ansi.StringWidth(got) != 4 || timelineSenderIndicatorWidth(email) != 4 {
				t.Errorf("read=%v starred=%v: marker width=%d budget=%d", read, starred, ansi.StringWidth(got), timelineSenderIndicatorWidth(email))
			}
		}
	}
}

func TestStarredPreviewHasTextualState(t *testing.T) {
	email := &models.EmailData{Subject: "Message", IsStarred: true}
	lines := renderPreviewHeaderLinesWithTheme(defaultTheme, email, nil, "", false, "", 70, true)
	if !strings.Contains(stripANSI(strings.Join(lines, "\n")), "Starred:") {
		t.Fatalf("preview lacks explicit starred state: %v", lines)
	}
}

func TestPlainMailSymbolsAndThemeChanges(t *testing.T) {
	disabled := false
	cfg := &config.Config{Theme: config.ThemeConfig{Symbols: &disabled}}
	theme, _ := ResolveThemeForConfig(cfg, "")
	email := &models.EmailData{IsRead: false, IsStarred: true}
	if got := stripANSI(timelineSenderIndicators(theme, email)); got != "![S]" {
		t.Fatalf("plain marker=%q", got)
	}
	if got := timelineSubjectText(theme, "Report", true); got != "[file] Report" {
		t.Fatalf("attachment=%q", got)
	}
	if got := mailSymbolPrefix(theme, threadExpandedPrefix+threadReplyPrefix); got != "v < " {
		t.Fatalf("thread=%q", got)
	}
	if got := mailStarStatus(theme, true); got != "Starred" {
		t.Fatalf("status=%q", got)
	}
	m := makeSizedModel(t, 80, 24)
	m.SetConfig(cfg)
	if err := m.SetLaunchTheme("herald-light"); err != nil {
		t.Fatal(err)
	}
	if !m.theme.PlainMailSymbols {
		t.Fatal("palette override reset symbol preference")
	}
}

func TestMailSymbolsSettingsDefaultAndReload(t *testing.T) {
	s := NewSettings(SettingsModePanel, &config.Config{})
	if !s.mailSymbols {
		t.Fatal("symbols are not default-on")
	}
	s.mailSymbols = false
	cfg := s.buildConfig()
	if cfg.Theme.SymbolsEnabled() {
		t.Fatal("settings did not save plain text choice")
	}
	reloaded := NewSettings(SettingsModePanel, cfg)
	if reloaded.mailSymbols {
		t.Fatal("plain text choice lost on reload")
	}
	s.mailSymbols = true
	if cfg.Theme.SymbolsEnabled() {
		t.Fatal("later settings edits changed saved preference")
	}
}

func TestTimelineTruncationUsesCellsAndPreservesGraphemes(t *testing.T) {
	for _, text := range []string{"📎 Report", "中文標題", "e\u0301lan", "👩‍👩‍👧‍👦 family", "🇯🇵 report"} {
		for width := 0; width < 14; width++ {
			got := timelineFitText(text, width)
			if ansi.StringWidth(got) > width {
				t.Fatalf("%q at %d overflows: %q", text, width, got)
			}
		}
	}
	for _, tc := range []struct {
		text  string
		width int
		want  string
	}{{"👩‍👩‍👧‍👦X", 1, ""}, {"👩‍👩‍👧‍👦X", 2, "👩‍👩‍👧‍👦"}, {"e\u0301X", 1, "e\u0301"}, {"🇯🇵X", 2, "🇯🇵"}} {
		if got := timelineFitText(tc.text, tc.width); got != tc.want {
			t.Fatalf("split grapheme: %q != %q", got, tc.want)
		}
	}
}

func TestMailSymbolsRefreshRowsWithoutMovingSelection(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.timeline.emails = []*models.EmailData{
		{MessageID: "first", Sender: "Alice", Subject: "Report", IsStarred: true, HasAttachments: true},
		{MessageID: "second", Sender: "Bob", Subject: "Other"},
	}
	m.updateTimelineTable()
	m.timelineTable.SetCursor(1)
	theme := m.theme
	theme.PlainMailSymbols = true
	m.applyTheme(theme)
	if m.timelineTable.Cursor() != 1 {
		t.Fatal("symbol toggle moved cursor")
	}
	rows := m.timelineTable.Rows()
	if !strings.Contains(stripANSI(rows[0][1]), "[S]") || !strings.Contains(stripANSI(rows[0][2]), "[file]") {
		t.Fatalf("cached rows did not update: %v", rows)
	}
	theme.PlainMailSymbols = false
	m.applyTheme(theme)
	if m.timelineTable.Cursor() != 1 || !strings.Contains(stripANSI(m.timelineTable.Rows()[0][1]), "★") {
		t.Fatal("restoring symbols lost cursor or marker")
	}
}
