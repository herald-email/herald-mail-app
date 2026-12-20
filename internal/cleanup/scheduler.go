package cleanup

import (
	"context"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// CleanupDoneMsg is sent when a cleanup run completes.
type CleanupDoneMsg struct {
	Results map[int64]int
}

// Scheduler periodically runs all enabled cleanup rules.
type Scheduler struct {
	engine   *Engine
	interval time.Duration
	lifetime context.Context
	cancel   context.CancelFunc
	runs     sync.Mutex
	loops    sync.WaitGroup
}

// NewScheduler creates a new Scheduler. intervalHours <= 0 defaults to 24 hours.
func NewScheduler(e *Engine, intervalHours int) *Scheduler {
	d := time.Duration(intervalHours) * time.Hour
	if d <= 0 {
		d = 24 * time.Hour
	}
	lifetime, cancel := context.WithCancel(context.Background())
	return &Scheduler{engine: e, interval: d, lifetime: lifetime, cancel: cancel}
}

// Start begins background periodic cleanup runs. Non-blocking.
func (s *Scheduler) Start(ctx context.Context) {
	s.loops.Go(func() {
		ticker := time.NewTicker(s.interval)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				s.run(ctx, models.RuleDryRunRequest{Kind: models.RuleDryRunKindCleanup, AllFolders: true})
			case <-s.lifetime.Done():
				return
			case <-ctx.Done():
				return
			}
		}
	})
}

// Stop rejects queued commands and cancels work between mailbox actions.
func (s *Scheduler) Stop() { s.cancel() }

// Wait joins active work after Stop and provider shutdown. A provider may
// need the shutdown signal to unblock an in-progress mailbox operation.
func (s *Scheduler) Wait() {
	s.loops.Wait()
	s.runs.Lock()
	s.runs.Unlock()
}

func (s *Scheduler) run(ctx context.Context, req models.RuleDryRunRequest) CleanupDoneMsg {
	s.runs.Lock()
	defer s.runs.Unlock()
	if ctx.Err() != nil || s.lifetime.Err() != nil {
		return CleanupDoneMsg{}
	}
	run, cancel := context.WithCancel(s.lifetime)
	stop := context.AfterFunc(ctx, cancel)
	defer stop()
	defer cancel()
	results, _ := s.engine.Run(run, req)
	return CleanupDoneMsg{Results: results}
}

// RunNow executes all enabled cleanup rules.
func (s *Scheduler) RunNow(ctx context.Context) tea.Cmd {
	return func() tea.Msg {
		return s.run(ctx, models.RuleDryRunRequest{Kind: models.RuleDryRunKindCleanup, AllFolders: true})
	}
}

func (s *Scheduler) RunNowRequest(req models.RuleDryRunRequest) tea.Cmd {
	return func() tea.Msg { return s.run(context.Background(), req) }
}
