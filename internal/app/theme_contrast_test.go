package app

import (
	"image/color"
	"math"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"github.com/charmbracelet/x/ansi"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// Compare the colors of the rendered cells, including any background supplied
// by the enclosing selection or the screen after an ANSI reset.
func TestRGBContactAndRewriteContrast(t *testing.T) {
	for _, theme := range selectedBuiltInThemes {
		t.Run(theme.Name, func(t *testing.T) {
			m := &Model{theme: theme, activeTab: tabContacts}
			m.contactsFiltered = []models.ContactData{
				{DisplayName: "Alice", Email: "a@work.io", Company: "Maple", EmailCount: 271},
				{DisplayName: "Bruno", Email: "b@work.io", Company: "Cedar", EmailCount: 482},
			}
			for _, width := range []int{80, 120, 220} {
				screen := uv.NewScreenBuffer(width, 24)
				content := theme.RenderScreen(m.renderContactsTab(width, 24), width, 24)
				uv.NewStyledString(content).Draw(screen, screen.Bounds())
				fields := []string{"Alice", "271", "Bruno", "482"}
				if width >= 120 {
					fields = append(fields, "a@work.io", "b@work.io")
				}
				if width == 220 {
					fields = append(fields, "Maple", "Cedar")
				}
				for _, field := range fields {
					checkCellContrast(t, screen, field)
				}
			}

			diff := wordDiffWithTheme(theme, "Meet Tuesday", "Meet Thursday")
			screen := uv.NewScreenBuffer(60, 1)
			uv.NewStyledString(theme.RenderScreen(diff, 60, 1)).Draw(screen, screen.Bounds())
			removed := checkCellContrast(t, screen, "Tuesday")
			added := checkCellContrast(t, screen, "Thursday")
			if removed.Attrs&uv.AttrStrikethrough == 0 || added.Attrs&uv.AttrStrikethrough != 0 {
				t.Error("only the removed word should be struck through")
			}
		})
	}
}

func TestContactAndRewriteColorsRespectUserOverrides(t *testing.T) {
	theme := ThemeByName("sonokai-signal")
	err := applyThemeOverrides(&theme, map[string]config.ThemeOverride{
		"chrome.tab_active":         {Background: "#aabbcc"},
		"contacts.selected_email":   {Foreground: "#002244"},
		"contacts.selected_company": {Foreground: "#330033"},
		"diff.delete":               {Foreground: "#ffffee", Background: "#700011"},
	})
	if err != nil {
		t.Fatal(err)
	}
	m := &Model{theme: theme, activeTab: tabContacts}
	m.contactsFiltered = []models.ContactData{{Email: "a@work.io", DisplayName: "Alice", Company: "Maple"}}
	content := m.renderContactsTab(220, 24)
	for _, want := range []string{
		themeStyle("#002244", "#aabbcc").Style().Render("a@work.io"),
		themeStyle("#330033", "#aabbcc").Style().Render("Maple"),
	} {
		if !strings.Contains(content, want) {
			t.Errorf("selected row missing custom colors for %q", ansi.Strip(want))
		}
	}
	want := themeStyle("#ffffee", "#700011", "strike").Style().Render("Tuesday")
	if !strings.Contains(wordDiffWithTheme(theme, "Meet Tuesday", "Meet Thursday"), want) {
		t.Error("rewrite lost custom deletion colors or strikethrough")
	}
}

func checkCellContrast(t *testing.T, screen uv.ScreenBuffer, field string) uv.Style {
	t.Helper()
	for _, line := range screen.Lines {
		text := line.String()
		if pos := strings.Index(text, field); pos >= 0 {
			style := line[ansi.StringWidth(text[:pos])].Style
			if style.Fg == nil || style.Bg == nil {
				t.Fatalf("%q lacks an explicit RGB pair at width %d", field, screen.Width())
			}
			fg, bg := relativeLuminance(style.Fg), relativeLuminance(style.Bg)
			ratio := (max(fg, bg) + 0.05) / (min(fg, bg) + 0.05)
			t.Logf("%d %s %.4f", screen.Width(), field, ratio)
			if ratio < 4.5 {
				t.Errorf("%q contrast at width %d is %.2f:1, want at least 4.5:1", field, screen.Width(), ratio)
			}
			return style
		}
	}
	t.Fatalf("missing %q at width %d", field, screen.Width())
	return uv.Style{}
}

func relativeLuminance(c color.Color) float64 {
	linear := func(channel uint32) float64 {
		s := float64(channel) / 65535
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	r, g, b, _ := c.RGBA()
	return 0.2126*linear(r) + 0.7152*linear(g) + 0.0722*linear(b)
}

func TestRGBFooterContrast(t *testing.T) {
	for _, theme := range selectedBuiltInThemes {
		t.Run(theme.Name, func(t *testing.T) {
			screen := uv.NewScreenBuffer(80, 1)
			content := renderChromeLines([]string{"?: help  │  Enter: open"}, 80, theme.Chrome.HintBar)
			uv.NewStyledString(theme.RenderScreen(content, 80, 1)).Draw(screen, screen.Bounds())
			checkCellContrast(t, screen, "Enter")
			checkCellContrast(t, screen, "open")
		})
	}
}

func TestRGBReaderAttachmentContrast(t *testing.T) {
	for _, theme := range selectedBuiltInThemes {
		t.Run(theme.Name, func(t *testing.T) {
			m := &Model{theme: theme, activeTab: tabTimeline, focusedPanel: panelPreview}
			m.timeline.selectedEmail = &models.EmailData{MessageID: "files"}
			m.timeline.bodyMessageID = "files"
			m.timeline.body = &models.EmailBody{Attachments: []models.Attachment{{Filename: "first.pdf"}, {Filename: "second.txt"}}}
			for width, label := range map[int]string{35: "files", 60: "Attachments"} {
				lines := m.timelineAttachmentLines(width, false)
				screen := uv.NewScreenBuffer(width, len(lines))
				content := theme.RenderScreen(strings.Join(lines, "\n"), width, len(lines))
				uv.NewStyledString(content).Draw(screen, screen.Bounds())
				for _, field := range []string{label, "save", "hide", "first.pdf", "second.txt"} {
					checkCellContrast(t, screen, field)
				}
			}
		})
	}
}

func TestSettingsLayoutContrast(t *testing.T) {
	for _, theme := range selectedBuiltInThemes {
		t.Run(theme.Name, func(t *testing.T) {
			m := makeSizedModel(t, 80, 24)
			m.theme = theme
			panel := m.newSettingsPanel(settingsPanelSectionLayout, "")
			content := theme.RenderScreen(panel.View().Content, 80, 24)
			screen := uv.NewScreenBuffer(80, 24)
			uv.NewStyledString(content).Draw(screen, screen.Bounds())
			for _, text := range []string{"Spacing", "Attachments", "Auto", "Save", "Cancel"} {
				checkCellContrast(t, screen, text)
			}
		})
	}
}
