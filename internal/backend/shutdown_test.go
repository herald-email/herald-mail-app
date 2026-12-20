package backend

import (
	"github.com/herald-email/herald-mail-app/internal/models"
	"sync"
	"testing"
	"time"
)

func TestShutdownReleasesBlockedPublishersAndIsIdempotent(t *testing.T) {
	b := &LocalBackend{cache: newMemoryCache(t), mailSource: newFakeMailSource(), progressCh: make(chan models.ProgressInfo), syncEventsCh: make(chan models.FolderSyncEvent, 1), newEmailsCh: make(chan models.NewEmailsNotification, 1)}
	// No consumer drains progress after the UI exits.
	started, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		close(started)
		b.sendProgress(models.ProgressInfo{Phase: "connecting"})
	}()
	<-started
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() {
			defer func() {
				if r := recover(); r != nil {
					t.Errorf("second shutdown panicked: %v", r)
				}
			}()
			if err := b.Close(); err != nil {
				t.Errorf("close: %v", err)
			}
		})
	}
	done := make(chan struct{})
	go func() { wg.Wait(); <-finished; close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("publishers did not stop")
	}
	if _, ok := <-b.Progress(); ok {
		t.Error("progress remains open")
	}
	if _, ok := <-b.SyncEvents(); ok {
		t.Error("sync event channel remains open")
	}
	if _, ok := <-b.NewEmailsCh(); ok {
		t.Error("notification channel remains open")
	}
}
