package app

import (
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
	"strings"
	"testing"
	"time"
)

func TestPreviewMemoryRequiresThreadAndAccountEvidence(t *testing.T) {
	email := &models.EmailData{SourceID: "personal", AccountID: "personal", MessageID: "selected", Subject: "Test", References: "<earlier>"}
	for _, tc := range []struct {
		name     string
		evidence memory.Evidence
		want     bool
	}{
		{"selected", memory.Evidence{SourceType: memory.SourceEmail, SourceID: "personal", AccountID: "personal", MessageID: "selected"}, true},
		{"referenced", memory.Evidence{SourceType: memory.SourceEmail, SourceID: "personal", AccountID: "personal", MessageID: "<earlier>"}, true},
		{"subject only", memory.Evidence{SourceType: memory.SourceEmail, SourceID: "personal", AccountID: "personal", MessageID: "unrelated"}, false},
		{"other account", memory.Evidence{SourceType: memory.SourceEmail, SourceID: "work", AccountID: "work", MessageID: "selected"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := memory.PrepareMemoryForAppend(memory.Memory{ID: tc.name, Topic: "Test", Kind: memory.KindOpenQuestion, Claim: "private context", Confidence: 0.99, Evidence: []memory.Evidence{tc.evidence}}, time.Now())
			b := &contactMemoryTestBackend{memories: []memory.Memory{item}}
			m := makeSizedModel(t, 140, 40)
			m.backend = b
			m.timeline.selectedEmail = email
			cmd := m.loadTimelineThreadMemoryDossier(email)
			if cmd == nil {
				t.Fatal("missing load")
			}
			msg := cmd().(ThreadMemoryDossierMsg)
			got := len(msg.Dossier.Evidence) > 0
			if got != tc.want {
				t.Fatalf("context shown=%v want %v", got, tc.want)
			}
		})
	}
}

func TestPreviewMemoryStartsCollapsed(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.timeline.selectedEmail = &models.EmailData{MessageID: "selected"}
	m.threadMemoryDossier = memory.BuildThreadDossier("Selected", []memory.Memory{{Topic: "Selected", Kind: memory.KindOpenQuestion, Claim: "full private context", Confidence: 1, Evidence: []memory.Evidence{{SourceType: memory.SourceEmail, MessageID: "selected"}}}}, memory.DefaultSettings(), time.Now())
	lines := m.timelineThreadMemoryDossierLines(100, 6)
	if len(lines) != 1 {
		t.Fatalf("expected compact context header, got %v", lines)
	}
}

func TestOldStatusDoesNotFollowTabNavigation(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.loading = false
	m.statusMessage = "Moved 1 email to TRASH"
	m.Update(altKey('2'))
	if m.activeTab != tabContacts {
		t.Fatal("navigation fixture did not switch tabs")
	}
	if m.statusMessageForActiveTab() == "Moved 1 email to TRASH" {
		t.Fatal("old operation status leaked into Contacts")
	}
}

func TestLatePreviewMemoryCannotCrossAccounts(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	m.threadMemoryToken = 2
	m.timeline.selectedEmail = &models.EmailData{SourceID: "work", AccountID: "work", MessageID: "same"}
	m.threadMemoryLoading = true
	m.handleTimelineMsg(ThreadMemoryDossierMsg{Token: 2, MessageID: "same", Ref: (models.MessageRef{SourceID: "personal", AccountID: "personal", MessageID: "same"}).WithDefaults()})
	if !m.threadMemoryLoading {
		t.Fatal("other account's late result applied")
	}
}

func TestTransientStatusExpiryKeepsNewFeedback(t *testing.T) {
	m := makeSizedModel(t, 140, 40)
	now := time.Now()
	m.statusMessage = "Moved 1 email to TRASH"
	m.observeTransientStatus("", m.transientStatusContext(), now)
	m.expireTransientStatus(now.Add(7 * time.Second))
	if m.statusMessage == "" {
		t.Fatal("status expired too early")
	}
	m.expireTransientStatus(now.Add(9 * time.Second))
	if m.statusMessage != "" {
		t.Fatal("status did not expire")
	}
	m.statusMessage = "Old"
	m.observeTransientStatus("", m.transientStatusContext(), now)
	m.statusMessage = "New operation"
	m.expireTransientStatus(now.Add(9 * time.Second))
	if m.statusMessage != "New operation" {
		t.Fatal("expiry cleared newer feedback")
	}
}

func TestStatusExpiryPreservesAccountSignInWarning(t *testing.T) {
	m := accountSwitcherTestModel(newAccountAwareStubBackend([]backend.AccountInfo{{SourceID: "work", AccountID: "work"}}))
	m.recordAccountSyncStatus(models.FolderSyncEvent{SourceID: "work", Phase: models.SyncPhaseError, Error: "invalid_grant"})
	m.statusMessage = "Moved 1 email to TRASH"
	now := time.Now()
	m.observeTransientStatus("", m.transientStatusContext(), now)
	m.expireTransientStatus(now.Add(time.Minute))
	if !strings.Contains(m.statusMessageForActiveTab(), "sign in") {
		t.Fatal("persistent account warning expired")
	}
}

func TestCollapsedMemoryHintFitsNarrowPreview(t *testing.T) {
	m := makeSizedModel(t, 80, 24)
	m.timeline.selectedEmail = &models.EmailData{MessageID: "selected"}
	m.threadMemoryDossier = memory.BuildThreadDossier("Selected", []memory.Memory{{Topic: "Selected", Kind: memory.KindOpenQuestion, Claim: "context", Confidence: 1, Evidence: []memory.Evidence{{SourceType: memory.SourceEmail, MessageID: "selected"}}}}, memory.DefaultSettings(), time.Now())
	lines := m.timelineThreadMemoryDossierLines(36, 6)
	if !strings.Contains(stripANSI(strings.Join(lines, "\n")), "alt+m: expand") {
		t.Fatalf("toggle action truncated: %v", lines)
	}
}
