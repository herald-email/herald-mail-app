package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// Use the same decoder and event conversions as Bubble Tea's terminal reader.
// This proves protocol bytes, not merely hand-constructed modifier messages.
func decodedModifierEvents(t *testing.T, input string) []tea.Msg {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	events := make(chan uv.Event, 32)
	if err := uv.NewTerminalReader(strings.NewReader(input), "xterm-kitty").StreamEvents(ctx, events); err != nil {
		t.Fatal(err)
	}
	close(events)
	var msgs []tea.Msg
	for e := range events {
		switch e := e.(type) {
		case uv.KeyPressEvent:
			msgs = append(msgs, tea.KeyPressMsg(e))
		case uv.KeyReleaseEvent:
			msgs = append(msgs, tea.KeyReleaseMsg(e))
		case uv.BlurEvent:
			msgs = append(msgs, tea.BlurMsg(e))
		case uv.KeyboardEnhancementsEvent:
			msgs = append(msgs, tea.KeyboardEnhancementsMsg(e))
		default:
			t.Fatalf("unexpected decoder event %T: %#v", e, e)
		}
	}
	return msgs
}

func TestModifierKittyProtocolPressAndRelease(t *testing.T) {
	m := modifierHintTimelineModel(t)
	msgs := decodedModifierEvents(t, "\x1b[?31u\x1b[57442;5:1u\x1b[57441;6:1u\x1b[57441;5:3u\x1b[57442;1:3u")
	want := []tea.KeyMod{tea.ModCtrl, tea.ModCtrl | tea.ModShift, tea.ModCtrl, 0}
	n := 0
	for _, msg := range msgs {
		m.Update(msg)
		if _, ok := msg.(tea.KeyboardEnhancementsMsg); ok {
			continue
		}
		if n >= len(want) || m.activeModifierMods() != want[n] {
			t.Fatalf("event %d: mods=%v want=%v", n, m.activeModifierMods(), want)
		}
		n++
	}
	if n != 4 || !m.keyEventTypes {
		t.Fatalf("decoded %d key events; event-type support=%v", n, m.keyEventTypes)
	}
	if strings.Contains(stripANSI(m.renderKeyHints()), "[Ctrl]") {
		t.Fatal("footer did not recover after decoded release")
	}
}

func TestModifierLegacyProtocolTimeoutAndStaleToken(t *testing.T) {
	if !newHeraldView("").ReportFocus {
		t.Fatal("terminal focus reports are not requested for lost-release recovery")
	}
	m := modifierHintTimelineModel(t)
	msgs := decodedModifierEvents(t, "\x1bx")
	if len(msgs) != 1 {
		t.Fatalf("legacy event count=%d", len(msgs))
	}
	_, cmd := m.Update(msgs[0])
	if m.activeModifierMods() != tea.ModAlt || cmd == nil {
		t.Fatal("legacy Alt sequence did not activate fallback")
	}
	expired := calendarImmediateMessagesForTest(cmd)
	if len(expired) != 1 {
		t.Fatalf("expiry messages=%#v", expired)
	}
	m.Update(tea.KeyPressMsg{Code: 'x', Mod: tea.ModCtrl})
	m.Update(expired[0])
	if m.activeModifierMods() != tea.ModCtrl {
		t.Fatal("stale timeout cleared newer modifier state")
	}
	m.Update(modifierHintExpiredMsg{Token: m.modifierHintFallbackToken})
	if m.activeModifierMods() != 0 {
		t.Fatal("current fallback timeout did not clear modifiers")
	}
	m.Update(tea.KeyPressMsg{Code: tea.KeyLeftCtrl})
	for _, msg := range decodedModifierEvents(t, "\x1b[O") {
		m.Update(msg)
	}
	if m.activeModifierMods() != 0 {
		t.Fatal("focus loss retained held modifiers")
	}
}
