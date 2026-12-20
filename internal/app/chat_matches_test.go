package app

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/agent"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func chatMatchesModel(t *testing.T) *Model {
	t.Helper()
	m := makeSizedModel(t, 120, 40)
	m.activeTab = tabTimeline
	m.timeline.emails = mockEmails()
	m.updateTimelineTable()
	return m
}

func showChatMatch(t *testing.T, m *Model, id string) {
	t.Helper()
	m.chatAgent = &fakeChatAgentRunner{}
	m.Update(keyRunes("g"))
	m.Update(ChatAgentResponseMsg{Result: agent.ChatResult{
		Reply:    "Found one",
		Timeline: &agent.TimelineIntent{Mode: agent.TimelineModeExplicitIDs, MessageIDs: []string{id}},
	}})
	m.chatInput.SetValue("/matches")
	m.Update(keyCode(tea.KeyEnter))
	if row := m.currentTimelineRowEmail(); !m.timeline.chatFilterMode || m.showChat || m.activeTab != tabTimeline || row == nil || row.MessageID != id {
		t.Fatal("expected Chat to open the matching message list")
	}
}

func TestChatMatchesUnwindReaderBeforeRestoringOrigin(t *testing.T) {
	for _, tc := range []struct {
		name    string
		tab     int
		preview bool
	}{
		{"timeline", tabTimeline, false}, {"timeline_reader", tabTimeline, true},
		{"memories", tabMemories, false}, {"memories_reader", tabMemories, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := chatMatchesModel(t)
			m.timelineTable.SetCursor(2)
			original := m.currentTimelineRowEmail()
			if tc.preview {
				m.Update(keyCode(tea.KeyEnter))
				m.Update(EmailBodyMsg{MessageID: original.MessageID, Body: &models.EmailBody{TextPlain: "original"}})
			}
			if tc.tab == tabMemories {
				m.Update(keyRunes("4"))
			}
			showChatMatch(t, m, "msg-002")
			if m.timeline.selectedEmail != nil || m.timeline.body != nil {
				t.Fatal("the earlier reader followed the user into a different result set")
			}
			m.Update(keyCode(tea.KeyEnter))
			late := EmailBodyMsg{MessageID: "msg-002", Body: &models.EmailBody{TextPlain: "match"}}
			m.Update(late)
			if !timelineEmailsSameIdentity(m.currentTimelineRowEmail(), m.timeline.selectedEmail) {
				t.Fatal("match preview and cursor differ")
			}
			m.Update(keyCode(tea.KeyEsc))
			m.Update(late)
			if !m.timeline.chatFilterMode || m.showChat || m.timeline.selectedEmail != nil || m.timeline.body != nil {
				t.Fatal("first Esc should close the match preview, leave its results and reject delayed bodies")
			}
			if !strings.Contains(strings.ToLower(stripANSI(m.renderKeyHints())), "chat") {
				t.Error("remaining matches should advertise the return to Chat")
			}
			m.Update(keyCode(tea.KeyEsc))
			m.Update(late)
			if m.timeline.chatFilterMode || !m.showChat || m.focusedPanel != panelChat || m.activeTab != tc.tab {
				t.Fatal("second Esc should return to Chat in the original workspace")
			}
			m.Update(keyCode(tea.KeyEsc))
			if tc.tab == tabMemories {
				m.Update(keyRunes("1"))
			}
			if m.showChat || m.currentTimelineRowEmail() != original {
				t.Fatal("original row was not restored")
			}
			if tc.preview {
				if m.timeline.selectedEmail != original || m.timeline.body == nil || m.timeline.body.TextPlain != "original" {
					t.Fatal("restored reader must belong to the original row")
				}
			} else if m.timeline.selectedEmail != nil || m.timeline.body != nil {
				t.Fatal("reader remained open on return to a list-only workspace")
			}
			m.Update(keyCode(tea.KeyDelete))
			if !m.pendingDeleteConfirm || !strings.Contains(m.pendingDeleteDesc, original.Subject) {
				t.Fatalf("delete names the wrong message: %q", m.pendingDeleteDesc)
			}
			m.Update(keyCode(tea.KeyEsc))
			_, cmd := m.handleKeyMsg(keyCtrl('r'))
			if m.activeTab != tabCompose && cmd != nil {
				m.Update(cmd())
			}
			if m.activeTab != tabCompose || m.composeTo.Value() != original.Sender {
				t.Fatalf("unexpected reply target %q, want %q", m.composeTo.Value(), original.Sender)
			}
		})
	}
}

func TestChatMatchesReturnToSearchByIdentity(t *testing.T) {
	m := chatMatchesModel(t)
	m.openTimelineSearch()
	m.timeline.searchInput.SetValue("report")
	m.timeline.searchFocus = timelineSearchFocusResults
	m.timeline.searchResultsQuery = "report"
	m.timeline.searchResults = []*models.EmailData{m.timeline.emails[2]}
	m.updateTimelineTable()
	m.timelineTable.SetCursor(0)
	original := m.currentTimelineRowEmail()
	showChatMatch(t, m, "msg-001")
	m.timeline.searchResults = m.timeline.emails[1:]
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if !m.timeline.searchMode || m.timeline.searchFocus != timelineSearchFocusResults || m.timeline.searchInput.Value() != "report" || m.currentTimelineRowEmail() != original {
		t.Fatal("search origin must survive Chat, including changes to row indices")
	}
}

func TestChatMatchesRejectStaleReaderActions(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{keyCtrl('r'), keyRunes("R"), keyCtrl('f'), keyCode(tea.KeyDelete), keyRunes("D"), keyRunes("a")} {
		t.Run(key.String(), func(t *testing.T) {
			m := chatMatchesModel(t)
			m.deletionRequestCh = make(chan models.DeletionRequest, 4)
			m.deletionResultCh = make(chan models.DeletionResult, 4)
			m.timeline.selectedEmail = m.timeline.emails[1]
			m.timeline.bodyMessageID = m.timeline.selectedEmail.MessageID
			m.timeline.body = &models.EmailBody{TextPlain: "wrong message"}
			m.Update(key)
			if m.deleting || m.pendingDeleteConfirm || m.activeTab != tabTimeline || m.timeline.replyPendingMessage != "" || m.timeline.forwardPendingMessage != "" || m.statusMessage == "" {
				t.Fatal("a reader/row mismatch should stop the action and explain how to recover")
			}
		})
	}
}

func TestChatMatchesIgnoreDelayedBodyFromAnotherSource(t *testing.T) {
	m := chatMatchesModel(t)
	original := m.currentTimelineRowEmail()
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: original.MessageID, Body: &models.EmailBody{TextPlain: "original"}})
	other := *original
	other.SourceID = "other"
	m.Update(EmailBodyMsg{MessageID: original.MessageID, MessageRef: other.MessageRef(), Body: &models.EmailBody{TextPlain: "stale"}})
	if m.timeline.body.TextPlain != "original" {
		t.Fatal("a delayed response for the same Message-ID from another account changed the reader")
	}
}

func TestChatMatchesNoOldReaderAfterOriginDisappears(t *testing.T) {
	m := chatMatchesModel(t)
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: "msg-001", Body: &models.EmailBody{TextPlain: "gone"}})
	showChatMatch(t, m, "msg-002")
	m.timeline.emails = m.timeline.emails[1:]
	m.Update(keyCode(tea.KeyEsc))
	if m.timeline.selectedEmail != nil || m.timeline.body != nil || !m.showChat {
		t.Fatal("the original message disappeared; return to Chat without its reader")
	}
}

func TestChatMatchesLateReplyDoesNotOpenAfterLeavingMatches(t *testing.T) {
	m := chatMatchesModel(t)
	showChatMatch(t, m, "msg-002")
	_, cmd := m.handleKeyMsg(keyCtrl('r'))
	if cmd == nil {
		t.Fatal("expected async reply load")
	}
	m.Update(keyCode(tea.KeyEsc))
	m.Update(cmd())
	if !m.showChat || m.activeTab != tabTimeline || m.replyContextEmail != nil {
		t.Fatal("delayed reply opened over Chat")
	}
}

func TestChatMatchesImmediateActionAfterEsc(t *testing.T) {
	for _, key := range []string{"a", "D"} {
		t.Run(key, func(t *testing.T) {
			m := chatMatchesModel(t)
			m.deletionRequestCh = make(chan models.DeletionRequest, 4)
			m.deletionResultCh = make(chan models.DeletionResult, 4)
			showChatMatch(t, m, "msg-002")
			m.Update(keyCode(tea.KeyEnter))
			m.Update(keyCode(tea.KeyEsc))
			m.Update(keyRunes(key))
			req := readDeletionRequests(t, m.deletionRequestCh, 1)[0]
			if req.MessageID != "msg-002" || req.IsArchive != (key == "a") {
				t.Fatalf("wrong immediate action: %#v", req)
			}
		})
	}
}

func TestChatMatchesRestoreReaderActions(t *testing.T) {
	m := chatMatchesModel(t)
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: "msg-001", Body: &models.EmailBody{TextPlain: "original", Attachments: []models.Attachment{{Filename: "a.txt"}, {Filename: "b.txt"}}}})
	m.timeline.quickReplies = []string{"Alice, original"}
	m.timeline.selectedAttachment = 1
	showChatMatch(t, m, "msg-002")
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: "msg-002", Body: &models.EmailBody{TextPlain: "match"}})
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if len(m.timeline.quickReplies) != 1 || m.timeline.quickReplies[0] != "Alice, original" || m.timeline.selectedAttachment != 1 || m.timeline.previewLoad.MessageID != "msg-001" {
		t.Fatal("the restored reader must carry its own quick replies, attachment cursor and load source")
	}
}

func TestChatMatchesDiscardOriginOnFolderChange(t *testing.T) {
	m := chatMatchesModel(t)
	m.Update(keyCode(tea.KeyEnter))
	showChatMatch(t, m, "msg-002")
	m.clearTimelineChatFilter()
	m.currentFolder = "Archive"
	m.openTimelineSearch()
	m.Update(keyCode(tea.KeyEsc))
	if m.showChat || m.timeline.selectedEmail != nil || m.chatMatchReturn != nil {
		t.Fatal("canceling a later search in another folder resurrected old matches")
	}
}

func TestChatMatchesGuardConfirmationAfterCursorMoves(t *testing.T) {
	m := chatMatchesModel(t)
	m.deletionRequestCh = make(chan models.DeletionRequest, 4)
	m.deletionResultCh = make(chan models.DeletionResult, 4)
	m.Update(keyCode(tea.KeyEnter))
	m.Update(keyCode(tea.KeyDelete))
	if !m.pendingDeleteConfirm {
		t.Fatal("expected a deletion prompt")
	}
	m.timelineTable.SetCursor(1)
	m.Update(keyRunes("y"))
	if m.deleting || m.pendingDeleteConfirm {
		t.Fatal("the cursor moved while confirming, the newly highlighted mail should remain untouched")
	}
}

// A query proposal uses the same async Timeline pipeline as an ordinary search.
// Feed the model synthetic provider and search replies with production tokens.
func showChatQueryMatch(t *testing.T, m *Model, mode string) int {
	t.Helper()
	m.chatAgent = &fakeChatAgentRunner{}
	m.Update(keyRunes("g"))
	intent := &agent.TimelineIntent{Mode: mode, Query: "invoice"}
	m.Update(ChatAgentResponseMsg{Result: agent.ChatResult{Reply: "One invoice", Timeline: intent}})
	m.chatInput.SetValue("/matches")
	_, cmd := m.Update(keyCode(tea.KeyEnter))
	if cmd == nil || m.showChat || !m.timeline.searchMode || m.timeline.searchInput.Value() != chatAgentSearchQueryForIntent(intent) {
		t.Fatalf("did not open the proposed query, got %q", m.timeline.searchInput.Value())
	}
	return m.timeline.searchToken
}

func TestChatMatchesQueryRestoresSearch(t *testing.T) {
	for _, tc := range []struct {
		name, mode      string
		preview, cancel bool
	}{
		{"keyword", agent.TimelineModeKeyword, false, false},
		{"semantic with reader", agent.TimelineModeSemantic, true, false},
		{"hybrid", agent.TimelineModeHybrid, false, false},
		{"cancel while loading", agent.TimelineModeKeyword, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := chatMatchesModel(t)
			invoice := m.timeline.emails[1]
			m.timelineTable.SetCursor(1)
			m.openTimelineSearch()
			outerToken := m.timeline.searchToken
			const outer = "/* report"
			first := *m.timeline.emails[0]
			first.Subject = "Weekly report"
			first.Folder = "Archive"
			original := m.timeline.emails[2]
			m.timeline.searchInput.SetValue(outer)
			m.timeline.searchInput.SetCursor(4)
			m.timeline.searchAutoFocusResults = true
			m.Update(SearchResultMsg{Token: outerToken, Query: outer, Source: "cross", Emails: []*models.EmailData{&first, original}, Scores: map[string]float64{original.MessageID: .8}})
			m.timelineTable.SetCursor(1)
			if m.currentTimelineRowEmail() != original {
				t.Fatal("unexpected original row")
			}
			if tc.preview {
				m.Update(keyCode(tea.KeyEnter))
				m.Update(EmailBodyMsg{MessageID: original.MessageID, Body: &models.EmailBody{TextPlain: "saved report"}})
			}
			token := showChatQueryMatch(t, m, tc.mode)
			reply := SearchResultMsg{Token: token, Query: m.timeline.searchInput.Value(), Source: "local", Emails: []*models.EmailData{invoice}}
			m.Update(SearchResultMsg{Token: outerToken, Query: outer, Err: errors.New("late original search")})
			if m.timeline.searchError != "" {
				t.Fatal("stale search replaced the new one")
			}
			if !tc.cancel {
				m.Update(reply)
				if m.currentTimelineRowEmail() != invoice {
					t.Fatal("wrong query result")
				}
				// A different sort reverses the old search's row numbers.
				m.timeline.sortMode = m.timeline.sortMode.flipped()
				m.Update(keyCode(tea.KeyEsc))
			}
			m.Update(keyCode(tea.KeyEsc))
			if !m.showChat || m.focusedPanel != panelChat || !m.timeline.searchMode || m.timeline.searchInput.Value() != outer {
				t.Fatalf("back from matches: chat=%v search=%v input=%q", m.showChat, m.timeline.searchMode, m.timeline.searchInput.Value())
			}
			if _, cmd := m.Update(TimelineSearchDebounceMsg{Token: token, Query: reply.Query}); cmd != nil {
				t.Error("late debounce restarted the match search")
			}
			m.Update(reply)
			m.Update(SearchResultMsg{Token: outerToken, Query: outer, Err: errors.New("stale outer search")})
			m.Update(keyCode(tea.KeyEsc))
			if m.showChat || m.timeline.searchFocus != timelineSearchFocusResults || m.timeline.searchInput.Position() != 4 ||
				m.timeline.searchResultsQuery != outer || m.timeline.searchResultsSource != "cross" || m.timeline.searchError != "" ||
				len(m.timeline.searchResults) != 2 || m.timeline.searchResults[0] != &first || m.timeline.semanticScores[original.MessageID] != .8 || m.currentTimelineRowEmail() != original {
				t.Fatal("prior results, cursor or selected identity lost on delayed responses")
			}
			if tc.preview {
				if m.timeline.selectedEmail != original || m.timeline.body == nil || m.timeline.body.TextPlain != "saved report" {
					t.Fatal("original reader lost")
				}
				m.Update(keyCode(tea.KeyEsc))
			}
			m.Update(keyCode(tea.KeyEsc))
			m.Update(keyCode(tea.KeyEsc))
			if m.timeline.searchMode || m.timeline.searchOrigin != nil || m.currentTimelineRowEmail() != invoice {
				t.Fatal("leaving original search did not return to its original inbox row")
			}
		})
	}
}

func TestChatMatchesQueryDoesNotReviveRemovedHit(t *testing.T) {
	m := chatMatchesModel(t)
	keep, removed := m.timeline.emails[0], m.timeline.emails[1]
	m.openTimelineSearch()
	m.timeline.searchInput.SetValue("report")
	m.timeline.searchAutoFocusResults = true
	m.Update(SearchResultMsg{Token: m.timeline.searchToken, Query: "report", Source: "local", Emails: []*models.EmailData{keep, removed}})
	m.timelineTable.SetCursor(1)
	m.Update(keyCode(tea.KeyEnter))
	m.Update(EmailBodyMsg{MessageID: removed.MessageID, Body: &models.EmailBody{TextPlain: "removed"}})
	token := showChatQueryMatch(t, m, agent.TimelineModeKeyword)
	m.Update(SearchResultMsg{Token: token, Query: "/k invoice", Source: "local", Emails: []*models.EmailData{removed}})
	m.pruneTimelineStateAfterDeletion(models.DeletionResult{MessageID: removed.MessageID})
	m.Update(keyCode(tea.KeyEsc))
	m.Update(keyCode(tea.KeyEsc))
	if !m.timeline.searchMode || len(m.timeline.searchResults) != 1 || m.currentTimelineRowEmail() != keep || m.timeline.selectedEmail != nil || m.timeline.body != nil {
		t.Fatal("restored search should contain only the surviving row and no stale reader")
	}
}

func TestChatMatchesQueryDiscardOnMailboxReset(t *testing.T) {
	m := chatMatchesModel(t)
	m.openTimelineSearch()
	m.timeline.searchInput.SetValue("report")
	m.timeline.searchAutoFocusResults = true
	m.Update(SearchResultMsg{Token: m.timeline.searchToken, Query: "report", Source: "local", Emails: []*models.EmailData{m.timeline.emails[2]}})
	token := showChatQueryMatch(t, m, agent.TimelineModeKeyword)
	m.resetMailboxStateForFolder("Archive")
	m.openTimelineSearch()
	m.Update(SearchResultMsg{Token: token, Query: "/k invoice", Source: "local", Emails: mockEmails()})
	m.Update(keyCode(tea.KeyEsc))
	if m.showChat || m.timeline.searchMode || m.chatMatchReturn != nil || m.currentTimelineRowEmail() != nil {
		t.Fatal("later search in another mailbox revived a previous Chat or query")
	}
}
