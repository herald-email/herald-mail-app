package app

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestComposeCompactAssist(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.classifier = &stubClassifier{}
	m.Update(keyCtrl('n'))
	bar := stripANSI(m.renderComposeAIBar(76))
	if !strings.Contains(strings.ToLower(bar), "ctrl+k") || !strings.Contains(bar, "Assist") || strings.ContainsAny(bar, "…\n") || strings.Contains(bar, "cust") {
		t.Fatalf("expected a complete Assist shortcut without a clipped prompt, got %q", bar)
	}
	m.Update(keyCtrl('k'))
	m.composeAIInput.SetValue("Explain the next steps in one sentence")
	bar = stripANSI(m.renderComposeAIBar(76))
	if !m.composeAIInput.Focused() || !strings.Contains(bar, m.composeAIInput.Value()) {
		t.Fatalf("prompt lost the instruction: %q", bar)
	}
	assertFitsWidth(t, 76, bar)
	m.Update(keyCtrl('t'))
	if !strings.Contains(stripANSI(m.renderComposeAIBar(76)), "Translate:") {
		t.Fatal("translate shortcut should still open the language menu")
	}
}

func TestComposeFilePickerHints(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.Update(keyCtrl('n'))
	m.composeBody.SetValue("Draft text")
	m.Update(keyCtrl('a'))
	hints := strings.ToLower(stripANSI(m.renderKeyHints()))
	for _, want := range []string{"tab: complete", "↑/↓: move", "enter: choose", "esc: cancel"} {
		if !strings.Contains(hints, want) || strings.Contains(hints, "send") {
			t.Fatalf("picker should show its own controls including %q: %q", want, hints)
		}
	}
	root := t.TempDir()
	want := writeCompletionFixture(t, root, "notes.txt")
	m.attachmentPathInput.SetValue(filepath.Join(root, "not"))
	m.Update(keyCode(tea.KeyTab))
	if got := m.attachmentPathInput.Value(); got != want {
		t.Fatalf("Tab completed %q, want %q", got, want)
	}
	if view := stripANSI(m.renderMainView()); !strings.Contains(view, "notes.txt") {
		t.Fatalf("long paths must retain the filename and cursor:\n%s", view)
	}
	m.Update(keyCode(tea.KeyEsc))
	if m.attachmentInputActive || len(m.composeAttachments) != 0 || !strings.Contains(stripANSI(m.renderKeyHints()), "send") {
		t.Fatal("Esc should return to Compose without adding a file")
	}
	m.Update(keyCtrl('a'))
	m.attachmentPathInput.SetValue(filepath.Join(root, "missing.txt"))
	_, cmd := m.handleComposeKey(keyCode(tea.KeyEnter))
	m.Update(cmd())
	view := stripANSI(m.renderMainView())
	if !strings.Contains(view, "Attach error") || m.composeBody.Value() != "Draft text" || len(m.composeAttachments) != 0 {
		t.Fatalf("missing file should report an error and preserve the draft:\n%s", view)
	}
	m.Update(keyCtrl('a'))
	m.attachmentPathInput.SetValue(want)
	_, cmd = m.handleComposeKey(keyCode(tea.KeyEnter))
	m.Update(cmd())
	if m.attachmentInputActive || len(m.composeAttachments) != 1 || m.composeAttachments[0].Filename != "notes.txt" || strings.Contains(m.composeStatus, "Attach error") {
		t.Fatalf("retry should add only the chosen file and clear stale errors, status %q", m.composeStatus)
	}
}

func TestComposeFileSelectionBelongsToCurrentDraft(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.Update(keyCtrl('n'))
	root := t.TempDir()
	chosen := writeCompletionFixture(t, root, "notes.txt")
	selectFile := func(path string) tea.Cmd {
		m.Update(keyCtrl('a'))
		m.attachmentPathInput.SetValue(path)
		_, cmd := m.handleComposeKey(keyCode(tea.KeyEnter))
		return cmd
	}
	delayed := selectFile(chosen)
	missing := selectFile(filepath.Join(root, "missing.txt"))
	m.clearComposeFieldsForBlankMessage()
	m.composeStatus = "new message"
	m.Update(delayed())
	m.Update(missing())
	if len(m.composeAttachments) != 0 || m.composeStatus != "new message" {
		t.Fatal("delayed attachment result changed the next draft")
	}
	m.Update(selectFile(chosen)())
	if len(m.composeAttachments) != 1 || m.composeAttachments[0].Path != chosen {
		t.Fatal("current draft lost its own selection")
	}
}
