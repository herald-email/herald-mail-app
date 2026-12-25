package app

import (
	"time"

	tea "charm.land/bubbletea/v2"
)

const modifierHintFallbackDuration = 1200 * time.Millisecond

type modifierHintExpiredMsg struct {
	Token int
}

type modifierHintLayer int

const (
	modifierHintNone modifierHintLayer = iota
	modifierHintShift
	modifierHintCtrl
	modifierHintAlt
)

func (m *Model) clearModifierHints() {
	m.activeHintMods = 0
	m.modifierHintMods = 0
	m.heldHintKeys = nil
	m.modifierHintFallbackToken++
}

func (m *Model) handleModifierHintPress(msg tea.KeyPressMsg) (tea.Cmd, bool) {
	if mod, ok := modifierKeyMod(msg.Code); ok {
		if m.heldHintKeys == nil {
			m.heldHintKeys = map[rune]tea.KeyMod{}
		}
		m.heldHintKeys[msg.Code] = mod
		m.activeHintMods |= mod
		m.modifierHintMods = 0
		m.modifierHintFallbackToken++
		return nil, true
	}
	mods := hintRelevantMods(msg.Mod)
	// A subsequent key's reported modifiers repair a missed release event.
	for code, mod := range m.heldHintKeys {
		if !mods.Contains(mod) {
			delete(m.heldHintKeys, code)
		}
	}
	m.activeHintMods = 0
	for _, mod := range m.heldHintKeys {
		m.activeHintMods |= mod
	}
	m.modifierHintMods = mods
	m.modifierHintFallbackToken++
	if mods == 0 {
		return nil, false
	}
	token := m.modifierHintFallbackToken
	return tea.Tick(modifierHintFallbackDuration, func(time.Time) tea.Msg { return modifierHintExpiredMsg{Token: token} }), false
}

func (m *Model) handleModifierHintRelease(msg tea.KeyReleaseMsg) {
	if _, ok := modifierKeyMod(msg.Key().Code); ok {
		delete(m.heldHintKeys, msg.Key().Code)
		m.activeHintMods = 0
		for _, mod := range m.heldHintKeys {
			m.activeHintMods |= mod
		}
		m.modifierHintMods = 0
		m.modifierHintFallbackToken++
	}
}

func (m *Model) activeModifierMods() tea.KeyMod {
	if mods := hintRelevantMods(m.activeHintMods); mods != 0 {
		return mods
	}
	return hintRelevantMods(m.modifierHintMods)
}

func (m *Model) activeModifierHintLayer() modifierHintLayer {
	if m.showSettings {
		return modifierHintNone
	}
	mods := hintRelevantMods(m.activeHintMods)
	if mods == 0 {
		mods = hintRelevantMods(m.modifierHintMods)
	}
	switch {
	case mods.Contains(tea.ModCtrl):
		return modifierHintCtrl
	case mods.Contains(tea.ModAlt):
		return modifierHintAlt
	case mods.Contains(tea.ModShift):
		return modifierHintShift
	default:
		return modifierHintNone
	}
}

func hintRelevantMods(mod tea.KeyMod) tea.KeyMod {
	var result tea.KeyMod
	if mod.Contains(tea.ModShift) {
		result |= tea.ModShift
	}
	if mod.Contains(tea.ModCtrl) {
		result |= tea.ModCtrl
	}
	if mod.Contains(tea.ModAlt) {
		result |= tea.ModAlt
	}
	return result
}

func modifierKeyMod(code rune) (tea.KeyMod, bool) {
	switch code {
	case tea.KeyLeftShift, tea.KeyRightShift:
		return tea.ModShift, true
	case tea.KeyLeftCtrl, tea.KeyRightCtrl:
		return tea.ModCtrl, true
	case tea.KeyLeftAlt, tea.KeyRightAlt, tea.KeyIsoLevel3Shift:
		return tea.ModAlt, true
	default:
		return 0, false
	}
}

func (m *Model) modifierHintText(_ modifierHintLayer, chrome ChromeState, defaultHints string) string {
	mods := m.activeModifierMods()
	prefix := []string{"[" + modifierNames(mods) + "]", m.modifierHelpHint(), m.modifierBackHint()}
	if m.pendingDeleteConfirm || m.pendingUnsubscribe || m.calendarDelete.Active || m.pendingComposeExitPrompt {
		return joinHintSegments(append(prefix, defaultHints)...)
	}
	actions := m.activeModifierActions(chrome, defaultHints)
	var matching []string
	seen := map[string]bool{}
	for _, action := range actions {
		if keyModifierMask(action.Key)&mods != mods || mods == 0 {
			continue
		}
		text := displayShortcutKey(action.Key, keyDisplayHelp) + ": " + action.Desc
		if !seen[text] {
			matching = append(matching, text)
			seen[text] = true
		}
	}
	if len(matching) == 0 {
		matching = append(matching, "No matching actions")
	}
	return joinHintSegments(append(prefix, matching...)...)
}

func (m *Model) ctrlModifierHintSegments(chrome ChromeState) []string {
	if m.activeTab == tabCompose {
		if m.composeAIReviewActive() {
			if m.composeAIShowOriginal {
				return []string{"tab: edit suggestion", "esc: discard", "ctrl+c: quit"}
			}
			return []string{"ctrl+l: accept", "ctrl+enter: accept", "esc: discard", "tab: original/suggestion", "ctrl+alt+c: show CC", "ctrl+alt+b: show BCC", "ctrl+c: quit"}
		}
		if m.composeAIJustAccepted {
			return []string{"ctrl+z: undo", "ctrl+s: send", "ctrl+c: quit"}
		}
		segments := []string{"Ctrl+Enter: send", "ctrl+s: send fallback", "ctrl+p: preview", "ctrl+x: editor", "ctrl+a: attach", "ctrl+alt+c: show CC", "ctrl+alt+b: show BCC", "ctrl+k: AI prompt", "ctrl+j: subject", "ctrl+c: quit"}
		if m.composeAIPanel && m.classifier == nil {
			segments = append([]string{"AI disabled"}, segments...)
		} else if m.composeAIPanel {
			segments = append([]string{"ctrl+t: translate", "ctrl+y: style", "ctrl+f: fix typos", "ctrl+n/e: length", "ctrl+z: " + m.composeAIHistoryLabel()}, segments...)
		}
		if m.composePreserved != nil {
			segments = append([]string{"ctrl+o: preserve mode"}, segments...)
		}
		return segments
	}
	if m.timeline.searchMode && m.activeTab == tabTimeline && m.timeline.searchFocus == timelineSearchFocusInput {
		return []string{"ctrl+i: server search", "ctrl+c: quit"}
	}
	if m.activeTab == tabCalendar {
		if (m.calendarView == calendarViewSearch || m.calendarView == calendarViewCrossSearch) && !m.calendarDetailOpen {
			return []string{"ctrl+c: quit", "ctrl+r: search", "ctrl+u: clear"}
		}

	}
	return []string{"ctrl+c: quit"}
}
