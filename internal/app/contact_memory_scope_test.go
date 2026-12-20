package app

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestContactDossierSeparatesCompanyContext(t *testing.T) {
	contact := models.ContactData{Email: "bo@herald.test", DisplayName: "Bo Park", Company: "Herald"}
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	bo := memory.Memory{
		ID: "bo", Kind: memory.KindOpenQuestion, Status: memory.StatusWaiting, Confidence: 0.95,
		People: []string{"Bo Park", "BO@herald.test"}, Company: "Herald", Domain: "herald.test",
		Topic: "Studio bulletin", Summary: "Bo asked about Studio", LastActivityAt: now,
		ObsidianTarget: "People/Bo Park.md", Evidence: []memory.Evidence{{SourceType: memory.SourceEmail, MessageID: "four"}},
	}
	bob := memory.Memory{
		ID: "bob", Kind: memory.KindOpenQuestion, Status: memory.StatusWaiting, Confidence: 0.95,
		People: []string{"Bob Park", "bob@herald.test"}, Company: "Herald", Domain: "herald.test",
		Topic: "Orchid handoff", Summary: "Bob asked about Orchid", LastActivityAt: now.Add(time.Hour),
		ObsidianTarget: "People/Bob Park.md", Evidence: []memory.Evidence{{SourceType: memory.SourceEmail, MessageID: "three"}},
	}

	for _, tc := range []struct {
		name         string
		havePersonal bool
		personalTime time.Time
	}{
		{"newer colleague", true, now},
		{"older colleague", true, now.Add(2 * time.Hour)},
		{"company only", false, time.Time{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := &contactMemoryTestBackend{memories: []memory.Memory{bob}}
			if tc.havePersonal {
				personal := bo
				personal.LastActivityAt = tc.personalTime
				b.memories = append(b.memories, personal)
			}
			m := New(b, nil, "", nil, false)
			m.contactDetail = &contact
			m.Update(m.loadContactMemoryDossier(contact)())
			d := m.contactMemoryDossier
			if tc.havePersonal {
				if d.RelationshipSummary != bo.Summary || len(d.OpenLoops) != 1 || d.OpenLoops[0].ID != bo.ID ||
					len(d.VaultLinks) != 1 || d.VaultLinks[0] != bo.ObsidianTarget ||
					len(d.Evidence) != 1 || d.Evidence[0].MessageID != "four" {
					t.Errorf("personal memories include the wrong evidence: summary=%q loops=%d vault=%v evidence=%v", d.RelationshipSummary, len(d.OpenLoops), d.VaultLinks, d.Evidence)
				}
			} else if contactMemoryDossierHasContent(d) {
				t.Errorf("attributed company activity to Bo: %q", d.RelationshipSummary)
			}
			lines := stripANSIContacts(strings.Join(m.contactMemoryDossierLines(100, 10), "\n"))
			personal, company, found := strings.Cut(lines, "Company: Herald")
			if !found || !strings.Contains(company, "Company evidence:") {
				t.Errorf("missing labeled company evidence:\n%s", lines)
			}
			if strings.Contains(personal, "Bob") || strings.Contains(personal, "Orchid") || strings.Contains(personal, "three") {
				t.Errorf("colleague visible as personal context:\n%s", lines)
			}
			if !tc.havePersonal && (!strings.Contains(personal, "No personal evidence") || !strings.Contains(company, "Orchid")) {
				t.Errorf("expected company-only explanation and company track:\n%s", lines)
			}
		})
	}
}

func TestContactDossierMatchesParticipantBeforeLimit(t *testing.T) {
	contact := models.ContactData{Email: "bo@herald.test", DisplayName: "Bo Park"}
	b := &contactMemoryTestBackend{}
	for i := 0; i < 14; i++ {
		b.memories = append(b.memories, memory.Memory{
			ID: fmt.Sprint(i), People: []string{"Bo Park", "bo@other.test", "robo@herald.test"},
			Summary: "Mention of bo@herald.test", LastActivityAt: time.Unix(int64(i+1), 0), Confidence: 0.95,
		})
	}
	b.memories = append(b.memories, memory.Memory{
		ID: "exact", People: []string{"Bo Park <bo@herald.test>"}, LastActivityAt: time.Unix(0, 0), Confidence: 0.95,
	})
	got, err := searchContactDossierMemories(context.Background(), b, contact, memory.DefaultSettings())
	if err != nil || len(got) != 1 || got[0].ID != "exact" {
		t.Fatalf("expected only the exact participant before ranking, got %d records, err=%v", len(got), err)
	}
}
