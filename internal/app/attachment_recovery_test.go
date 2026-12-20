package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type saveRecoveryBackend struct{ stubBackend }

func (*saveRecoveryBackend) GetAttachment(_, _ string) (*models.Attachment, error) {
	return nil, &os.PathError{Op: "open", Path: "source-part", Err: os.ErrNotExist}
}

func (*saveRecoveryBackend) SaveAttachment(a *models.Attachment, path string) error {
	return (&backend.LocalBackend{}).SaveAttachment(a, path)
}

func openSecondSave(t *testing.T, contacts, custom bool) (*Model, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	dir := filepath.Join(home, "Downloads")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	m := compactReaderFixture(t, 80, 18)
	body := m.timeline.body
	if contacts {
		m = contactsReader(t, 80, 18)
		openContactReaderFixture(t, m, 1)
		body = m.contactPreviewBody
	}
	if custom {
		if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  global:\n    normal:\n      f7: help.open\n")); err != nil {
			t.Fatal(err)
		}
	}
	m.backend = &saveRecoveryBackend{}
	body.Attachments[1].Data = []byte("only second")
	m.Update(keyRunes("]"))
	m.Update(keyRunes("s"))
	if f := m.activeReaderAttachments(); !f.attachmentSavePrompt || f.selectedAttachment != 1 {
		t.Fatal("expected second file selected in Save")
	}
	return m, dir
}

func TestAttachmentSaveRecoverInvalidParent(t *testing.T) {
	for _, tc := range []struct {
		name             string
		contacts, custom bool
	}{
		{"timeline", false, false}, {"timeline custom", false, true}, {"contacts", true, false}, {"contacts custom", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m, dir := openSecondSave(t, tc.contacts, tc.custom)
			f := m.activeReaderAttachments()
			file := filepath.Join(dir, "blocked.csv")
			if err := os.WriteFile(file, []byte("prior"), 0600); err != nil {
				t.Fatal(err)
			}
			typed := "~/Downloads/blocked.csv/subfolder/report.csv"
			f.attachmentSaveInput.SetValue(typed)
			f.attachmentSaveInput.SetCursor(13)
			_, cmd := m.Update(keyCode(tea.KeyEnter))
			if cmd != nil || !f.attachmentSavePrompt {
				t.Fatal("invalid path dispatched or closed")
			}
			key, hint := tea.KeyF12, "F12: help"
			if tc.custom {
				key, hint = tea.KeyF7, "F7: help"
			}
			check := func() {
				t.Helper()
				screen := stripANSI(m.View().Content)
				for _, s := range []string{"is a file", "folder", "blocked.csv", hint, "details", "Esc: cancel", "Save to:"} {
					if !strings.Contains(screen, s) {
						t.Errorf("missing %q in save", s)
					}
				}
				if strings.Contains(screen, "stat /") || strings.Index(screen, "is a file") > strings.Index(screen, "Save to:") {
					t.Errorf("error must lead with the cause")
				}
				if f.attachmentSaveInput.Value() != typed || f.attachmentSaveInput.Position() != 13 || f.selectedAttachment != 1 {
					t.Errorf("selection or path changed: %q at %d", f.attachmentSaveInput.Value(), f.attachmentSaveInput.Position())
				}
			}
			check()
			m.Update(keyCode(key))
			help := stripANSI(m.View().Content)
			if !m.showHelp || !strings.Contains(help, "not a directory") || strings.Contains(help, "switch tabs") {
				t.Error("Help lacks the underlying reason or advertises unavailable actions")
			}
			m.Update(keyCode(tea.KeyEscape))
			for i := 0; i < 2; i++ {
				for _, sz := range [][2]int{{50, 15}, {80, 24}, {80, 18}} {
					m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
				}
				if f.selectedAttachment != 1 || f.attachmentSaveInput.Value() != typed || f.attachmentSaveInput.Position() != 13 {
					t.Fatal("resize lost selected CSV or typed path and caret")
				}
			}
			m.Update(keyCode(tea.KeyEscape))
			if f.attachmentSavePrompt || f.selectedAttachment != 1 {
				t.Fatal("cancel lost the file")
			}
			if got, err := os.ReadFile(file); err != nil || string(got) != "prior" {
				t.Error("existing file changed")
			}
		})
	}
}

func TestAttachmentSaveMissingFolderAndRetry(t *testing.T) {
	m, dir := openSecondSave(t, false, false)
	f := m.activeReaderAttachments()
	f.attachmentSaveInput.SetValue("~/Downloads/missing/second.csv")
	if _, cmd := m.Update(keyCode(tea.KeyEnter)); cmd != nil || !f.attachmentSavePrompt || !strings.Contains(stripANSI(m.View().Content), "missing") || !strings.Contains(f.attachmentSaveWarning, "folder") {
		t.Fatal("missing folder should stay editable with a useful cause")
	}
	if _, err := os.Stat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
		t.Error("created a missing folder")
	}
	m.Update(keyCode(tea.KeyEnd))
	m.Update(tea.PasteMsg{Content: "x"})
	if f.attachmentSaveWarning != "" || !strings.HasSuffix(f.attachmentSaveInput.Value(), "csvx") {
		t.Fatal("paste should clear stale warning")
	}
	f.attachmentSaveInput.SetValue("~/Downloads/final.csv")
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if cmd == nil {
		t.Fatal("missing retry command")
	}
	m.Update(cmd())
	if got, err := os.ReadFile(filepath.Join(dir, "final.csv")); err != nil || string(got) != "only second" {
		t.Fatalf("wrong saved file %q: %v", got, err)
	}
}

func TestAttachmentSaveLateFailure(t *testing.T) {
	for _, scenario := range []string{"retry", "contacts retry", "existing", "changed file", "changed surface", "new prompt", "confirmation", "quick reply", "list focus", "source"} {
		t.Run(scenario, func(t *testing.T) {
			m, dir := openSecondSave(t, scenario == "contacts retry", false)
			if scenario == "source" {
				m.timeline.body.Attachments[1].Data = nil
			}
			f := m.activeReaderAttachments()
			parent := filepath.Join(dir, "temporary")
			if err := os.Mkdir(parent, 0700); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(parent, "target.csv")
			f.attachmentSaveInput.SetValue(path)
			f.attachmentSaveInput.SetCursor(5)
			_, cmd := m.Update(keyCode(tea.KeyEnter))
			if cmd == nil || f.attachmentSavePrompt {
				t.Fatal("expected real save dispatch")
			}
			if scenario == "existing" {
				if err := os.WriteFile(path, []byte("prior"), 0600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Rename(parent, parent+"-moved"); err != nil {
				t.Fatal(err)
			}
			switch scenario {
			case "confirmation":
				m.pendingDeleteConfirm = true
			case "quick reply":
				m.timeline.quickReplyOpen = true
			case "list focus":
				m.setFocusedPanel(panelTimeline)
			case "changed file":
				m.Update(keyRunes("["))
			case "changed surface":
				m.activeTab = tabContacts
			case "new prompt":
				m.Update(keyRunes("s"))
				f.attachmentSaveInput.SetValue("new.csv")
			}
			m.statusMessage = "unchanged"
			m.Update(cmd())
			switch scenario {
			case "source":
				if f.attachmentSavePrompt || !strings.Contains(m.statusMessage, "source-part") {
					t.Error("failed source fetch misidentified as invalid destination")
				}
			case "retry", "contacts retry":
				if !f.attachmentSavePrompt || f.attachmentSaveInput.Value() != path || f.attachmentSaveInput.Position() != 5 || !strings.Contains(f.attachmentSaveWarning, "folder") {
					t.Error("late path failure lost the editor and caret")
				}
			case "existing":
				if !f.attachmentSavePrompt || !strings.HasSuffix(f.attachmentSaveInput.Value(), "target (1).csv") {
					t.Error("late collision missing safe alternative")
				}
				if got, _ := os.ReadFile(path); string(got) != "prior" {
					t.Error("existing data changed")
				}
			default:
				if m.statusMessage != "unchanged" || f.attachmentSavePrompt != (scenario == "new prompt") || (scenario == "new prompt" && f.attachmentSaveInput.Value() != "new.csv") {
					t.Error("old result took over a different file, reader or prompt")
				}
			}
		})
	}
}

func TestAttachmentSaveSmallWindowProtectsPrompt(t *testing.T) {
	for name, input := range map[string]tea.Msg{"paste": tea.PasteMsg{Content: "x"}, "accept": keyCode(tea.KeyEnter), "cancel": keyCode(tea.KeyEscape)} {
		t.Run(name, func(t *testing.T) {
			m, _ := openSecondSave(t, false, false)
			f := m.activeReaderAttachments()
			path := f.attachmentSaveInput.Value()
			m.Update(tea.WindowSizeMsg{Width: 50, Height: 15})
			_, cmd := m.Update(input)
			if cmd != nil || !f.attachmentSavePrompt || f.attachmentSaveInput.Value() != path {
				t.Error("input reached hidden destination")
			}
			m.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
			if !m.quitConfirmationActive() {
				t.Error("Ctrl+C must still arm quit")
			}
			m.Update(tea.WindowSizeMsg{Width: 80, Height: 18})
			if !strings.Contains(stripANSI(m.View().Content), "Save to:") || f.attachmentSaveInput.Value() != path {
				t.Error("resize did not restore prompt")
			}
		})
	}
}
