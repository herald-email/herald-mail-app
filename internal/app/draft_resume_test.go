package app

import (
	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
	"time"
)

func draftResumeFixture(t *testing.T, profile string) (*Model, *models.EmailData) {
	t.Helper()
	b := &timelineDraftBackend{body: &models.EmailBody{To: "to@example.com", CC: "cc@example.com", BCC: "bcc@example.com", Subject: "Saved note", TextPlain: "Keep my draft", Attachments: []models.Attachment{{Filename: "note.txt", Data: []byte("attachment"), Size: 10}}}}
	m := New(b, nil, "me@example.com", nil, false)
	cfg := &config.Config{}
	cfg.Keyboard.Profile = profile
	m.SetConfig(cfg)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m.loading = false
	m.activeTab = tabTimeline
	m.focusedPanel = panelTimeline
	draft := &models.EmailData{MessageID: "resume-draft", UID: 42, Folder: "DRAFT", IsDraft: true, Subject: "Saved note", Date: time.Now()}
	m.timeline.emails = []*models.EmailData{draft}
	m.updateTimelineTable()
	m.timelineTable.SetCursor(0)
	return m, draft
}

func TestEnterResumesFocusedDraftAcrossProfilesAndContexts(t *testing.T) {
	for _, profile := range []string{keyboardProfileDefault, keyboardProfileVim, keyboardProfileEmacs} {
		for _, context := range []string{"list", "preview", "search"} {
			t.Run(profile+"/"+context, func(t *testing.T) {
				m, draft := draftResumeFixture(t, profile)
				if context == "preview" {
					m.focusedPanel = panelPreview
					m.timeline.selectedEmail = draft
				}
				if context == "search" {
					m.timeline.searchMode = true
					m.timeline.searchFocus = timelineSearchFocusResults
				}
				_, cmd, _ := m.handleTimelineKey(tea.KeyPressMsg{Code: tea.KeyEnter})
				if cmd == nil {
					t.Fatal("Enter did not load draft for editing")
				}
				msg := cmd()
				loaded, ok := msg.(TimelineDraftBodyMsg)
				if !ok {
					t.Fatalf("Enter returned %T, want draft load", msg)
				}
				m.handleTimelineMsg(loaded)
				if m.activeTab != tabCompose || m.composeBody.Value() != "Keep my draft" || m.composeBCC.Value() != "bcc@example.com" || m.lastDraftUID != 42 || m.lastDraftFolder != "DRAFT" || len(m.composeAttachments) != 1 || string(m.composeAttachments[0].Data) != "attachment" {
					t.Fatal("resume lost draft content or identity")
				}
			})
		}
	}
}

func TestDraftResumeIsPrimaryHint(t *testing.T) {
	m, draft := draftResumeFixture(t, keyboardProfileDefault)
	for _, panel := range []int{panelTimeline, panelPreview} {
		m.focusedPanel = panel
		if panel == panelPreview {
			m.timeline.selectedEmail = draft
		}
		hints := stripANSI(m.renderKeyHints())
		if !strings.Contains(hints, "Resume draft") {
			t.Fatalf("missing primary resume hint: %s", hints)
		}
	}
}

func TestDraftResumePreservesPreviewAndThreadExpansion(t *testing.T) {
	m, draft := draftResumeFixture(t, keyboardProfileDefault)
	_, cmd, _ := m.handleTimelineKey(tea.KeyPressMsg{Code: tea.KeyRight})
	if m.activeTab != tabTimeline || m.timeline.selectedEmail != draft || cmd == nil {
		t.Fatal("secondary preview no longer works")
	}
	if _, ok := cmd().(EmailBodyMsg); !ok {
		t.Fatal("preview started draft editing")
	}
	m, draft = draftResumeFixture(t, keyboardProfileDefault)
	other := *draft
	other.MessageID = "second-draft"
	other.UID = 43
	other.Date = other.Date.Add(-time.Minute)
	m.timeline.emails = append(m.timeline.emails, &other)
	m.updateTimelineTable()
	m.handleTimelineKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if m.activeTab != tabTimeline || len(m.timelineTable.Rows()) != 2 {
		t.Fatal("ambiguous thread did not expand")
	}
}

func TestDraftResumeDoesNotEditReadOnlyDiagnostic(t *testing.T) {
	m, _ := draftResumeFixture(t, keyboardProfileDefault)
	m.currentFolder = virtualFolderAllMailOnly
	_, cmd, _ := m.handleTimelineKey(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd != nil {
		if _, ok := cmd().(TimelineDraftBodyMsg); ok {
			t.Fatal("read-only draft resumed")
		}
	}
	if m.activeTab != tabTimeline {
		t.Fatal("read-only view entered Compose")
	}
}

func TestDraftResumeCannotReuseAnotherAccountsPreviewBody(t *testing.T) {
	m, draft := draftResumeFixture(t, keyboardProfileDefault)
	draft.SourceID = "mail-b"
	draft.AccountID = "b"
	other := *draft
	other.SourceID = "mail-a"
	other.AccountID = "a"
	m.timeline.selectedEmail = &other
	m.timeline.bodyMessageID = draft.MessageID
	m.timeline.body = &models.EmailBody{TextPlain: "another account"}
	cmd := m.startTimelineDraft(draft)
	if m.activeTab == tabCompose || cmd == nil {
		t.Fatal("reused another account's cached preview body")
	}
}

func TestDraftResumeCustomActivationAndCachedBody(t *testing.T) {
	m, draft := draftResumeFixture(t, keyboardProfileDefault)
	resolver := NewKeyboardResolver(nil)
	if err := resolver.ApplyCustomKeymap([]byte("extends: default\nbindings:\n  timeline:\n    normal:\n      x: timeline.activate\n")); err != nil {
		t.Fatal(err)
	}
	m.keyboard = resolver
	if !strings.Contains(stripANSI(m.renderKeyHints()), "x: Resume draft") || !shortcutHelpSectionsContain(m.shortcutHelpSections(), "x", "Resume draft") {
		t.Fatal("custom activation missing from hints/help")
	}
	m.timeline.selectedEmail = draft
	m.timeline.bodyMessageID = draft.MessageID
	m.timeline.body = &models.EmailBody{Subject: draft.Subject, TextPlain: "cached draft"}
	m.handleKeyMsg(tea.KeyPressMsg{Code: 'x', Text: "x"})
	if m.activeTab != tabCompose || m.composeBody.Value() != "cached draft" || m.lastDraftUID != draft.UID {
		t.Fatal("custom activation did not resume matching cached draft")
	}
}
