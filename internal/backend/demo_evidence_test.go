package backend

import (
	"context"
	"strings"
	"testing"

	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestDemoAssessmentEvidenceMatchesCitedMail(t *testing.T) {
	for name, b := range map[string]*DemoBackend{
		"default": NewDemoBackend(),
		"work":    NewScopedDemoBackend(AccountInfo{SourceID: "work-mail", AccountID: "work"}),
	} {
		t.Run(name, func(t *testing.T) {
			memories, err := b.SearchMemories(context.Background(), memory.Query{People: []string{"mina@cobalt-works.example"}})
			if err != nil || len(memories) == 0 || memories[0].ID != "demo-memory-cobalt-open-loop" {
				t.Fatalf("expected Mina's current open loop first, got %+v, %v", memories, err)
			}
			m := memories[0]
			if len(m.Evidence) != 4 || m.Evidence[1].SourceType != memory.SourceSentEmail ||
				m.Evidence[2].SourceType != memory.SourceAttachment || m.Evidence[3].SourceType != memory.SourceObsidian {
				t.Fatalf("lost mixed source walkthrough: %+v", m.Evidence)
			}
			ev := m.Evidence[0]
			if ev.SourceType != memory.SourceEmail || ev.MessageID != "demo-example-thread-with-cobalt-works@demo.local" {
				t.Fatalf("expected original Cobalt Works mail reference, got %+v", ev)
			}
			email, err := b.GetEmailByID(ev.MessageID)
			if err != nil || email == nil || !strings.Contains(email.Sender, "Mina Park") {
				t.Fatalf("expected Mina's email, got %+v, %v", email, err)
			}
			ref := email.MessageRef()
			if ev.SourceID != string(ref.SourceID) || ev.AccountID != string(ref.AccountID) || ev.LocalID != ref.LocalID || ev.Folder != ref.Folder {
				t.Errorf("evidence %+v does not identify %+v", ev, ref)
			}
			if !ev.Date.Equal(email.Date) {
				t.Errorf("evidence date %s differs from message date %s", ev.Date, email.Date)
			}
			explorer, err := b.ExploreMemories(context.Background(), memory.ExploreQuery{Text: "Mina"})
			if err != nil || len(explorer.Rows) == 0 || explorer.Rows[0].ID != m.ID || len(explorer.Rows[0].Sources) == 0 {
				t.Fatalf("expected the same open loop first in Memory Explorer: %v", err)
			}
			source := explorer.Rows[0].Sources[0]
			if source.Label != ev.MessageID || source.AccountID != ev.AccountID || source.SourceID != ev.SourceID ||
				!source.Date.Equal(ev.Date) || source.Snippet != ev.Snippet {
				t.Errorf("explorer dropped source details: %+v", source)
			}
			body, err := b.FetchEmailBody(ref.Folder, ref.UID)
			if err != nil || body == nil {
				t.Fatalf("fetch cited mail: %v", err)
			}
			if !strings.Contains(body.TextPlain, ev.Snippet) || !strings.Contains(ev.Snippet, "technical assessment") || !strings.Contains(ev.Snippet, "scheduling link") {
				t.Errorf("evidence is not the assessment passage in Mina's message: %q", ev.Snippet)
			}
			if !strings.Contains(m.Claim, "Rowan") || !strings.Contains(m.Claim, "Rae") || !strings.Contains(m.Claim, "assessment") || strings.Contains(m.Summary, "Alex") {
				t.Errorf("claim or summary concerns a different candidate: %q, %q", m.Claim, m.Summary)
			}
		})
	}
}

func TestDemoCitationByScopedMessageID(t *testing.T) {
	b := NewScopedDemoBackend(AccountInfo{SourceID: "work-mail", AccountID: "work"})
	ref := models.MessageRef{SourceID: "work-mail", AccountID: "work", MessageID: "demo-example-receipt-with-attachment@demo.local"}
	got, err := b.GetEmailByRef(ref)
	if err != nil || got == nil || got.Folder != "Receipts" || got.MessageID != ref.MessageID || got.AccountID != ref.AccountID || got.SourceID != ref.SourceID {
		t.Fatalf("lookup without the off-screen folder returned %+v, %v", got, err)
	}

	for name, alter := range map[string]func(*models.MessageRef){
		"wrong folder":   func(r *models.MessageRef) { r.Folder = "INBOX" },
		"wrong account":  func(r *models.MessageRef) { r.AccountID = "personal" },
		"wrong source":   func(r *models.MessageRef) { r.SourceID = "personal-mail" },
		"wrong local ID": func(r *models.MessageRef) { r.LocalID = "unrelated" },
		"wrong UID":      func(r *models.MessageRef) { r.UID = 99 },
		"no message ID":  func(r *models.MessageRef) { r.MessageID = "" },
	} {
		other := ref
		alter(&other)
		if got, err := b.GetEmailByRef(other); err != nil || got != nil {
			t.Errorf("%s matched %+v, %v", name, got, err)
		}
	}

	copy := *got
	copy.Folder, copy.LocalID = "INBOX", ""
	b.emails = append(b.emails, &copy)
	if duplicate, err := b.GetEmailByRef(ref); err != nil || duplicate != nil {
		t.Fatalf("picked an arbitrary folder for duplicate ID: %+v, %v", duplicate, err)
	}
	ref.LocalID = got.MessageRef().LocalID
	if exact, err := b.GetEmailByRef(ref); err != nil || exact != got {
		t.Fatalf("explicit local ID did not select the receipt: %+v, %v", exact, err)
	}
}
