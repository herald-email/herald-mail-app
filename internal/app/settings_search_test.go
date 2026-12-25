package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func findPanelSetting(t *testing.T, height int, q string) *Settings {
	t.Helper()
	s := NewSettings(SettingsModePanel, nil)
	s.setSize(80, height)
	for _, r := range "/" + q {
		s = updateSettingsForTest(t, s, keyRunes(string(r)))
	}
	return s
}

func TestSettingsSearchOpensMatchingLayoutField(t *testing.T) {
	for _, height := range []int{18, 24} {
		for _, tc := range []struct {
			query, field string
			index        int
		}{
			{"spacing", "Spacing", 0}, {"COMPACT", "Spacing", 0}, {"comfortable", "Spacing", 0},
			{"attachments", "Attachments", 1}, {"show files", "Attachments", 1}, {"folded", "Attachments", 1},
		} {
			t.Run(fmt.Sprintf("%s/%d", tc.query, height), func(t *testing.T) {
				s := findPanelSetting(t, height, tc.query)
				view := stripANSI(s.renderPanel())
				requireHintSegments(t, view, "/"+tc.query, "1 match", "Layout", tc.field)
				s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEnter))
				if s.panelSection != settingsPanelSectionLayout || s.form.GetFocusedField() != s.panelLists[tc.index] {
					t.Fatalf("wrong destination for %q:\n%s", tc.query, stripANSI(s.renderPanel()))
				}
				requireHintSegments(t, stripANSI(s.renderPanel()), "┃ "+tc.field)
				if s.layoutPrefs.Mode != "auto" || s.layoutPrefs.Attachments != "auto" {
					t.Fatal("search changed preferences")
				}
				s = updateSettingsForTest(t, s, keyCode(tea.KeyDown))
				for _, size := range [][2]int{{220, 50}, {50, 15}, {80, height}} {
					s.setSize(size[0], size[1])
				}
				if s.form.GetFocusedField() != s.panelLists[tc.index] {
					t.Fatal("resize lost setting focus")
				}
				s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEsc))
				if s.panelSection != settingsPanelSectionMenu || s.layoutPrefs.Mode != "auto" || s.layoutPrefs.Attachments != "auto" {
					t.Fatal("Esc failed to discard the edit")
				}
				requireHintSegments(t, stripANSI(s.renderPanel()), "/"+tc.query, tc.field)
				requireHintSegments(t, s.keyHints(), "esc: clear filter")
				s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEsc))
				if s.done || string(s.menu.matches()[s.menu.cursor].section) != string(settingsPanelSectionLayout) {
					t.Fatal("clearing filter lost category")
				}
				requireHintSegments(t, stripANSI(s.renderPanel()), "Layout", "Signature")
			})
		}
	}
}

func TestSettingsSearchNoMatchCannotOpenStaleCategory(t *testing.T) {
	for _, h := range []int{18, 24} {
		s := findPanelSetting(t, h, "ZZZXX?")
		for _, msg := range []tea.KeyPressMsg{keyCode(tea.KeyEnter), keyCode(tea.KeyUp), keyCode(tea.KeyDown), keyCode(tea.KeyTab), keyCtrl('d'), keyCode(tea.KeyEnter)} {
			panel, hints := stripANSI(s.renderPanel()), s.keyHints()
			requireHintSegments(t, panel, "/ZZZXX?", "No matching settings")
			requireHintSegments(t, hints, "esc: clear filter")
			if strings.Contains(hints, "enter:") || strings.Contains(panel, "↑ up") {
				t.Fatal("empty filter advertised a stale selection")
			}
			s = updateSettingsForTest(t, s, msg)
			if s.done || s.panelSection != settingsPanelSectionMenu {
				t.Fatal("empty filter opened a category")
			}
		}
		s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEsc))
		if s.done || settingsFocusedFieldIsFilteringForTest(t, s) {
			t.Fatal("Esc must return to the menu")
		}
		requireHintSegments(t, stripANSI(s.renderPanel()), "Accounts", "Keyboard")
		s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEnter))
		if s.panelSection != settingsPanelSectionAccounts {
			t.Fatal("clearing empty filter lost the original category")
		}
	}
}

func TestSettingsSearchPreservesCategoryNavigation(t *testing.T) {
	s := findPanelSetting(t, 18, "theme")
	requireHintSegments(t, stripANSI(s.renderPanel()), "2 matches", "Theme Selection", "Theme Editor")
	s = updateSettingsForTest(t, s, keyCode(tea.KeyDown))
	s = updateSettingsForTest(t, s, keyCode(tea.KeyEsc))
	if settingsFocusedFieldIsFilteringForTest(t, s) {
		t.Fatal("Esc did not apply filter")
	}
	requireHintSegments(t, stripANSI(s.renderPanel()), "/theme", "2 matches")
	s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEnter))
	if s.panelSection != settingsPanelSectionThemeEditor {
		t.Fatal("applied filter lost selection")
	}
}

func TestSettingsSearchPasteAndFieldLabels(t *testing.T) {
	for q, section := range map[string]settingsPanelSection{
		"offline cache": settingsPanelSectionSync, "week starts on": settingsPanelSectionCalendar,
		"image style": settingsPanelSectionThemeSelection, "custom keymap": settingsPanelSectionKeyboard,
		"email signature": settingsPanelSectionSign, "show files": settingsPanelSectionLayout,
	} {
		t.Run(q, func(t *testing.T) {
			s := findPanelSetting(t, 24, "")
			s = updateSettingsForTest(t, s, tea.PasteMsg{Content: q})
			requireHintSegments(t, stripANSI(s.renderPanel()), "/"+q, "1 match")
			s, _ = updateAndPumpSettingsForTest(t, s, keyCode(tea.KeyEnter))
			if section == settingsPanelSectionSync && s.menu.details && s.menu.matches()[s.menu.cursor].section == section && s.savedValues(section)[s.menu.row].inline == "cache" {
				return
			}
			if s.panelSection != section {
				t.Fatalf("got %q, want %q", s.panelSection, section)
			}
		})
	}
}

func TestSettingsSearchSingleResultAndLongQuery(t *testing.T) {
	s := findPanelSetting(t, 18, "spacing")
	checkSingle := func() {
		t.Helper()
		view := stripANSI(s.renderPanel())
		requireHintSegments(t, view, "1 match", "Spacing")
		if strings.Contains(view, "↑ up") || strings.Contains(s.keyHints(), "↑/↓") {
			t.Fatalf("one result advertised navigation:\n%s\n%s", view, s.keyHints())
		}
	}
	checkSingle()
	s = updateSettingsForTest(t, s, keyCode(tea.KeyEsc))
	checkSingle()
	s = updateSettingsForTest(t, s, keyRunes("/"))
	s = updateSettingsForTest(t, s, tea.PasteMsg{Content: strings.Repeat("郵便", 60) + "tail"})
	for _, w := range []int{220, 60, 80} {
		s.setSize(w, 18)
		view := stripANSI(s.renderPanel())
		assertFitsWidth(t, w, view)
		requireHintSegments(t, view, "0 matches", "tail", "No matching settings")
	}
}
