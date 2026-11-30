package app

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

type labelTestBackend struct {
	stubBackend
	add, remove []string
	saveErr     error
}

func (b *labelTestBackend) MailLabels(models.MessageRef) ([]models.MailLabel, error) {
	return []models.MailLabel{{ID: "a", Name: "Later", Applied: true}, {ID: "b", Name: "Projects"}}, nil
}
func (b *labelTestBackend) ModifyMailLabels(_ models.MessageRef, add, remove []string) error {
	b.add = add
	b.remove = remove
	return b.saveErr
}
func TestMailLabelsShortcutOpensIndependentPicker(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.backend = &labelTestBackend{}
	m.activeTab = tabTimeline
	m.focusedPanel = panelTimeline
	m.loading = false
	m.timeline.emails = []*models.EmailData{{MessageID: "one", Subject: "Hello", Folder: "INBOX"}}
	m.updateTimelineTable()
	m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModAlt})
	if !strings.Contains(m.View().Content, "Provider labels") {
		t.Fatal("label shortcut did not open provider-label picker")
	}
}

func newLabelTestModel(t *testing.T) (*Model, *labelTestBackend) {
	m := makeSizedModel(t, 80, 24)
	b := &labelTestBackend{}
	m.backend = b
	m.activeTab = tabTimeline
	m.focusedPanel = panelTimeline
	m.loading = false
	m.currentFolder = "INBOX"
	m.timeline.emails = []*models.EmailData{{MessageID: "one", Subject: "Hello", Folder: "INBOX", IsStarred: true}}
	m.updateTimelineTable()
	return m, b
}
func TestMailLabelsSaveDeltasWithoutMovingInbox(t *testing.T) {
	m, b := newLabelTestModel(t)
	cmd := m.openMailLabels()
	m.Update(cmd())
	if !strings.Contains(stripANSI(m.View().Content), "[x] Later") {
		t.Fatal("existing membership missing")
	}
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyDown})
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	_, cmd = m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("no save command")
	}
	m.Update(cmd())
	if len(b.add) != 1 || b.add[0] != "b" || len(b.remove) != 1 || b.remove[0] != "a" {
		t.Fatalf("delta add=%v remove=%v", b.add, b.remove)
	}
	if len(m.timeline.emails) != 1 || m.timeline.emails[0].Folder != "INBOX" || !m.timeline.emails[0].IsStarred {
		t.Fatal("label save changed Inbox or star state")
	}
	if m.mailLabels != nil {
		t.Fatal("save did not close picker")
	}
}
func TestMailLabelsCancelIgnoresLateLoadsAndDoesNotMutate(t *testing.T) {
	m, b := newLabelTestModel(t)
	cmd := m.openMailLabels()
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	m.Update(cmd())
	if m.mailLabels != nil || len(b.add)+len(b.remove) != 0 {
		t.Fatal("cancelled load reopened picker or mutated mail")
	}
	cmd = m.openMailLabels()
	m.Update(cmd())
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEscape})
	if len(b.add)+len(b.remove) != 0 {
		t.Fatal("cancel saved changes")
	}
}
func TestMailLabelsProfilesAndLiteralFilter(t *testing.T) {
	for _, profile := range []string{"default", "vim", "emacs"} {
		t.Run(profile, func(t *testing.T) {
			m, _ := newLabelTestModel(t)
			cfg := &config.Config{}
			cfg.Keyboard.Profile = profile
			m.SetConfig(cfg)
			_, cmd := m.Update(tea.KeyPressMsg{Code: 'l', Mod: tea.ModAlt})
			if m.mailLabels == nil || cmd == nil {
				t.Fatalf("profile %s does not route labels", profile)
			}
			// Update may batch the modifier hint timer; load directly for the text-entry check.
			cmd = m.loadMailLabels(m.mailLabels)
			m.Update(cmd())
			m.handleMailLabelsKey(tea.KeyPressMsg{Code: 'j', Text: "j"})
			if m.mailLabels.input.Value() != "j" {
				t.Fatal("browse key escaped label filter")
			}
		})
	}
}

func TestMailLabelsHintsDoNotAdvertiseUnderlyingBrowseActions(t *testing.T) {
	m, _ := newLabelTestModel(t)
	cmd := m.openMailLabels()
	m.Update(cmd())
	hints := stripANSI(m.renderKeyHints())
	if !strings.Contains(hints, "toggle") || strings.Contains(hints, "reply") || strings.Contains(hints, "new") {
		t.Fatalf("incorrect modal hints: %s", hints)
	}
}

func TestMailLabelsSaveFailureKeepsChoicesForRetry(t *testing.T) {
	m, b := newLabelTestModel(t)
	cmd := m.openMailLabels()
	m.Update(cmd())
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	b.saveErr = fmt.Errorf("fixture offline")
	_, cmd = m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	if m.mailLabels == nil || m.mailLabels.selected["a"] || m.mailLabels.saving || !strings.Contains(m.View().Content, "fixture offline") {
		t.Fatal("failed save lost choices or error")
	}
	b.saveErr = nil
	_, cmd = m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	if m.mailLabels != nil {
		t.Fatal("retry failed")
	}
}
func TestMailLabelsCustomBindingAndHint(t *testing.T) {
	m, _ := newLabelTestModel(t)
	m.keyboard = NewKeyboardResolver(nil)
	if err := m.keyboard.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  timeline:\n    normal:\n      alt+z: mail.labels\n")); err != nil {
		t.Fatal(err)
	}
	m.Update(tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt})
	if m.mailLabels == nil {
		t.Fatal("custom label binding did not open picker")
	}
	if !strings.Contains(strings.ToLower(m.commandHelpKey("timeline", CommandMailLabels)), "z") {
		t.Fatal("help did not follow custom binding")
	}
}

func TestMailLabelsEmptyAndUnsupportedStatesFitNarrowWindow(t *testing.T) {
	m, _ := newLabelTestModel(t)
	m.backend = &stubBackend{}
	cmd := m.openMailLabels()
	m.Update(cmd())
	if !strings.Contains(m.View().Content, "unavailable") {
		t.Fatal("unsupported connection is silent")
	}
	assertFitsWidth(t, 80, m.View().Content)
	assertFitsHeight(t, 24, m.View().Content)
	m.receiveMailLabels(mailLabelsLoadedMsg{picker: m.mailLabels, labels: nil})
	if !strings.Contains(m.View().Content, "No user labels") {
		t.Fatal("missing empty label guidance")
	}
	_, cmd = m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		t.Fatal("empty label picker attempted save")
	}
}
func TestMailLabelsRemovingCurrentLabelClearsOnlyItsMessage(t *testing.T) {
	m, _ := newLabelTestModel(t)
	m.currentFolder = "Later"
	m.timeline.emails[0].Folder = "Later"
	m.timeline.selectedEmail = m.timeline.emails[0]
	cmd := m.openMailLabels()
	m.Update(cmd())
	m.handleMailLabelsKey(tea.KeyPressMsg{Code: ' ', Text: " "})
	_, cmd = m.handleMailLabelsKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	m.Update(cmd())
	if len(m.timeline.emails) != 0 || m.timeline.selectedEmail != nil {
		t.Fatal("removed label left stale row or detail")
	}
}
