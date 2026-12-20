package cleanup

import (
	"context"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

func TestDisconnectStopsQueuedCleanup(t *testing.T) {
	db := newTestCache(t)
	mb := &mockBackend{}
	seedEmail(t, db, "fixture", "sender@example.test", "INBOX", time.Now().AddDate(0, 0, -60))
	rule := &models.CleanupRule{MatchType: "sender", MatchValue: "sender@example.test", Action: "delete", OlderThanDays: 7, Enabled: true, CreatedAt: time.Now()}
	if err := db.SaveCleanupRule(rule); err != nil {
		t.Fatal(err)
	}
	s := NewScheduler(NewEngine(db, mb, nil), 1)
	s.Start(context.Background())
	pending := s.RunNow(t.Context())
	manual := s.RunNowRequest(models.RuleDryRunRequest{Kind: models.RuleDryRunKindCleanup, AllFolders: true})
	s.Stop()
	s.Wait()
	pending()
	manual()
	if len(mb.deleted) != 0 {
		t.Error("a pending cleanup mutated the disconnected mailbox")
	}
}
