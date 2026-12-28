package backend

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/herald-email/herald-mail-app/internal/unsubscribe"
	"net/mail"
	"os/exec"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/imap"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
	rulesengine "github.com/herald-email/herald-mail-app/internal/rules"
	appsmtp "github.com/herald-email/herald-mail-app/internal/smtp"
)

// LocalBackend implements Backend with a direct IMAP connection and local SQLite cache.
// This is the single-process implementation; a future RemoteBackend will speak to a daemon.
type LocalBackend struct {
	mailSource       MailSource
	cache            *cache.Cache
	classifier       ai.AIClient
	classifierMu     sync.RWMutex
	cfg              *config.Config
	progressCh       chan models.ProgressInfo
	rawProgressCh    chan models.ProgressInfo
	syncEventsCh     chan models.FolderSyncEvent
	closed           atomic.Bool
	closeOnce        sync.Once
	closeErr         error
	lifetimeOnce     sync.Once
	lifetimeCtx      context.Context
	stopWorkers      context.CancelFunc
	workers          sync.WaitGroup
	publishMu        sync.RWMutex
	idleMu           sync.Mutex
	loadCoordinator  *latestWinsLoadCoordinator
	activeLoadMu     sync.RWMutex
	activeLoad       folderLoadRequest
	lastFetchMu      sync.Mutex
	lastFetchCurrent map[int64]int
	foldersMu        sync.RWMutex
	cachedFolders    []string

	reconcileMu          sync.Mutex
	reconcileCancel      context.CancelFunc
	latestLoadGeneration int64

	// Background polling
	newEmailsCh chan models.NewEmailsNotification
	pollWorkers map[string]context.CancelFunc
	pollMu      sync.Mutex

	// validIDsByFolder is the live ground-truth set of message IDs known to exist
	// on the server for each reconciled folder. A missing folder entry means that
	// folder has not been reconciled yet, so its cache entries are accepted.
	validIDsMu       sync.RWMutex
	validIDsByFolder map[string]map[string]bool
	validIDsChSt     chan map[string]bool // channel returned by ValidIDsCh()
	validIDsScopedCh chan models.ValidIDsNotification

	// In-memory email body cache to avoid redundant IMAP fetches when
	// the user navigates back-and-forth through the same emails.
	bodyCache   map[string]*models.EmailBody // key: "folder:uid"
	bodyCacheMu sync.Mutex

	messageService   *MessageService
	messageServiceMu sync.Mutex
	memoryService    *memory.Service
	memoryRefreshMu  sync.Mutex
	memoryRefreshRan bool
	memoryRefreshErr error

	calendarSyncMu   sync.Mutex
	calendarLastSync map[models.SourceID]time.Time
}

func summarizeTraceMessage(message string) string {
	message = strings.TrimSpace(message)
	if len(message) <= 120 {
		return message
	}
	return message[:117] + "..."
}

func (b *LocalBackend) tracef(format string, args ...interface{}) {
	logger.Debug("LocalBackend: "+format, args...)
}

func cloneValidIDSet(ids map[string]bool) map[string]bool {
	if ids == nil {
		return nil
	}
	cloned := make(map[string]bool, len(ids))
	for id, valid := range ids {
		if valid {
			cloned[id] = true
		}
	}
	return cloned
}

func (b *LocalBackend) setValidIDsForFolder(folder string, ids map[string]bool) {
	b.validIDsMu.Lock()
	defer b.validIDsMu.Unlock()
	if b.validIDsByFolder == nil {
		b.validIDsByFolder = make(map[string]map[string]bool)
	}
	b.validIDsByFolder[folder] = cloneValidIDSet(ids)
}

// cachedMessageIDs captures the membership before provider work. Only arrivals
// absent from this snapshot can extend a previous reconciliation result.
func (b *LocalBackend) cachedMessageIDs(folder string) (map[string]bool, error) {
	emails, err := b.cache.GetEmailsSortedByDate(folder)
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(emails))
	for _, email := range emails {
		ids[email.MessageID] = true
	}
	return ids, nil
}

func (b *LocalBackend) acceptCachedArrivals(folder string, before map[string]bool) {
	if before == nil {
		return
	}
	after, err := b.cachedMessageIDs(folder)
	if err != nil {
		logger.Warn("Could not refresh live membership: %v", err)
		return
	}
	b.validIDsMu.Lock()
	defer b.validIDsMu.Unlock()
	if valid, ok := b.validIDsByFolder[folder]; ok {
		if valid == nil {
			valid = make(map[string]bool)
			b.validIDsByFolder[folder] = valid
		}
		for id := range after {
			if !before[id] {
				valid[id] = true
			}
		}
	}
}

func (b *LocalBackend) prepareValidIDsChannelForFolder(folder string) chan map[string]bool {
	var before map[string]bool
	if b.cache != nil {
		before, _ = b.cachedMessageIDs(folder)
	}
	internalCh := make(chan map[string]bool, 1)
	publicCh := make(chan map[string]bool, 1)

	b.validIDsMu.Lock()
	b.validIDsChSt = publicCh
	b.validIDsMu.Unlock()

	go func() {
		defer close(publicCh)
		ids, ok := <-internalCh
		if !ok {
			return
		}
		ids = cloneValidIDSet(ids)
		if ids == nil {
			ids = make(map[string]bool)
		}
		// A provider snapshot cannot invalidate mail cached after it started.
		if before != nil {
			if after, err := b.cachedMessageIDs(folder); err == nil {
				for id := range after {
					if !before[id] {
						ids[id] = true
					}
				}
			}
		}
		b.setValidIDsForFolder(folder, ids)
		cloned := cloneValidIDSet(ids)
		publicCh <- cloned
		select {
		case b.validIDsScopedCh <- models.ValidIDsNotification{
			SourceID:     models.DefaultMailSourceID,
			AccountID:    models.DefaultAccountID,
			CollectionID: folder,
			IDs:          cloned,
		}:
		default:
		}
		for range internalCh {
		}
	}()

	return internalCh
}

// filterByValidIDs returns only emails whose MessageID is in the reconciled
// valid-ID set for that email's folder. Folders without a valid-ID set are
// accepted until their own reconcile result arrives.
func (b *LocalBackend) filterByValidIDs(emails []*models.EmailData) []*models.EmailData {
	b.validIDsMu.RLock()
	defer b.validIDsMu.RUnlock()
	if len(b.validIDsByFolder) == 0 {
		return emails
	}
	out := make([]*models.EmailData, 0, len(emails))
	for _, e := range emails {
		if e == nil {
			continue
		}
		ids, ok := b.validIDsByFolder[e.Folder]
		if !ok || ids[e.MessageID] {
			out = append(out, e)
		}
	}
	return out
}

func (b *LocalBackend) filterSemanticResultsByValidIDs(results []*models.SemanticSearchResult) []*models.SemanticSearchResult {
	b.validIDsMu.RLock()
	defer b.validIDsMu.RUnlock()
	if len(b.validIDsByFolder) == 0 {
		return results
	}
	out := make([]*models.SemanticSearchResult, 0, len(results))
	for _, result := range results {
		if result == nil || result.Email == nil {
			continue
		}
		ids, ok := b.validIDsByFolder[result.Email.Folder]
		if !ok || ids[result.Email.MessageID] {
			out = append(out, result)
		}
	}
	return out
}

// isValidID returns true when the message exists in the folder's valid set, or
// when no valid set has been established for that folder yet.
func (b *LocalBackend) isValidID(folder, msgID string) bool {
	b.validIDsMu.RLock()
	defer b.validIDsMu.RUnlock()
	ids, ok := b.validIDsByFolder[folder]
	return !ok || ids[msgID]
}

// ValidIDsCh returns the channel that will receive the valid-ID map from
// background reconciliation. Returns nil before Load() is called.
func (b *LocalBackend) ValidIDsCh() <-chan map[string]bool {
	b.validIDsMu.RLock()
	ch := b.validIDsChSt
	b.validIDsMu.RUnlock()
	return ch
}

// ScopedValidIDsCh returns a stable scoped valid-ID notification channel for
// daemon consumers that need source/account/collection identity.
func (b *LocalBackend) ScopedValidIDsCh() <-chan models.ValidIDsNotification {
	return b.validIDsScopedCh
}

// NewLocal creates a LocalBackend. configPath is the path to the config file on disk;
// it is used to persist refreshed OAuth tokens. The caller must call Close() when done.
func NewLocal(cfg *config.Config, configPath string, classifier ai.AIClient) (*LocalBackend, error) {
	cachePath, err := config.EnsureCacheDatabasePath(configPath, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to resolve cache path: %w", err)
	}
	c, err := cache.New(cachePath)
	if err != nil {
		return nil, fmt.Errorf("failed to open cache: %w", err)
	}
	if _, err := c.EnsureEmbeddingModel(cfg.EffectiveEmbeddingIdentity()); err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("failed to initialize embedding model state: %w", err)
	}

	progressCh := make(chan models.ProgressInfo, 100)
	rawProgressCh := make(chan models.ProgressInfo, 100)
	sourceCfg, ok := firstConfiguredMailSource(cfg)
	if !ok {
		_ = c.Close()
		return nil, fmt.Errorf("no mail sources configured")
	}
	openedSource, err := DefaultSourceRegistry().Open(context.Background(), sourceCfg, SourceDeps{
		ProfileConfig: cfg,
		ConfigPath:    configPath,
		Cache:         c,
		ProgressCh:    rawProgressCh,
	})
	if err != nil {
		_ = c.Close()
		return nil, fmt.Errorf("failed to open mail source %s: %w", sourceCfg.ID, err)
	}
	mailSource := openedSource.Mail
	if mailSource == nil {
		_ = c.Close()
		return nil, fmt.Errorf("configured source %s is not a mail source", sourceCfg.ID)
	}
	b := &LocalBackend{
		mailSource:       mailSource,
		cache:            c,
		classifier:       classifier,
		cfg:              cfg,
		progressCh:       progressCh,
		rawProgressCh:    rawProgressCh,
		syncEventsCh:     make(chan models.FolderSyncEvent, 256),
		loadCoordinator:  newLatestWinsLoadCoordinator(),
		lastFetchCurrent: make(map[int64]int),
		newEmailsCh:      make(chan models.NewEmailsNotification, 10),
		validIDsScopedCh: make(chan models.ValidIDsNotification, 10),
	}
	if err := b.primeCachedFoldersFromCache(); err != nil {
		logger.Warn("Failed to prime cached folders from SQLite: %v", err)
	}
	b.messageService = NewMessageService(MessageServiceOptions{
		Cache:         c,
		Source:        mailSource,
		StoragePolicy: b.currentCacheStoragePolicy,
	})
	if cfg.Memories.Enabled {
		source := localMemoryEmailSource{cache: c, cfg: cfg, settings: cfg.Memories}
		store, err := memory.NewFileStore(cfg.Memories.Directory)
		if err != nil {
			logger.Warn("Herald Memories unavailable: %v", err)
		} else {
			service := memory.NewServiceWithSourceBundle(cfg.Memories, store, memory.SourceBundle{
				Email:    source,
				Calendar: source,
			})
			b.memoryService = service
		}
	}
	b.workers.Go(b.fanoutProgressLoop)
	b.workers.Go(b.loadWorker)
	return b, nil
}

// lifetime also supports small backends constructed directly by tests.
func (b *LocalBackend) lifetime() context.Context {
	b.lifetimeOnce.Do(func() { b.lifetimeCtx, b.stopWorkers = context.WithCancel(context.Background()) })
	return b.lifetimeCtx
}

// Load schedules a folder sync and immediately emits a generation-tagged
// sync_started event so the UI can invalidate older work before the worker
// reaches the IMAP lane.
func (b *LocalBackend) Load(folder string) {
	b.reconcileMu.Lock()
	if b.closed.Load() {
		b.reconcileMu.Unlock()
		return
	}
	req := b.loadCoordinator.Submit(folder)
	b.latestLoadGeneration = req.Generation
	if b.reconcileCancel != nil {
		b.reconcileCancel()
	}
	b.reconcileMu.Unlock()
	b.tracef("Load requested: folder=%s generation=%d", req.Folder, req.Generation)
	b.emitSyncEvent(models.FolderSyncEvent{
		Folder:     req.Folder,
		Generation: req.Generation,
		Phase:      models.SyncPhaseSyncStarted,
		Message:    fmt.Sprintf("Opening %s...", folder),
	})
	b.emitSyncEvent(models.FolderSyncEvent{
		Folder:     req.Folder,
		Generation: req.Generation,
		Phase:      models.SyncPhaseSnapshotReady,
		Message:    fmt.Sprintf("Showing cached %s while live sync starts", folder),
	})
}

func (b *LocalBackend) sendProgress(p models.ProgressInfo) {
	b.publishMu.RLock()
	defer b.publishMu.RUnlock()
	if b.progressCh == nil || b.closed.Load() {
		return
	}
	b.tracef("forward progress: phase=%s current=%d total=%d message=%q", p.Phase, p.Current, p.Total, summarizeTraceMessage(p.Message))
	select {
	case b.progressCh <- p:
	case <-b.lifetime().Done():
	}
}

func (b *LocalBackend) emitSyncEvent(event models.FolderSyncEvent) {
	b.publishMu.RLock()
	defer b.publishMu.RUnlock()
	if b.syncEventsCh == nil || b.closed.Load() {
		return
	}
	event = withDefaultFolderSyncScope(event)
	b.tracef(
		"emit sync event: folder=%s generation=%d phase=%s current=%d total=%d delta=%d error=%q message=%q",
		event.Folder,
		event.Generation,
		event.Phase,
		event.Current,
		event.Total,
		event.EventCount,
		event.Error,
		summarizeTraceMessage(event.Message),
	)
	select {
	case b.syncEventsCh <- event:
	default:
	}
}

func (b *LocalBackend) setActiveLoad(req folderLoadRequest) {
	b.activeLoadMu.Lock()
	b.activeLoad = req
	b.activeLoadMu.Unlock()
	b.tracef("active load set: folder=%s generation=%d", req.Folder, req.Generation)
}

func (b *LocalBackend) clearActiveLoad(req folderLoadRequest) {
	b.activeLoadMu.Lock()
	if b.activeLoad.Generation == req.Generation {
		b.activeLoad = folderLoadRequest{}
	}
	b.activeLoadMu.Unlock()
	b.lastFetchMu.Lock()
	delete(b.lastFetchCurrent, req.Generation)
	b.lastFetchMu.Unlock()
	b.tracef("active load cleared: folder=%s generation=%d", req.Folder, req.Generation)
}

func (b *LocalBackend) currentActiveLoad() (folderLoadRequest, bool) {
	b.activeLoadMu.RLock()
	defer b.activeLoadMu.RUnlock()
	if b.activeLoad.Generation == 0 {
		return folderLoadRequest{}, false
	}
	return b.activeLoad, true
}

func (b *LocalBackend) fanoutProgressLoop() {
	for {
		var info models.ProgressInfo
		select {
		case <-b.lifetime().Done():
			return
		case p, ok := <-b.rawProgressCh:
			if !ok {
				return
			}
			info = p
		}
		req, ok := b.currentActiveLoad()
		if !ok {
			info.SourceID = models.NormalizeSourceID(info.SourceID, models.DefaultMailSourceID)
			info.AccountID = models.NormalizeAccountID(info.AccountID)
			b.sendProgress(info)
			b.tracef("raw progress had no active load: phase=%s current=%d total=%d message=%q", info.Phase, info.Current, info.Total, summarizeTraceMessage(info.Message))
			continue
		}
		info.SourceID = models.NormalizeSourceID(info.SourceID, models.DefaultMailSourceID)
		info.AccountID = models.NormalizeAccountID(info.AccountID)
		if info.CollectionID == "" {
			info.CollectionID = req.Folder
		}
		b.sendProgress(info)
		if event, ok := b.syncEventFromProgress(req, info); ok {
			b.emitSyncEvent(event)
		}
	}
}

func (b *LocalBackend) syncEventFromProgress(req folderLoadRequest, info models.ProgressInfo) (models.FolderSyncEvent, bool) {
	event := models.FolderSyncEvent{
		SourceID:     models.NormalizeSourceID(info.SourceID, models.DefaultMailSourceID),
		AccountID:    models.NormalizeAccountID(info.AccountID),
		CollectionID: info.CollectionID,
		Folder:       req.Folder,
		Generation:   req.Generation,
		Message:      info.Message,
		Current:      info.Current,
		Total:        info.Total,
	}
	if event.CollectionID == "" {
		event.CollectionID = req.Folder
	}

	switch info.Phase {
	case "error":
		event.Phase = models.SyncPhaseError
		event.Error = info.Message
		return event, true
	case "complete":
		event.Phase = models.SyncPhaseComplete
		return event, true
	case "fetching":
		event.Phase = models.SyncPhaseRowsCached
		b.lastFetchMu.Lock()
		prev := b.lastFetchCurrent[req.Generation]
		if info.Current < prev {
			prev = 0
		}
		event.EventCount = info.Current - prev
		if event.EventCount <= 0 {
			event.EventCount = 1
		}
		b.lastFetchCurrent[req.Generation] = info.Current
		b.lastFetchMu.Unlock()
		return event, true
	default:
		event.Phase = models.SyncPhaseSyncStarted
		return event, true
	}
}

func (b *LocalBackend) loadWorker() {
	for {
		select {
		case <-b.lifetime().Done():
			return
		case <-b.loadCoordinator.Wake():
		}
		for !b.closed.Load() {
			req, ok := b.loadCoordinator.DrainPending()
			if !ok {
				break
			}
			b.runLoad(req)
		}
	}
}

func (b *LocalBackend) storeMailFolderList(folders []string) error {
	if err := b.cache.StoreFolderList(folders); err != nil {
		return err
	}
	if b.cfg != nil {
		if source, ok := firstConfiguredMailSource(b.cfg); ok {
			return b.cache.StoreScopedMailFolderList(source.ID, source.AccountID, folders)
		}
	}
	return nil
}

func (b *LocalBackend) recordMailSync(folder, state string) {
	if b.cfg == nil || b.cache == nil {
		return
	}
	source, ok := firstConfiguredMailSource(b.cfg)
	if !ok {
		return
	}
	if err := b.cache.RecordMailSync(source.ID, source.AccountID, folder, state, nil); err != nil {
		logger.Warn("Failed to record mail sync observation: %v", err)
	}
}

func (b *LocalBackend) runLoad(req folderLoadRequest) {
	ctx := b.lifetime()
	start := time.Now()
	b.setActiveLoad(req)
	defer b.clearActiveLoad(req)
	b.tracef("runLoad started: folder=%s generation=%d", req.Folder, req.Generation)
	b.recordMailSync(req.Folder, "syncing")

	b.sendProgress(models.ProgressInfo{
		Phase:   "connecting",
		Message: "Connecting to mail server...",
	})
	select {
	case <-ctx.Done():
		return
	case <-time.After(200 * time.Millisecond):
	}

	b.tracef("connecting IMAP: folder=%s generation=%d", req.Folder, req.Generation)
	if err := b.mailSource.Connect(ctx); err != nil {
		if ctx.Err() == nil {
			b.recordMailSync(req.Folder, "offline")
		}
		logger.Error("Failed to connect to IMAP: %v", err)
		b.sendProgress(models.ProgressInfo{
			Phase:   "error",
			Message: fmt.Sprintf("Connection failed: %v", err),
		})
		b.emitSyncEvent(models.FolderSyncEvent{
			Folder:     req.Folder,
			Generation: req.Generation,
			Phase:      models.SyncPhaseError,
			Message:    fmt.Sprintf("Connection failed: %v", err),
			Error:      err.Error(),
		})
		return
	}
	b.tracef("IMAP connected: folder=%s generation=%d", req.Folder, req.Generation)

	b.tracef("priming folder cache after connect: folder=%s generation=%d", req.Folder, req.Generation)
	if folders, err := b.mailSource.ListFolders(ctx); err != nil {
		logger.Warn("Failed to prime folder cache after connect: %v", err)
	} else if len(folders) > 0 {
		b.foldersMu.Lock()
		b.cachedFolders = append(b.cachedFolders[:0], folders...)
		b.foldersMu.Unlock()
		if err := b.storeMailFolderList(folders); err != nil {
			logger.Warn("Failed to persist folder list cache: %v", err)
		}
		logger.Info("Primed %d folders after connect", len(folders))
		b.tracef("folder cache primed: folder=%s generation=%d count=%d", req.Folder, req.Generation, len(folders))
	}

	beforeSync, snapshotErr := b.cachedMessageIDs(req.Folder)
	if snapshotErr != nil {
		logger.Warn("Could not snapshot cache membership: %v", snapshotErr)
	}
	b.tracef("starting ProcessEmailsIncremental: folder=%s generation=%d", req.Folder, req.Generation)
	if err := b.mailSource.ProcessEmailsIncremental(ctx, req.Folder); err != nil {
		if ctx.Err() == nil {
			b.recordMailSync(req.Folder, "error")
		}
		logger.Error("Failed to process emails: %v", err)
		b.sendProgress(models.ProgressInfo{
			Phase:   "error",
			Message: fmt.Sprintf("Processing failed: %v", err),
		})
		b.emitSyncEvent(models.FolderSyncEvent{
			Folder:     req.Folder,
			Generation: req.Generation,
			Phase:      models.SyncPhaseError,
			Message:    fmt.Sprintf("Processing failed: %v", err),
			Error:      err.Error(),
		})
		return
	}
	b.acceptCachedArrivals(req.Folder, beforeSync)
	b.tracef("ProcessEmailsIncremental completed: folder=%s generation=%d elapsed=%s", req.Folder, req.Generation, time.Since(start).Round(10*time.Millisecond))
	b.refreshSentThreadContextFolders(ctx, req)

	b.sendProgress(models.ProgressInfo{
		Phase:   "finalizing",
		Message: "Generating statistics...",
	})
	b.tracef("loading sender statistics: folder=%s generation=%d", req.Folder, req.Generation)
	stats, err := b.mailSource.GetSenderStatistics(ctx, req.Folder)
	if err != nil {
		logger.Error("Failed to get statistics: %v", err)
		b.sendProgress(models.ProgressInfo{
			Phase:   "error",
			Message: fmt.Sprintf("Statistics failed: %v", err),
		})
		b.emitSyncEvent(models.FolderSyncEvent{
			Folder:     req.Folder,
			Generation: req.Generation,
			Phase:      models.SyncPhaseError,
			Message:    fmt.Sprintf("Statistics failed: %v", err),
			Error:      err.Error(),
		})
		return
	}
	b.tracef("sender statistics loaded: folder=%s generation=%d senders=%d", req.Folder, req.Generation, len(stats))

	b.emitSyncEvent(models.FolderSyncEvent{
		Folder:     req.Folder,
		Generation: req.Generation,
		Phase:      models.SyncPhaseCountsUpdated,
		Message:    fmt.Sprintf("Found %d senders", len(stats)),
		EventCount: 1,
	})

	validIDsCh := b.prepareValidIDsChannelForFolder(req.Folder)

	b.sendProgress(models.ProgressInfo{
		Phase:   "complete",
		Message: fmt.Sprintf("Found %d senders", len(stats)),
	})
	b.emitSyncEvent(models.FolderSyncEvent{
		Folder:     req.Folder,
		Generation: req.Generation,
		Phase:      models.SyncPhaseComplete,
		Message:    fmt.Sprintf("Found %d senders", len(stats)),
	})
	b.refreshMemoriesAfterSuccessfulSync()
	logger.Info("Load complete: %d senders", len(stats))
	b.tracef("runLoad settled visible bundle: folder=%s generation=%d senders=%d duration=%s", req.Folder, req.Generation, len(stats), time.Since(start).Round(10*time.Millisecond))

	b.tracef("starting background reconcile: folder=%s generation=%d", req.Folder, req.Generation)
	b.emitSyncEvent(models.FolderSyncEvent{
		Folder:     req.Folder,
		Generation: req.Generation,
		Phase:      models.SyncPhaseReconcileStarted,
		Message:    fmt.Sprintf("Reconciling live %s state...", req.Folder),
	})
	b.reconcileMu.Lock()
	if b.closed.Load() || b.latestLoadGeneration > req.Generation {
		b.reconcileMu.Unlock()
		close(validIDsCh)
		return
	}
	reconcileCtx, cancel := context.WithCancel(ctx)
	b.reconcileCancel = cancel
	b.reconcileMu.Unlock()
	b.mailSource.StartBackgroundReconcile(reconcileCtx, req.Folder, validIDsCh)
	b.reconcileMu.Lock()
	b.reconcileCancel = nil
	cancel()
	b.reconcileMu.Unlock()
}

func senderStatisticsFromGroups(grouped map[string][]*models.EmailData) map[string]*models.SenderStats {
	stats := make(map[string]*models.SenderStats, len(grouped))
	for sender, emails := range grouped {
		if len(emails) == 0 {
			continue
		}

		totalSize := 0
		withAttachments := 0
		firstEmail := emails[0].Date
		lastEmail := emails[0].Date

		for _, email := range emails {
			totalSize += email.Size
			if email.HasAttachments {
				withAttachments++
			}
			if email.Date.Before(firstEmail) {
				firstEmail = email.Date
			}
			if email.Date.After(lastEmail) {
				lastEmail = email.Date
			}
		}

		stats[sender] = &models.SenderStats{
			TotalEmails:     len(emails),
			AvgSize:         float64(totalSize) / float64(len(emails)),
			WithAttachments: withAttachments,
			FirstEmail:      firstEmail,
			LastEmail:       lastEmail,
		}
	}
	return stats
}

func (b *LocalBackend) GetSenderStatistics(folder string) (map[string]*models.SenderStats, error) {
	grouped, err := b.GetEmailsBySender(folder)
	if err != nil {
		return nil, err
	}
	return senderStatisticsFromGroups(grouped), nil
}

func (b *LocalBackend) GetEmailsBySender(folder string) (map[string][]*models.EmailData, error) {
	grouped, err := b.mailSource.GetEmailsBySender(context.Background(), folder)
	if err != nil {
		return nil, err
	}
	for sender, emails := range grouped {
		filtered := b.filterByValidIDs(emails)
		if len(filtered) == 0 {
			delete(grouped, sender)
		} else {
			grouped[sender] = filtered
		}
	}
	return grouped, nil
}

func (b *LocalBackend) DeleteSenderEmails(sender, folder string) error {
	matched := b.cachedEmailsMatching(folder, func(email *models.EmailData) bool {
		return email != nil && strings.EqualFold(strings.TrimSpace(email.Sender), strings.TrimSpace(sender))
	})
	err := b.mailSource.DeleteSenderEmails(context.Background(), sender, folder)
	if err == nil {
		b.deleteCachedEmailsAfterSourceMutation(matched, "sender delete removed source email")
	}
	return err
}

func (b *LocalBackend) DeleteDomainEmails(domain, folder string) error {
	domain = strings.ToLower(strings.TrimSpace(domain))
	matched := b.cachedEmailsMatching(folder, func(email *models.EmailData) bool {
		return email != nil && strings.Contains(strings.ToLower(email.Sender), "@"+domain)
	})
	err := b.mailSource.DeleteDomainEmails(context.Background(), domain, folder)
	if err == nil {
		b.deleteCachedEmailsAfterSourceMutation(matched, "domain delete removed source email")
	}
	return err
}

func (b *LocalBackend) DeleteEmail(messageID, folder string) error {
	err := b.mailSource.DeleteEmail(context.Background(), messageID, folder)
	if err == nil {
		b.deleteCachedEmailAfterSourceMutation(models.MessageRef{MessageID: messageID, Folder: folder}, "delete removed source email")
	}
	return err
}

func (b *LocalBackend) DeleteEmailsByRef(refs []models.MessageRef) error {
	normalized := normalizeMessageRefsForMailboxMutation(refs)
	if len(normalized) == 0 {
		return nil
	}
	if deleter, ok := b.mailSource.(interface {
		DeleteEmailsByRef(context.Context, []models.MessageRef) error
	}); ok {
		if err := deleter.DeleteEmailsByRef(context.Background(), normalized); err != nil {
			return err
		}
		for _, ref := range normalized {
			b.deleteCachedEmailAfterSourceMutation(ref, "bulk delete removed source email")
		}
		return nil
	}

	var firstErr error
	for _, ref := range normalized {
		if err := b.DeleteEmail(ref.MessageID, ref.Folder); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func normalizeMessageRefsForMailboxMutation(refs []models.MessageRef) []models.MessageRef {
	normalized := make([]models.MessageRef, 0, len(refs))
	for _, ref := range refs {
		if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
			if ref.SourceID == "" {
				ref.SourceID = parsed.SourceID
			}
			if ref.AccountID == "" {
				ref.AccountID = parsed.AccountID
			}
			if ref.Folder == "" {
				ref.Folder = parsed.Folder
			}
			if ref.MessageID == "" {
				ref.MessageID = parsed.MessageID
			}
		}
		ref = ref.WithDefaults()
		if strings.TrimSpace(ref.MessageID) == "" {
			continue
		}
		normalized = append(normalized, ref)
	}
	return normalized
}

func (b *LocalBackend) ListFolders() ([]string, error) {
	b.foldersMu.RLock()
	if len(b.cachedFolders) > 0 {
		folders := append([]string(nil), b.cachedFolders...)
		b.foldersMu.RUnlock()
		return folders, nil
	}
	b.foldersMu.RUnlock()

	folders, err := b.mailSource.ListFolders(context.Background())
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "not connected") {
		if connectErr := b.mailSource.Connect(context.Background()); connectErr != nil {
			return nil, fmt.Errorf("connect before listing folders: %w", connectErr)
		}
		folders, err = b.mailSource.ListFolders(context.Background())
	}
	if err != nil {
		return nil, err
	}
	if len(folders) > 0 {
		b.foldersMu.Lock()
		b.cachedFolders = append(b.cachedFolders[:0], folders...)
		b.foldersMu.Unlock()
		if b.cache != nil {
			if err := b.storeMailFolderList(folders); err != nil {
				logger.Warn("Failed to persist folder list cache: %v", err)
			}
		}
	}
	return folders, nil
}

func (b *LocalBackend) primeCachedFoldersFromCache() error {
	if b == nil || b.cache == nil {
		return nil
	}
	folders, err := b.cache.GetCachedFolderList()
	if err != nil {
		return err
	}
	if len(folders) == 0 {
		return nil
	}
	b.foldersMu.Lock()
	b.cachedFolders = append(b.cachedFolders[:0], folders...)
	b.foldersMu.Unlock()
	return nil
}

func (b *LocalBackend) sentThreadContextFolders(currentFolder string) []string {
	if isSentThreadContextFolder(currentFolder) {
		return nil
	}

	b.foldersMu.RLock()
	folders := append([]string(nil), b.cachedFolders...)
	b.foldersMu.RUnlock()

	if len(folders) == 0 && b != nil && b.cache != nil {
		if cached, err := b.cache.GetCachedFolderList(); err == nil {
			folders = cached
		} else {
			logger.Debug("Failed to load cached folder list for sent thread context: %v", err)
		}
	}

	seen := make(map[string]bool, len(folders))
	out := make([]string, 0, len(folders))
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		if folder == "" || folder == currentFolder || seen[folder] || !isSentThreadContextFolder(folder) {
			continue
		}
		seen[folder] = true
		out = append(out, folder)
	}
	return out
}

func isSentThreadContextFolder(folder string) bool {
	name := strings.ToLower(strings.TrimSpace(folder))
	if name == "" {
		return false
	}
	for _, candidate := range []string{
		"sent",
		"sent mail",
		"sent items",
		"sent messages",
		"[gmail]/sent mail",
		"[google mail]/sent mail",
	} {
		if name == candidate {
			return true
		}
	}
	return strings.HasSuffix(name, "/sent") ||
		strings.HasSuffix(name, ".sent") ||
		strings.HasSuffix(name, "/sent mail") ||
		strings.HasSuffix(name, ".sent mail") ||
		strings.HasSuffix(name, "/sent items") ||
		strings.HasSuffix(name, ".sent items")
}

func (b *LocalBackend) refreshSentThreadContextFolders(ctx context.Context, req folderLoadRequest) {
	for _, folder := range b.sentThreadContextFolders(req.Folder) {
		b.tracef("starting sent thread context sync: active=%s sent=%s generation=%d", req.Folder, folder, req.Generation)
		if err := b.mailSource.ProcessEmailsIncremental(ctx, folder); err != nil {
			logger.Warn("Failed to refresh sent thread context folder %s: %v", folder, err)
			continue
		}
		b.tracef("sent thread context sync completed: active=%s sent=%s generation=%d", req.Folder, folder, req.Generation)
	}
}

func (b *LocalBackend) GetFolderStatus(folders []string) (map[string]models.FolderStatus, error) {
	return b.mailSource.GetFolderStatus(context.Background(), folders)
}

func (b *LocalBackend) GetTimelineEmails(folder string) ([]*models.EmailData, error) {
	contextFolders := b.sentThreadContextFolders(folder)
	emails, err := b.cache.GetTimelineEmailsWithThreadContext(folder, contextFolders)
	if err != nil {
		return nil, err
	}
	return b.filterByValidIDs(emails), nil
}

func (b *LocalBackend) GetClassifications(folder string) (map[string]string, error) {
	return b.cache.GetClassifications(folder)
}

func (b *LocalBackend) SetClassification(messageID, category string) error {
	return b.cache.SetClassification(messageID, category)
}

func (b *LocalBackend) SetClassificationByRef(ref models.MessageRef, category string) error {
	return b.cache.SetClassificationByRef(ref, category)
}

func (b *LocalBackend) GetUnclassifiedIDs(folder string) ([]string, error) {
	ids, err := b.cache.GetUnclassifiedIDs(folder)
	if err != nil {
		return nil, err
	}
	out := ids[:0:0]
	for _, id := range ids {
		if b.isValidID(folder, id) {
			out = append(out, id)
		}
	}
	return out, nil
}

func (b *LocalBackend) GetEmailByID(messageID string) (*models.EmailData, error) {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return nil, err
	}
	if email != nil && !b.isValidID(email.Folder, email.MessageID) {
		return nil, fmt.Errorf("email %s not in valid set", messageID)
	}
	return email, nil
}

func (b *LocalBackend) GetEmailByRef(ref models.MessageRef) (*models.EmailData, error) {
	email, err := b.cache.GetEmailByRef(ref)
	if err != nil {
		return nil, err
	}
	if email != nil && !b.isValidID(email.Folder, email.MessageID) {
		return nil, fmt.Errorf("email %s not in valid set", email.MessageID)
	}
	return email, nil
}

func (b *LocalBackend) GetMessage(ctx context.Context, ref models.MessageRef) (MessageReadResult, error) {
	return b.ensureMessageService().GetMessage(ctx, ref)
}

func (b *LocalBackend) GetMessageNoCache(ctx context.Context, ref models.MessageRef) (MessageReadResult, error) {
	return b.ensureMessageService().GetMessageNoCache(ctx, ref)
}

func (b *LocalBackend) GetMessagePreview(ctx context.Context, ref models.MessageRef, intent MessageReadIntent) (MessageReadResult, error) {
	return b.ensureMessageService().GetMessagePreview(ctx, ref, intent)
}

func (b *LocalBackend) GetMessagePreviewNoCache(ctx context.Context, ref models.MessageRef) (MessageReadResult, error) {
	return b.ensureMessageService().GetMessagePreviewNoCache(ctx, ref)
}

func (b *LocalBackend) PutMessageBody(ref models.MessageRef, body *models.EmailBody) error {
	return b.ensureMessageService().PutMessageBody(ref, body)
}

func (b *LocalBackend) PutMessagePreview(ref models.MessageRef, body *models.EmailBody) error {
	return b.ensureMessageService().PutMessagePreview(ref, body)
}

func (b *LocalBackend) InvalidateMessage(ref models.MessageRef) error {
	return b.ensureMessageService().InvalidateMessage(ref)
}

func (b *LocalBackend) InvalidatePreview(ref models.MessageRef) error {
	return b.ensureMessageService().InvalidatePreview(ref)
}

func (b *LocalBackend) DeleteCachedEmail(ref models.MessageRef) error {
	return b.deleteCachedEmail(ref, "cache cleanup removed source email")
}

func (b *LocalBackend) deleteCachedEmail(ref models.MessageRef, missingReason string) error {
	rawRef := ref
	ref = ref.WithDefaults()
	var err error
	if b.cache != nil {
		useLocalID := strings.TrimSpace(rawRef.LocalID) != "" ||
			(rawRef.SourceID != "" && rawRef.SourceID != models.DefaultMailSourceID) ||
			(rawRef.AccountID != "" && rawRef.AccountID != models.DefaultAccountID)
		if strings.HasPrefix(ref.LocalID, "mail:default-mail:default:") && strings.TrimSpace(rawRef.LocalID) == "" {
			useLocalID = false
		}
		invalidateRef := ref
		if !useLocalID {
			invalidateRef.LocalID = ""
		}
		if invalidateErr := b.cache.InvalidateMessageByRef(invalidateRef); invalidateErr != nil {
			err = invalidateErr
		} else {
			switch {
			case useLocalID && strings.TrimSpace(ref.LocalID) != "":
				err = b.cache.DeleteEmailByLocalID(ref.LocalID)
			case strings.TrimSpace(ref.Folder) != "" && strings.TrimSpace(ref.MessageID) != "":
				err = b.cache.DeleteEmailsByMessageIDs(ref.Folder, []string{ref.MessageID})
			case strings.TrimSpace(ref.MessageID) != "":
				err = b.cache.DeleteEmail(ref.MessageID)
			case strings.TrimSpace(ref.Folder) != "" && ref.UID != 0:
				err = b.cache.DeleteEmailsByUIDs(ref.Folder, []uint32{ref.UID})
			}
		}
	}
	b.markMemoryMessageSourceMissing(ref, missingReason)
	b.bodyCacheMu.Lock()
	b.bodyCache = nil
	b.bodyCacheMu.Unlock()
	if strings.TrimSpace(ref.Folder) != "" && strings.TrimSpace(ref.MessageID) != "" {
		b.validIDsMu.Lock()
		if ids := b.validIDsByFolder[ref.Folder]; ids != nil {
			delete(ids, ref.MessageID)
		}
		b.validIDsMu.Unlock()
	}
	return err
}

func (b *LocalBackend) ensureMessageService() *MessageService {
	b.messageServiceMu.Lock()
	defer b.messageServiceMu.Unlock()
	if b.messageService == nil {
		b.messageService = NewMessageService(MessageServiceOptions{
			Cache:         b.cache,
			Source:        b.mailSource,
			StoragePolicy: b.currentCacheStoragePolicy,
		})
	}
	return b.messageService
}

func (b *LocalBackend) currentCacheStoragePolicy() string {
	if b == nil || b.cfg == nil {
		return config.CacheStoragePolicyNoAttachments
	}
	return config.NormalizeCacheStoragePolicy(b.cfg.Cache.StoragePolicy)
}

func (b *LocalBackend) FetchMessageNoCache(ctx context.Context, ref models.MessageRef) (*models.EmailBody, error) {
	ref = ref.WithDefaults()
	if b.mailSource == nil {
		return nil, fmt.Errorf("mail source unavailable")
	}
	body, err := b.mailSource.FetchMessageNoCache(ctx, ref)
	if body != nil && body.MessageID == "" {
		body.MessageID = ref.MessageID
	}
	return body, err
}

func (b *LocalBackend) FetchMessagePreviewNoCache(ctx context.Context, ref models.MessageRef) (*models.EmailBody, error) {
	ref = ref.WithDefaults()
	if b.mailSource == nil {
		return nil, fmt.Errorf("mail source unavailable")
	}
	if b.currentCacheStoragePolicy() == config.CacheStoragePolicyPreserveAll {
		return b.FetchMessageNoCache(ctx, ref)
	}
	body, err := b.mailSource.FetchMessagePreviewNoCache(ctx, ref)
	if err != nil {
		return nil, err
	}
	if body == nil {
		return b.FetchMessageNoCache(ctx, ref)
	}
	if body.MessageID == "" {
		body.MessageID = ref.MessageID
	}
	return body, nil
}

func (b *LocalBackend) FetchEmailBody(folder string, uid uint32) (*models.EmailBody, error) {
	ref := models.MessageRef{Folder: folder, UID: uid}.WithDefaults()
	if b.cache != nil {
		email, err := b.cache.GetEmailByFolderUID(folder, uid)
		if err == nil && email != nil {
			ref = email.MessageRef()
			result, err := b.GetMessage(context.Background(), ref)
			if err != nil && isMessageGoneError(err) {
				_ = b.DeleteCachedEmail(ref)
				return nil, fmt.Errorf("message no longer exists on the server (moved or deleted); removed from local list")
			}
			return result.Body, err
		}
		if err != nil && err != sql.ErrNoRows {
			logger.Debug("FetchEmailBody cache lookup failed for %s/%d: %v", folder, uid, err)
		}
	}
	result, err := b.GetMessageNoCache(context.Background(), ref)
	if err != nil && isMessageGoneError(err) {
		_ = b.DeleteCachedEmail(ref)
		return nil, fmt.Errorf("message no longer exists on the server (moved or deleted); removed from local list")
	}
	return result.Body, err
}

// isMessageGoneError reports whether an IMAP fetch failure means the message
// no longer exists on the server (expunged/moved), so stale cache rows can be
// dropped instead of surfacing a raw error forever.
func isMessageGoneError(err error) bool {
	if err == nil {
		return false
	}
	return errors.Is(err, imap.ErrMessageNotFound)
}

func (b *LocalBackend) GetCachedPreviewBody(messageID string) (*models.EmailBody, error) {
	return b.cache.GetPreviewBody(messageID)
}

func (b *LocalBackend) CachePreviewBody(messageID string, body *models.EmailBody) error {
	return b.cache.CachePreviewBody(messageID, body, b.currentCacheStoragePolicy())
}

func (b *LocalBackend) ApplyCacheStoragePolicy(policy string) (models.PreviewCachePruneResult, error) {
	target := config.NormalizeCacheStoragePolicy(policy)
	previous := config.CacheStoragePolicyNoAttachments
	if b.cfg != nil {
		previous = config.NormalizeCacheStoragePolicy(b.cfg.Cache.StoragePolicy)
	} else {
		b.cfg = &config.Config{}
	}
	b.cfg.Cache.StoragePolicy = target
	if previewPolicyRank(target) < previewPolicyRank(previous) {
		b.bodyCacheMu.Lock()
		b.bodyCache = nil
		b.bodyCacheMu.Unlock()
	}
	if b.cache == nil {
		return models.PreviewCachePruneResult{}, nil
	}
	return b.cache.PrunePreviewBodiesForPolicy(target)
}

func (b *LocalBackend) EstimateOfflineCacheStorageReclaim(policy string) (models.PreviewCacheStorageEstimate, error) {
	target := config.NormalizeCacheStoragePolicy(policy)
	if b.cache == nil {
		return models.PreviewCacheStorageEstimate{Policy: target}, nil
	}
	return b.cache.EstimatePreviewCacheStorageForPolicy(target)
}

func (b *LocalBackend) ReclaimOfflineCacheStorage(policy string) (models.PreviewCacheReclaimResult, error) {
	target := config.NormalizeCacheStoragePolicy(policy)
	if b.cache == nil {
		return models.PreviewCacheReclaimResult{
			Estimate: models.PreviewCacheStorageEstimate{Policy: target},
		}, nil
	}
	result, err := b.cache.ReclaimPreviewCacheStorageForPolicy(target)
	if err != nil {
		return result, err
	}
	if previewPolicyRank(target) < previewPolicyRank(config.CacheStoragePolicyPreserveAll) {
		b.bodyCacheMu.Lock()
		b.bodyCache = nil
		b.bodyCacheMu.Unlock()
	}
	return result, nil
}

func previewPolicyRank(policy string) int {
	switch config.NormalizeCacheStoragePolicy(policy) {
	case config.CacheStoragePolicyPreserveAll:
		return 2
	case config.CacheStoragePolicyNoAttachments:
		return 1
	default:
		return 0
	}
}

func (b *LocalBackend) FetchPreviewBody(messageID, folder string, uid uint32) (*models.EmailBody, error) {
	result, err := b.GetMessagePreviewNoCache(context.Background(), models.MessageRef{
		Folder:    folder,
		UID:       uid,
		MessageID: messageID,
	})
	return result.Body, err
}

func (b *LocalBackend) SaveAttachment(att *models.Attachment, destPath string) error {
	if att.Data == nil {
		return fmt.Errorf("attachment data not loaded")
	}
	return filesafe.WriteFileExclusive(destPath, att.Data, 0644)
}

func (b *LocalBackend) SetGroupByDomain(v bool) {
	b.mailSource.SetGroupByDomain(v)
}

func (b *LocalBackend) Progress() <-chan models.ProgressInfo {
	return b.progressCh
}

func (b *LocalBackend) SyncEvents() <-chan models.FolderSyncEvent {
	return b.syncEventsCh
}

// Cache returns the underlying SQLite cache, for use by components that need
// direct cache access (e.g. the cleanup engine in the daemon server).
func (b *LocalBackend) Cache() *cache.Cache {
	return b.cache
}

func (b *LocalBackend) PurgeAccountCache(accountID models.AccountID, sourceIDs []models.SourceID) error {
	if b == nil || b.cache == nil {
		return nil
	}
	return b.cache.PurgeAccountCache(accountID, sourceIDs)
}

func (b *LocalBackend) EnsureEmbeddingModel(model string) (bool, error) {
	return b.cache.EnsureEmbeddingModel(model)
}

func (b *LocalBackend) SetAIClient(classifier ai.AIClient) {
	b.classifierMu.Lock()
	defer b.classifierMu.Unlock()
	b.classifier = classifier
}

// Close shuts down the IMAP connection and the cache database.
func (b *LocalBackend) Close() error {
	b.closeOnce.Do(func() { b.closeErr = b.shutdown() })
	return b.closeErr
}

func (b *LocalBackend) shutdown() error {
	b.closed.Store(true)
	b.lifetime()
	b.stopWorkers()
	b.reconcileMu.Lock()
	if b.reconcileCancel != nil {
		b.reconcileCancel()
	}
	b.reconcileMu.Unlock()
	b.StopIDLE()
	b.StopPolling()
	b.workers.Wait()
	// Synchronize with any provider or memory refresh already writing to
	// disk. No later refresh may start against a disconnected account.
	b.calendarSyncMu.Lock()
	b.calendarSyncMu.Unlock()
	b.memoryRefreshMu.Lock()
	b.memoryRefreshMu.Unlock()
	// Load can also publish from a caller outside the worker group.
	b.publishMu.Lock()
	if b.progressCh != nil {
		close(b.progressCh)
	}
	if b.syncEventsCh != nil {
		close(b.syncEventsCh)
	}
	if b.newEmailsCh != nil {
		close(b.newEmailsCh)
	}
	b.publishMu.Unlock()
	if b.messageService != nil {
		b.messageService.Close()
	}
	var sourceErr error
	if b.mailSource != nil {
		sourceErr = b.mailSource.Close()
	}
	var cacheErr error
	if b.cache != nil {
		cacheErr = b.cache.Close()
	}
	if sourceErr != nil {
		return sourceErr
	}
	return cacheErr
}

func (b *LocalBackend) ArchiveEmail(messageID, folder string) error {
	err := b.mailSource.ArchiveEmail(context.Background(), messageID, folder)
	if err == nil {
		b.deleteCachedEmailAfterSourceMutation(models.MessageRef{MessageID: messageID, Folder: folder}, "archive moved source email from original folder")
	}
	return err
}

func (b *LocalBackend) ArchiveEmailsByRef(refs []models.MessageRef) error {
	normalized := normalizeMessageRefsForMailboxMutation(refs)
	if len(normalized) == 0 {
		return nil
	}
	if archiver, ok := b.mailSource.(interface {
		ArchiveEmailsByRef(context.Context, []models.MessageRef) error
	}); ok {
		if err := archiver.ArchiveEmailsByRef(context.Background(), normalized); err != nil {
			return err
		}
		for _, ref := range normalized {
			b.deleteCachedEmailAfterSourceMutation(ref, "bulk archive moved source email from original folder")
		}
		return nil
	}

	var firstErr error
	for _, ref := range normalized {
		if err := b.ArchiveEmail(ref.MessageID, ref.Folder); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (b *LocalBackend) ArchiveSenderEmails(sender, folder string) error {
	matched := b.cachedEmailsMatching(folder, func(email *models.EmailData) bool {
		return email != nil && strings.EqualFold(strings.TrimSpace(email.Sender), strings.TrimSpace(sender))
	})
	err := b.mailSource.ArchiveSenderEmails(context.Background(), sender, folder)
	if err == nil {
		b.deleteCachedEmailsAfterSourceMutation(matched, "sender archive moved source email from original folder")
	}
	return err
}

func (b *LocalBackend) SearchEmails(folder, query string, bodySearch bool) ([]*models.EmailData, error) {
	var (
		emails []*models.EmailData
		err    error
	)
	if bodySearch {
		emails, err = b.cache.SearchEmailsFTS(folder, query)
		if err != nil {
			logger.Warn("FTS search failed, falling back to LIKE: %v", err)
			emails, err = b.cache.SearchEmails(folder, query)
		}
	} else {
		emails, err = b.cache.SearchEmails(folder, query)
	}
	if err != nil {
		return nil, err
	}
	return b.filterByValidIDs(emails), nil
}

func (b *LocalBackend) SearchEmailsCrossFolder(query string) ([]*models.EmailData, error) {
	emails, err := b.cache.SearchEmailsCrossFolder(query)
	if err != nil {
		return nil, err
	}
	return b.filterByValidIDs(emails), nil
}

func (b *LocalBackend) SearchEmailsIMAP(folder, query string) ([]*models.EmailData, error) {
	return b.mailSource.SearchIMAP(context.Background(), folder, query)
}

func (b *LocalBackend) SearchEmailsSemantic(folder, query string, limit int, minScore float64) ([]*models.EmailData, error) {
	b.classifierMu.RLock()
	classifier := b.classifier
	b.classifierMu.RUnlock()
	if classifier == nil {
		return nil, nil
	}
	queryText := ai.BuildQueryText(query)
	vec, err := classifier.Embed(queryText)
	if err != nil {
		return nil, fmt.Errorf("embedding failed: %w", err)
	}
	results, err := b.cache.SearchSemanticChunked(folder, vec, limit, minScore)
	if err != nil {
		return nil, err
	}
	emails := make([]*models.EmailData, 0, len(results))
	for _, r := range b.filterSemanticResultsByValidIDs(results) {
		emails = append(emails, r.Email)
	}
	return emails, nil
}

func (b *LocalBackend) GetSavedSearches() ([]*models.SavedSearch, error) {
	return b.cache.GetSavedSearches()
}

func (b *LocalBackend) SaveSearch(name, query, folder string) error {
	return b.cache.SaveSearch(name, query, folder)
}

func (b *LocalBackend) DeleteSavedSearch(id int) error {
	return b.cache.DeleteSavedSearch(id)
}

func (b *LocalBackend) CacheBodyText(messageID, bodyText string) error {
	return b.cache.CacheBodyText(messageID, bodyText)
}

func (b *LocalBackend) setMembershipFlag(ref models.MessageRef, star, add bool) error {
	e, err := b.cache.ResolveUniqueRef(ref)
	if err != nil {
		return err
	}
	if provider, ok := b.mailSource.(interface {
		SetMembershipFlag(models.MessageRef, bool, bool) error
	}); ok {
		err = provider.SetMembershipFlag(e.MessageRef(), star, add)
	} else {
		ctx := context.Background()
		switch {
		case star && add:
			err = b.mailSource.MarkStarred(ctx, e.UID, e.Folder)
		case star:
			err = b.mailSource.UnmarkStarred(ctx, e.UID, e.Folder)
		case add:
			err = b.mailSource.MarkRead(ctx, e.UID, e.Folder)
		default:
			err = b.mailSource.MarkUnread(ctx, e.UID, e.Folder)
		}
	}
	if err != nil {
		return err
	}
	return b.cache.UpdateMembershipFlag(e.MessageRef(), star, add)
}
func (b *LocalBackend) MarkRead(messageID, folder string) error {
	return b.MarkReadByRef(models.MessageRef{MessageID: messageID, Folder: folder})
}
func (b *LocalBackend) MarkReadByRef(ref models.MessageRef) error {
	return b.setMembershipFlag(ref, false, true)
}
func (b *LocalBackend) MarkUnread(messageID, folder string) error {
	return b.MarkUnreadByRef(models.MessageRef{MessageID: messageID, Folder: folder})
}
func (b *LocalBackend) MarkUnreadByRef(ref models.MessageRef) error {
	return b.setMembershipFlag(ref, false, false)
}
func (b *LocalBackend) MarkStarred(messageID, folder string) error {
	return b.MarkStarredByRef(models.MessageRef{MessageID: messageID, Folder: folder})
}
func (b *LocalBackend) MarkStarredByRef(ref models.MessageRef) error {
	return b.setMembershipFlag(ref, true, true)
}
func (b *LocalBackend) UnmarkStarred(messageID, folder string) error {
	return b.UnmarkStarredByRef(models.MessageRef{MessageID: messageID, Folder: folder})
}
func (b *LocalBackend) UnmarkStarredByRef(ref models.MessageRef) error {
	return b.setMembershipFlag(ref, true, false)
}
func (b *LocalBackend) GetEmailsByThread(folder, subject string) ([]*models.EmailData, error) {
	return b.cache.GetEmailsByThread(folder, subject)
}

func (b *LocalBackend) SendEmail(to, subject, body, from string) error {
	if sender, ok := b.mailSource.(interface {
		SendEmail(context.Context, string, string, string, string) error
	}); ok {
		return sender.SendEmail(context.Background(), from, to, subject, body)
	}
	mailer := appsmtp.New(b.cfg)
	return mailer.Send(from, to, subject, body, "")
}

func (b *LocalBackend) SendCompose(req ComposeSendRequest) error {
	from := strings.TrimSpace(req.From)
	if from == "" {
		from = defaultMailAddressForConfig(b.cfg)
	}
	if sender, ok := b.mailSource.(interface {
		SendCompose(context.Context, ComposeSendRequest) error
	}); ok {
		req.From = from
		if req.Preserved != nil {
			preserved := *req.Preserved
			if strings.TrimSpace(preserved.From) == "" {
				preserved.From = from
			}
			req.Preserved = &preserved
		}
		return sender.SendCompose(context.Background(), req)
	}
	mailer := appsmtp.New(b.cfg)
	if req.Preserved != nil {
		preserved := *req.Preserved
		if strings.TrimSpace(preserved.From) == "" {
			preserved.From = from
		}
		return mailer.SendPreserved(preserved)
	}
	body, err := appsmtp.BuildComposeBody(req.MarkdownBody, req.Attachments)
	if err != nil {
		return err
	}
	return mailer.SendWithInlineImages(from, req.To, req.Subject, body.Plain, body.HTML, req.CC, req.BCC, body.Attachments, body.Inlines)
}

func (b *LocalBackend) UpdateUnsubscribeHeaders(messageID, listUnsub, listUnsubPost string) error {
	return b.cache.UpdateUnsubscribeHeaders(messageID, listUnsub, listUnsubPost)
}

func (b *LocalBackend) StoreEmbedding(messageID string, embedding []float32, hash string) error {
	return b.cache.StoreEmbedding(messageID, embedding, hash)
}

func (b *LocalBackend) GetUnembeddedIDs(folder string) ([]string, error) {
	return b.cache.GetUnembeddedIDs(folder)
}

func (b *LocalBackend) GetUnembeddedIDsWithBody(folder string) ([]string, error) {
	return b.cache.GetUnembeddedIDsWithBody(folder)
}

func (b *LocalBackend) GetUnembeddedRefsWithBody(folder string) ([]models.MessageRef, error) {
	return b.cache.GetUnembeddedRefsWithBody(folder)
}

func (b *LocalBackend) GetUncachedBodyIDs(folder string, limit int) ([]string, error) {
	return b.cache.GetUncachedBodyIDs(folder, limit)
}

func (b *LocalBackend) GetUncachedBodyRefs(folder string, limit int) ([]models.MessageRef, error) {
	return b.cache.GetUncachedBodyRefs(folder, limit)
}

func (b *LocalBackend) GetEmbeddingProgress(folder string) (done, total int, err error) {
	return b.cache.GetEmbeddingProgress(folder)
}

func (b *LocalBackend) StoreEmbeddingChunks(messageID string, chunks []models.EmbeddingChunk) error {
	return b.cache.StoreEmbeddingChunks(messageID, chunks)
}

func (b *LocalBackend) StoreEmbeddingChunksByRef(ref models.MessageRef, chunks []models.EmbeddingChunk) error {
	return b.cache.StoreEmbeddingChunksByRef(ref, chunks)
}

func (b *LocalBackend) SearchSemanticChunked(folder string, queryVec []float32, limit int, minScore float64) ([]*models.SemanticSearchResult, error) {
	results, err := b.cache.SearchSemanticChunked(folder, queryVec, limit, minScore)
	if err != nil {
		return nil, err
	}
	return b.filterSemanticResultsByValidIDs(results), nil
}

func (b *LocalBackend) GetBodyText(messageID string) (string, error) {
	return b.cache.GetBodyText(messageID)
}

func (b *LocalBackend) GetAIContextBodyByRef(ref models.MessageRef) (string, error) {
	return b.cache.GetAIContextBodyByRef(ref)
}

func (b *LocalBackend) GetBodyTextByRef(ref models.MessageRef) (string, error) {
	return b.cache.GetBodyTextByRef(ref)
}

func (b *LocalBackend) FetchAndCacheBody(messageID string) (*models.EmailBody, error) {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return nil, err
	}
	if email == nil {
		return nil, fmt.Errorf("FetchAndCacheBody: message %s not found in cache", messageID)
	}
	result, err := b.GetMessage(withMessageReadClass(context.Background(), MessageReadClassBackground), email.MessageRef())
	if err != nil {
		return nil, err
	}
	body := result.Body
	if body != nil && result.Source != MessageReadSourceUnavailable && body.TextPlain != "" {
		if err := b.cache.CacheBodyText(messageID, body.TextPlain); err != nil {
			logger.Warn("FetchAndCacheBody CacheBodyText %s: %v", messageID, err)
		}
	}
	return body, nil
}

func (b *LocalBackend) FetchAndCacheBodyByRef(ref models.MessageRef) (*models.EmailBody, error) {
	email, err := b.cache.GetEmailByRef(ref)
	if err != nil {
		return nil, err
	}
	if email == nil {
		return nil, fmt.Errorf("FetchAndCacheBodyByRef: message %s not found in cache", ref.WithDefaults().LocalID)
	}
	ref = email.MessageRef()
	result, err := b.GetMessage(withMessageReadClass(context.Background(), MessageReadClassBackground), ref)
	if err != nil {
		return nil, err
	}
	body := result.Body
	if body != nil && result.Source != MessageReadSourceUnavailable && body.TextPlain != "" {
		if err := b.cache.CacheBodyTextByRef(ref, body.TextPlain); err != nil {
			logger.Warn("FetchAndCacheBodyByRef CacheBodyText %s: %v", ref.LocalID, err)
		}
	}
	return body, nil
}

func (b *LocalBackend) NewEmailsCh() <-chan models.NewEmailsNotification {
	return b.newEmailsCh
}

func (b *LocalBackend) StartIDLE(folder string) error {
	b.idleMu.Lock()
	defer b.idleMu.Unlock()
	if b.closed.Load() {
		return context.Canceled
	}
	return b.mailSource.StartIDLE(b.lifetime(), folder, b.newEmailsCh)
}

func (b *LocalBackend) StopIDLE() {
	b.idleMu.Lock()
	defer b.idleMu.Unlock()
	if b.mailSource != nil {
		b.mailSource.StopIDLE()
	}
}

func (b *LocalBackend) StartPolling(folder string, interval int) {
	b.startPollingFolder(folder, interval, 0)
}

func (b *LocalBackend) startPollingFolder(folder string, interval int, offset time.Duration) {
	if interval <= 0 {
		interval = 60
	}
	b.pollMu.Lock()
	defer b.pollMu.Unlock()
	if b.closed.Load() || b.pollWorkers[folder] != nil {
		return // already running
	}
	if b.pollWorkers == nil {
		b.pollWorkers = make(map[string]context.CancelFunc)
	}
	ctx, cancel := context.WithCancel(b.lifetime())
	b.pollWorkers[folder] = cancel
	b.workers.Go(func() {
		lastDate := time.Now()
		if offset > 0 {
			delay := time.NewTimer(offset)
			defer delay.Stop()
			select {
			case <-ctx.Done():
				return
			case <-delay.C:
			}
		}
		ticker := time.NewTicker(time.Duration(interval) * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if ctx.Err() != nil {
					return
				}
				tickStart := time.Now()
				logger.Debug("Polling tick: folder=%s", folder)
				emails, err := b.mailSource.PollForNewEmails(ctx, folder, lastDate)
				if err != nil {
					logger.Warn("Polling error: %v", err)
					if ctx.Err() == nil {
						b.recordMailSync(folder, "error")
					}
					continue
				}
				logger.Debug("Polling complete: folder=%s arrivals=%d elapsed=%s", folder, len(emails), time.Since(tickStart))
				if len(emails) > 0 {
					b.pollMu.Lock()
					if ctx.Err() != nil || b.closed.Load() {
						b.pollMu.Unlock()
						return
					}
					lastDate = tickStart
					// Cache the new emails
					for _, e := range emails {
						if err := b.cache.CacheEmail(e); err != nil {
							logger.Warn("Failed to cache polled email: %v", err)
						}
					}
					b.validIDsMu.Lock()
					if valid, ok := b.validIDsByFolder[folder]; ok {
						if valid == nil {
							valid = make(map[string]bool)
							b.validIDsByFolder[folder] = valid
						}
						for _, email := range emails {
							valid[email.MessageID] = true
						}
					}
					b.validIDsMu.Unlock()
					select {
					case b.newEmailsCh <- withDefaultNewEmailsScope(models.NewEmailsNotification{Emails: emails, Folder: folder}):
					default:
					}
					b.pollMu.Unlock()
				}
			}
		}
	})
}

func (b *LocalBackend) stopPollingFolder(folder string) {
	b.pollMu.Lock()
	defer b.pollMu.Unlock()
	if cancel := b.pollWorkers[folder]; cancel != nil {
		cancel()
		delete(b.pollWorkers, folder)
	}
}

func (b *LocalBackend) StopPolling() {
	b.pollMu.Lock()
	defer b.pollMu.Unlock()
	for folder, cancel := range b.pollWorkers {
		cancel()
		delete(b.pollWorkers, folder)
	}
}

func (b *LocalBackend) MoveEmail(messageID, fromFolder, toFolder string) error {
	err := b.mailSource.MoveEmail(context.Background(), messageID, fromFolder, toFolder)
	if err == nil {
		b.deleteCachedEmailAfterSourceMutation(models.MessageRef{MessageID: messageID, Folder: fromFolder}, "move removed source email from original folder")
	}
	return err
}

func (b *LocalBackend) SaveRule(r *models.Rule) error {
	return b.cache.SaveRule(r)
}

func (b *LocalBackend) GetAllRules() ([]*models.Rule, error) {
	return b.cache.GetAllRules()
}

func (b *LocalBackend) GetEnabledRules() ([]*models.Rule, error) {
	return b.cache.GetEnabledRules()
}

func (b *LocalBackend) DeleteRule(id int64) error {
	return b.cache.DeleteRule(id)
}

func (b *LocalBackend) GetAllCustomPrompts() ([]*models.CustomPrompt, error) {
	return b.cache.GetAllCustomPrompts()
}

func (b *LocalBackend) SaveCustomPrompt(p *models.CustomPrompt) error {
	return b.cache.SaveCustomPrompt(p)
}

func (b *LocalBackend) GetCustomPrompt(id int64) (*models.CustomPrompt, error) {
	return b.cache.GetCustomPrompt(id)
}

func (b *LocalBackend) AppendActionLog(entry *models.RuleActionLogEntry) error {
	return b.cache.AppendActionLog(entry)
}

func (b *LocalBackend) TouchRuleLastTriggered(ruleID int64) error {
	return b.cache.TouchRuleLastTriggered(ruleID)
}

func (b *LocalBackend) SaveCustomCategory(messageID string, promptID int64, result string) error {
	return b.cache.SaveCustomCategory(messageID, promptID, result)
}

func (b *LocalBackend) PreviewRulesDryRun(req models.RuleDryRunRequest) (*models.RuleDryRunReport, error) {
	rules := []*models.Rule{}
	if req.Rule != nil {
		rules = []*models.Rule{req.Rule}
		req.IncludeDisabled = true
	} else {
		var err error
		rules, err = b.cache.GetAllRules()
		if err != nil {
			return nil, err
		}
		if req.RuleID != 0 {
			req.IncludeDisabled = true
		}
	}

	emails, classifications, err := b.dryRunEmailsAndClassifications(req)
	if err != nil {
		return nil, err
	}
	return rulesengine.PlanDryRun(req, rules, emails, classifications)
}

func (b *LocalBackend) dryRunEmailsAndClassifications(req models.RuleDryRunRequest) ([]*models.EmailData, map[string]string, error) {
	folders := []string{req.Folder}
	if req.AllFolders {
		cachedFolders, err := b.cache.GetCachedFolders()
		if err != nil {
			return nil, nil, err
		}
		folders = cachedFolders
	}
	if len(folders) == 0 || strings.TrimSpace(folders[0]) == "" {
		folders = []string{"INBOX"}
	}

	var emails []*models.EmailData
	classifications := make(map[string]string)
	for _, folder := range folders {
		folderEmails, err := b.cache.GetEmailsSortedByDate(folder)
		if err != nil {
			return nil, nil, err
		}
		emails = append(emails, b.filterByValidIDs(folderEmails)...)
		folderClassifications, err := b.cache.GetClassifications(folder)
		if err != nil {
			return nil, nil, err
		}
		for id, category := range folderClassifications {
			classifications[id] = category
		}
	}
	return emails, classifications, nil
}

// --- Contacts ---

func (b *LocalBackend) GetContactsToEnrich(minCount, limit int) ([]models.ContactData, error) {
	return b.cache.GetContactsToEnrich(minCount, limit)
}

func (b *LocalBackend) GetRecentSubjectsByContact(email string, limit int) ([]string, error) {
	return b.cache.GetRecentSubjectsByContact(email, limit)
}

func (b *LocalBackend) UpdateContactEnrichment(email, company string, topics []string) error {
	return b.cache.UpdateContactEnrichment(email, company, topics)
}

func (b *LocalBackend) UpdateContactEmbedding(email string, embedding []float32) error {
	return b.cache.UpdateContactEmbedding(email, embedding)
}

func (b *LocalBackend) SearchContactsSemantic(queryVec []float32, limit int, minScore float64) ([]*models.ContactSearchResult, error) {
	return b.cache.SearchContactsSemantic(queryVec, limit, minScore)
}

func (b *LocalBackend) ListContacts(limit int, sortBy string) ([]models.ContactData, error) {
	return b.cache.ListContacts(limit, sortBy)
}

func (b *LocalBackend) SearchContacts(query string) ([]models.ContactData, error) {
	return b.cache.SearchContacts(query)
}

func (b *LocalBackend) GetContactEmails(contactEmail string, limit int) ([]*models.EmailData, error) {
	return b.cache.GetContactEmails(contactEmail, limit)
}

func (b *LocalBackend) UpsertContacts(addrs []models.ContactAddr, direction string) error {
	return b.cache.UpsertAddressBookContacts(addrs, direction)
}

// --- Herald Memories ---

type localMemoryEmailSource struct {
	cache    *cache.Cache
	cfg      *config.Config
	settings memory.Settings
}

func (s localMemoryEmailSource) MemoryEmails(folder string, limit int) ([]memory.EmailSnapshot, error) {
	if s.cache == nil {
		return nil, nil
	}
	emails, err := s.cache.GetEmailsSortedByDate(folder)
	if err != nil {
		return nil, err
	}
	classifications, err := s.cache.GetClassifications(folder)
	if err != nil {
		classifications = map[string]string{}
	}
	if limit > 0 && len(emails) > limit {
		emails = emails[:limit]
	}
	out := make([]memory.EmailSnapshot, 0, len(emails))
	for _, email := range emails {
		if email == nil {
			continue
		}
		ref := email.MessageRef()
		body, err := s.cache.GetBodyTextByRef(ref)
		if err != nil {
			body = ""
		}
		hasEmbedding, err := s.cache.HasEmbeddingByRef(ref)
		if err != nil {
			hasEmbedding = false
		}
		var contact *models.ContactData
		if address := localMemorySenderAddress(email.Sender); address != "" {
			contact, _ = s.cache.GetContactByEmail(address)
		}
		snapshot := memory.EmailSnapshot{
			Email:          email,
			BodyText:       memory.BoundSnapshotBodyText(body),
			Direction:      localMemoryDirection(email),
			Classification: localMemoryClassification(email, classifications),
			HasBodyCache:   strings.TrimSpace(body) != "",
			HasEmbedding:   hasEmbedding,
		}
		if contact != nil {
			snapshot.ContactDisplayName = contact.DisplayName
			snapshot.ContactCompany = contact.Company
			snapshot.ContactTopics = contact.Topics
		}
		out = append(out, snapshot)
	}
	return out, nil
}

func (s localMemoryEmailSource) MemoryCalendarEvents(start, end time.Time, limit int) ([]models.CalendarEvent, error) {
	if s.cache == nil {
		return nil, nil
	}
	scopes := s.memoryCalendarScopes()
	out := make([]models.CalendarEvent, 0)
	for _, scope := range scopes {
		events, err := s.cache.ListCalendarAgendaEvents(scope.sourceID, scope.accountID, start, end)
		if err != nil {
			return out, err
		}
		out = append(out, events...)
	}
	sort.SliceStable(out, func(i, j int) bool {
		return out[i].Start.Before(out[j].Start)
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

type memoryCalendarScope struct {
	sourceID  models.SourceID
	accountID models.AccountID
}

func (s localMemoryEmailSource) memoryCalendarScopes() []memoryCalendarScope {
	allowedAccounts := make(map[string]bool)
	for _, account := range s.settings.Sources.Accounts {
		account = strings.TrimSpace(account)
		if account != "" {
			allowedAccounts[strings.ToLower(account)] = true
		}
	}
	seen := make(map[string]bool)
	var scopes []memoryCalendarScope
	if s.cfg != nil {
		for _, source := range s.cfg.Sources {
			if strings.TrimSpace(source.Kind) != string(models.SourceKindCalendar) {
				continue
			}
			accountID := models.NormalizeAccountID(models.AccountID(source.AccountID))
			if len(allowedAccounts) > 0 && !allowedAccounts[strings.ToLower(string(accountID))] {
				continue
			}
			sourceID := models.NormalizeSourceID(models.SourceID(source.ID), models.DefaultCalendarSourceID)
			key := string(sourceID) + "\x00" + string(accountID)
			if seen[key] {
				continue
			}
			seen[key] = true
			scopes = append(scopes, memoryCalendarScope{sourceID: sourceID, accountID: accountID})
		}
	}
	if len(scopes) == 0 {
		scopes = append(scopes, memoryCalendarScope{
			sourceID:  models.DefaultCalendarSourceID,
			accountID: models.DefaultAccountID,
		})
	}
	return scopes
}

func localMemoryClassification(email *models.EmailData, classifications map[string]string) string {
	if email == nil {
		return ""
	}
	if category := strings.TrimSpace(classifications[email.LocalID]); category != "" {
		return category
	}
	return strings.TrimSpace(classifications[email.MessageID])
}

func localMemoryDirection(email *models.EmailData) string {
	if email == nil {
		return "inbound"
	}
	folder := strings.ToLower(email.Folder)
	if email.IsDraft || strings.Contains(folder, "sent") || strings.Contains(folder, "draft") || strings.Contains(folder, "outbox") {
		return "sent"
	}
	return "inbound"
}

func localMemorySenderAddress(sender string) string {
	parsed, err := mail.ParseAddress(sender)
	if err == nil && parsed != nil {
		return strings.ToLower(strings.TrimSpace(parsed.Address))
	}
	if at := strings.Index(sender, "@"); at >= 0 {
		fields := strings.Fields(strings.Trim(sender, "<>"))
		for _, field := range fields {
			field = strings.Trim(field, "<>,")
			if strings.Contains(field, "@") {
				return strings.ToLower(field)
			}
		}
	}
	return ""
}

func (b *LocalBackend) SearchMemories(ctx context.Context, query memory.Query) ([]memory.Memory, error) {
	if b == nil || b.memoryService == nil {
		return nil, nil
	}
	b.ensureMemoryRefresh(ctx, ai.PriorityBackground, false)
	if err := b.memoryRefreshError(); err != nil {
		logger.Warn("Herald Memories refresh failed before search: %v", err)
	}
	return b.memoryService.Search(ctx, query)
}

func (b *LocalBackend) ExploreMemories(ctx context.Context, query memory.ExploreQuery) (memory.ExploreResult, error) {
	if b == nil || b.memoryService == nil {
		return memory.BuildExploreResult(nil, query), nil
	}
	b.ensureMemoryRefresh(ctx, ai.PriorityBackground, false)
	if err := b.memoryRefreshError(); err != nil {
		logger.Warn("Herald Memories refresh failed before explore: %v", err)
	}
	return b.memoryService.Explore(ctx, query)
}

func (b *LocalBackend) BuildReplyMemoryContext(ctx context.Context, query memory.ReplyPrepQuery) (memory.ReplyPrep, error) {
	if b == nil || b.memoryService == nil {
		return memory.ReplyPrep{
			Query:       query,
			GeneratedAt: time.Now(),
		}, nil
	}
	b.ensureMemoryRefresh(ctx, ai.PriorityInteractive, b.memoryUpdateCadence() == "compose_open")
	if err := b.memoryRefreshError(); err != nil {
		logger.Warn("Herald Memories refresh failed before reply context: %v", err)
	}
	return b.memoryService.BuildReplyPrep(ctx, query)
}

func (b *LocalBackend) DismissMemoryNudge(ctx context.Context, req memory.NudgeDismissalRequest) error {
	if b == nil || b.memoryService == nil {
		return nil
	}
	if _, err := b.memoryService.DismissNudge(ctx, req); err != nil {
		return err
	}
	return nil
}

func (b *LocalBackend) refreshMemoriesAfterSuccessfulSync() {
	switch b.memoryUpdateCadence() {
	case "after_sync", "background_idle":
		go b.ensureMemoryRefresh(b.lifetime(), ai.PriorityBackground, true)
	}
}

func (b *LocalBackend) memoryUpdateCadence() string {
	settings := memory.DefaultSettings()
	if b != nil && b.cfg != nil {
		settings = b.cfg.Memories
	}
	settings.ApplyDefaults()
	return strings.ToLower(strings.TrimSpace(settings.UpdateRules.Cadence))
}

func (b *LocalBackend) ensureMemoryRefresh(ctx context.Context, priority ai.Priority, force bool) {
	if b == nil || b.memoryService == nil {
		return
	}
	b.memoryRefreshMu.Lock()
	if b.memoryRefreshRan && !force {
		b.memoryRefreshMu.Unlock()
		return
	}
	b.memoryRefreshMu.Unlock()

	b.classifierMu.RLock()
	classifier := b.classifier
	b.classifierMu.RUnlock()
	err := ai.Schedule(classifier, priority, ai.TaskKindMemoryExtraction, "memory", func() error {
		b.memoryRefreshMu.Lock()
		defer b.memoryRefreshMu.Unlock()
		if b.closed.Load() {
			return context.Canceled
		}
		ctx, cancel := context.WithCancel(ctx)
		stop := context.AfterFunc(b.lifetime(), cancel)
		defer stop()
		defer cancel()
		if b.memoryRefreshRan && !force {
			return b.memoryRefreshErr
		}
		result, refreshErr := b.memoryService.Refresh(ctx)
		b.memoryRefreshErr = refreshErr
		b.memoryRefreshRan = true
		if refreshErr != nil {
			logger.Warn("Herald Memories refresh failed: %v", refreshErr)
			return refreshErr
		}
		logger.Info("Herald Memories refresh: scanned=%d extracted=%d written=%d skipped=%d", result.ScannedEmails, result.Extracted, result.Written, result.Skipped)
		return nil
	})
	if err != nil {
		b.memoryRefreshMu.Lock()
		if !b.memoryRefreshRan {
			b.memoryRefreshErr = err
			b.memoryRefreshRan = true
		}
		b.memoryRefreshMu.Unlock()
	}
}

func (b *LocalBackend) memoryRefreshError() error {
	if b == nil {
		return nil
	}
	b.memoryRefreshMu.Lock()
	defer b.memoryRefreshMu.Unlock()
	return b.memoryRefreshErr
}

func (b *LocalBackend) cachedEmailsMatching(folder string, match func(*models.EmailData) bool) []*models.EmailData {
	if b == nil || b.cache == nil || match == nil {
		return nil
	}
	emails, err := b.cache.GetTimelineEmailsWithThreadContext(folder, nil)
	if err != nil {
		return nil
	}
	out := make([]*models.EmailData, 0, len(emails))
	for _, email := range emails {
		if match(email) {
			out = append(out, email)
		}
	}
	return out
}

func (b *LocalBackend) deleteCachedEmailsAfterSourceMutation(emails []*models.EmailData, reason string) {
	for _, email := range emails {
		if email != nil {
			b.deleteCachedEmailAfterSourceMutation(email.MessageRef(), reason)
		}
	}
}

func (b *LocalBackend) deleteCachedEmailAfterSourceMutation(ref models.MessageRef, reason string) {
	if err := b.deleteCachedEmail(ref, reason); err != nil {
		logger.Warn("Failed to prune local source-folder state for %s: %v", ref.MessageID, err)
	}
}

func (b *LocalBackend) markMemoryMessageSourceMissing(ref models.MessageRef, reason string) {
	if b == nil || b.memoryService == nil {
		return
	}
	evidence := memory.Evidence{
		SourceType: memorySourceTypeForFolder(ref.Folder),
		SourceID:   string(ref.SourceID),
		AccountID:  string(ref.AccountID),
		ID:         firstNonEmptyString(ref.LocalID, ref.MessageID),
		MessageID:  ref.MessageID,
		LocalID:    ref.LocalID,
		Folder:     ref.Folder,
	}
	if _, err := b.memoryService.MarkSourceMissing(context.Background(), evidence, reason); err != nil {
		logger.Warn("Herald Memories source-missing propagation failed for %s: %v", ref.MessageID, err)
	}
}

func memorySourceTypeForFolder(folder string) string {
	folder = strings.ToLower(strings.TrimSpace(folder))
	if strings.Contains(folder, "sent") {
		return memory.SourceSentEmail
	}
	return memory.SourceEmail
}

// --- Unsubscribed senders ---

func (b *LocalBackend) RecordUnsubscribe(sender, method, url string) error {
	return b.cache.RecordUnsubscribe(sender, method, url)
}

func (b *LocalBackend) IsUnsubscribedSender(sender string) (bool, error) {
	return b.cache.IsUnsubscribedSender(sender)
}

// --- Reply / Forward / Attachments ---

func (b *LocalBackend) ReplyToEmail(messageID, replyBody string) error {
	return b.ReplyToEmailWithOptions(messageID, models.ReplyEmailOptions{
		Body:             replyBody,
		PreservationMode: models.PreservationModeSafe,
	})
}

func (b *LocalBackend) ReplyToEmailWithOptions(messageID string, opts models.ReplyEmailOptions) error {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return fmt.Errorf("get email: %w", err)
	}
	if email == nil {
		return fmt.Errorf("email %s not found", messageID)
	}
	result, err := b.GetMessage(context.Background(), email.MessageRef())
	if err != nil {
		return fmt.Errorf("fetch original body: %w", err)
	}
	body := result.Body
	subject := buildReplySubject(email.Subject)
	from := defaultMailAddressForConfig(b.cfg)
	return b.SendCompose(ComposeSendRequest{
		From:    from,
		To:      email.Sender,
		Subject: subject,
		Preserved: &appsmtp.PreservedMessageRequest{
			Kind:            models.PreservedMessageKindReply,
			Mode:            models.NormalizePreservationMode(opts.PreservationMode),
			From:            from,
			To:              email.Sender,
			Subject:         subject,
			TopNoteMarkdown: opts.Body,
			Original:        preservedOriginalFromEmail(email, body, false),
		},
	})
}

func (b *LocalBackend) ForwardEmail(messageID, to, forwardBody string) error {
	return b.ForwardEmailWithOptions(messageID, models.ForwardEmailOptions{
		To:               to,
		Body:             forwardBody,
		PreservationMode: models.PreservationModeSafe,
	})
}

func (b *LocalBackend) ForwardEmailWithOptions(messageID string, opts models.ForwardEmailOptions) error {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return fmt.Errorf("get email: %w", err)
	}
	if email == nil {
		return fmt.Errorf("email %s not found", messageID)
	}
	result, err := b.GetMessage(context.Background(), email.MessageRef())
	if err != nil {
		return fmt.Errorf("fetch original body: %w", err)
	}
	body := result.Body
	subject := buildForwardSubject(email.Subject)
	from := defaultMailAddressForConfig(b.cfg)
	return b.SendCompose(ComposeSendRequest{
		From:    from,
		To:      opts.To,
		Subject: subject,
		Preserved: &appsmtp.PreservedMessageRequest{
			Kind:                           models.PreservedMessageKindForward,
			Mode:                           models.NormalizePreservationMode(opts.PreservationMode),
			From:                           from,
			To:                             opts.To,
			Subject:                        subject,
			TopNoteMarkdown:                opts.Body,
			Original:                       preservedOriginalFromEmail(email, body, true),
			OmitOriginalAttachments:        opts.OmitOriginalAttachments,
			OmittedOriginalAttachmentNames: opts.OmittedOriginalAttachmentNames,
		},
	})
}

func preservedOriginalFromEmail(email *models.EmailData, body *models.EmailBody, includeAttachments bool) models.PreservedMessageOriginal {
	if body == nil {
		body = &models.EmailBody{}
	}
	messageID := body.MessageID
	if messageID == "" && email != nil {
		messageID = email.MessageID
	}
	original := models.PreservedMessageOriginal{
		MessageID:    messageID,
		InReplyTo:    body.InReplyTo,
		References:   body.References,
		TextPlain:    body.TextPlain,
		TextHTML:     body.TextHTML,
		InlineImages: body.InlineImages,
	}
	if email != nil {
		original.Sender = email.Sender
		original.Subject = email.Subject
		original.Date = email.Date
	}
	if includeAttachments {
		original.Attachments = body.Attachments
	}
	return original
}

func buildReplySubject(subject string) string {
	if strings.HasPrefix(strings.ToLower(subject), "re:") {
		return subject
	}
	return "Re: " + subject
}

func buildForwardSubject(subject string) string {
	lower := strings.ToLower(subject)
	if strings.HasPrefix(lower, "re: ") {
		subject = subject[4:]
	} else if strings.HasPrefix(lower, "fwd: ") {
		subject = subject[5:]
	}
	return "Fwd: " + subject
}

func (b *LocalBackend) ListAttachments(messageID string) ([]models.Attachment, error) {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return nil, fmt.Errorf("get email: %w", err)
	}
	if email == nil {
		return nil, fmt.Errorf("email %s not found", messageID)
	}
	result, err := b.GetMessage(context.Background(), email.MessageRef())
	if err != nil {
		return nil, fmt.Errorf("fetch body: %w", err)
	}
	body := result.Body
	if body == nil {
		return nil, fmt.Errorf("fetch body: empty body")
	}
	// Zero out binary data — return metadata only
	for i := range body.Attachments {
		body.Attachments[i].Data = nil
	}
	return body.Attachments, nil
}

func (b *LocalBackend) GetAttachment(messageID, filename string) (*models.Attachment, error) {
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return nil, fmt.Errorf("get email: %w", err)
	}
	if email == nil {
		return nil, fmt.Errorf("email %s not found", messageID)
	}
	result, err := b.GetMessage(context.Background(), email.MessageRef())
	if err != nil {
		return nil, fmt.Errorf("fetch body: %w", err)
	}
	body := result.Body
	if body == nil {
		return nil, fmt.Errorf("fetch body: empty body")
	}
	for _, a := range body.Attachments {
		if attachmentMatchesLookup(a, filename) {
			aCopy := a
			return &aCopy, nil
		}
	}
	return nil, fmt.Errorf("attachment %q not found in message %s", filename, messageID)
}

func attachmentMatchesLookup(a models.Attachment, lookup string) bool {
	lookup = strings.TrimSpace(lookup)
	if lookup == "" {
		return false
	}
	return strings.EqualFold(a.Filename, lookup) || strings.EqualFold(a.PartPath, lookup)
}

// --- Drafts ---

func (b *LocalBackend) SaveDraft(to, cc, bcc, subject, body string) (uint32, string, error) {
	from := defaultMailAddressForConfig(b.cfg)
	raw, err := appsmtp.BuildDraftMessage(from, to, cc, bcc, subject, body)
	if err != nil {
		return 0, "", fmt.Errorf("build draft message: %w", err)
	}
	return b.mailSource.AppendDraft(context.Background(), raw)
}

func (b *LocalBackend) SaveRawDraft(raw []byte) (uint32, string, error) {
	return b.mailSource.AppendDraft(context.Background(), raw)
}

func (b *LocalBackend) SaveDraftForAccount(_ models.SourceID, to, cc, bcc, subject, body string) (uint32, string, error) {
	return b.SaveDraft(to, cc, bcc, subject, body)
}

func (b *LocalBackend) SaveRawDraftForAccount(_ models.SourceID, raw []byte) (uint32, string, error) {
	return b.SaveRawDraft(raw)
}

func (b *LocalBackend) DeleteDraftForAccount(_ models.SourceID, uid uint32, folder string) error {
	return b.DeleteDraft(uid, folder)
}

func (b *LocalBackend) SendDraftForAccount(_ models.SourceID, uid uint32, folder string) error {
	return b.SendDraft(uid, folder)
}

func (b *LocalBackend) ListDrafts() ([]*models.Draft, error) {
	return b.mailSource.ListDrafts(context.Background())
}

func (b *LocalBackend) DeleteDraft(uid uint32, folder string) error {
	return b.mailSource.DeleteDraft(context.Background(), uid, folder)
}

func (b *LocalBackend) SendDraft(uid uint32, folder string) error {
	if sender, ok := b.mailSource.(interface {
		SendDraft(context.Context, uint32, string) error
	}); ok {
		return sender.SendDraft(context.Background(), uid, folder)
	}
	body, err := b.FetchEmailBody(folder, uid)
	if err != nil {
		return fmt.Errorf("fetch draft body: %w", err)
	}
	if body == nil {
		return fmt.Errorf("draft body unavailable")
	}
	to := strings.TrimSpace(body.To)
	subject := strings.TrimSpace(body.Subject)
	if to == "" {
		return fmt.Errorf("draft has no To header")
	}
	if subject == "" {
		return fmt.Errorf("draft has no Subject header")
	}
	from := strings.TrimSpace(body.From)
	if from == "" {
		from = defaultMailAddressForConfig(b.cfg)
	}
	plain := body.TextPlain
	htmlBody := body.TextHTML
	if strings.TrimSpace(htmlBody) == "" {
		htmlBody, plain = appsmtp.MarkdownToHTMLAndPlain(plain)
	}
	mailer := appsmtp.New(b.cfg)
	if err := mailer.SendWithInlineImages(from, to, subject, plain, htmlBody, body.CC, body.BCC, nil, nil); err != nil {
		return err
	}
	if err := b.DeleteDraft(uid, folder); err != nil {
		logger.Error("SendDraft: sent uid %d from %s but failed to delete source draft: %v", uid, folder, err)
	}
	return nil
}

// --- Bulk operations ---

func (b *LocalBackend) DeleteThread(folder, subject string) error {
	emails, err := b.GetEmailsByThread(folder, subject)
	if err != nil {
		return fmt.Errorf("DeleteThread get thread: %w", err)
	}
	var firstErr error
	for _, email := range emails {
		if err := b.DeleteEmail(email.MessageID, folder); err != nil {
			logger.Warn("DeleteThread: failed to delete %s: %v", email.MessageID, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (b *LocalBackend) BulkDelete(messageIDs []string) error {
	var firstErr error
	refs := make([]models.MessageRef, 0, len(messageIDs))
	for _, id := range messageIDs {
		email, err := b.cache.GetEmailByID(id)
		if err != nil {
			logger.Warn("BulkDelete: lookup %s: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if email == nil {
			continue
		}
		refs = append(refs, email.MessageRef())
	}
	if len(refs) > 0 {
		if err := b.DeleteEmailsByRef(refs); err != nil {
			logger.Warn("BulkDelete: batch delete: %v", err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (b *LocalBackend) ArchiveThread(folder, subject string) error {
	emails, err := b.GetEmailsByThread(folder, subject)
	if err != nil {
		return fmt.Errorf("ArchiveThread get thread: %w", err)
	}
	var firstErr error
	for _, email := range emails {
		if err := b.ArchiveEmail(email.MessageID, folder); err != nil {
			logger.Warn("ArchiveThread: failed to archive %s: %v", email.MessageID, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (b *LocalBackend) BulkMove(messageIDs []string, toFolder string) error {
	var firstErr error
	for _, id := range messageIDs {
		email, err := b.cache.GetEmailByID(id)
		if err != nil {
			logger.Warn("BulkMove: lookup %s: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		if email == nil {
			continue
		}
		if err := b.MoveEmail(id, email.Folder, toFolder); err != nil {
			logger.Warn("BulkMove: move %s: %v", id, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	return firstErr
}

func (b *LocalBackend) UnsubscribeSender(messageID string) error {
	return b.UnsubscribeSenderContext(b.lifetime(), messageID)
}

func (b *LocalBackend) UnsubscribeSenderContext(parent context.Context, messageID string) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	stop := context.AfterFunc(b.lifetime(), cancel)
	defer stop()
	if err := ctx.Err(); err != nil {
		return err
	}
	if b.closed.Load() {
		return context.Canceled
	}
	email, err := b.cache.GetEmailByID(messageID)
	if err != nil {
		return fmt.Errorf("UnsubscribeSender lookup: %w", err)
	}
	if email == nil {
		return fmt.Errorf("UnsubscribeSender: message %s not found", messageID)
	}
	result, err := b.GetMessage(ctx, email.MessageRef())
	if err != nil {
		return fmt.Errorf("UnsubscribeSender fetch body: %w", err)
	}
	body := result.Body
	if body == nil {
		return fmt.Errorf("UnsubscribeSender fetch body: empty body")
	}
	raw := body.ListUnsubscribe
	if raw == "" {
		return fmt.Errorf("no List-Unsubscribe header found for message %s", messageID)
	}

	// Parse angle-bracket-delimited URIs: <https://...>, <http://...>, <mailto:...>
	var httpsURL, httpURL string
	parts := strings.Split(raw, ",")
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if len(part) >= 2 && part[0] == '<' && part[len(part)-1] == '>' {
			part = part[1 : len(part)-1]
		}
		if strings.HasPrefix(part, "https://") && httpsURL == "" {
			httpsURL = part
		} else if strings.HasPrefix(part, "http://") && httpURL == "" {
			httpURL = part
		}
	}

	// One-click POST (RFC 8058)
	if body.ListUnsubscribePost == "List-Unsubscribe=One-Click" {
		err := unsubscribe.Default.Post(ctx, httpsURL)
		if err != nil {
			return fmt.Errorf("UnsubscribeSender POST failed: %w", err)
		}
		_ = b.RecordUnsubscribe(email.Sender, "one-click", httpsURL)
		return nil
	}

	// Browser fallback
	if err := ctx.Err(); err != nil {
		return err
	}
	webURL := httpsURL
	if webURL == "" {
		webURL = httpURL
	}
	if webURL == "" {
		return fmt.Errorf("no usable HTTP/HTTPS unsubscribe URL found")
	}

	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", webURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", webURL)
	default:
		cmd = exec.Command("xdg-open", webURL)
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("UnsubscribeSender open browser: %w", err)
	}
	_ = b.RecordUnsubscribe(email.Sender, "browser-opened", webURL)
	return nil
}

func (b *LocalBackend) SoftUnsubscribeSender(sender, toFolder string) error {
	if toFolder == "" {
		toFolder = "Disabled Subscriptions"
	}
	rule := &models.Rule{
		Name:         "Soft unsub: " + sender,
		Enabled:      true,
		TriggerType:  models.TriggerSender,
		TriggerValue: sender,
		Actions: []models.RuleAction{{
			Type:       models.ActionMove,
			DestFolder: toFolder,
		}},
	}
	return b.SaveRule(rule)
}

// --- Folder management ---

func (b *LocalBackend) CreateFolder(name string) error {
	return b.mailSource.CreateMailbox(context.Background(), name)
}

func (b *LocalBackend) RenameFolder(existingName, newName string) error {
	return b.mailSource.RenameMailbox(context.Background(), existingName, newName)
}

func (b *LocalBackend) DeleteFolder(name string) error {
	return b.mailSource.DeleteMailbox(context.Background(), name)
}

// SyncAllFolders triggers background sync for all known folders.
// Load() is async (starts a goroutine), so this returns immediately with 0.
func (b *LocalBackend) SyncAllFolders() (int, error) {
	folders, err := b.ListFolders()
	if err != nil {
		return 0, fmt.Errorf("list folders: %w", err)
	}
	for _, folder := range folders {
		b.Load(folder)
	}
	return 0, nil
}

// GetSyncStatus returns per-folder message counts by listing folders then
// fetching their status from the IMAP server.
func (b *LocalBackend) GetSyncStatus() (map[string]models.FolderStatus, error) {
	folders, err := b.ListFolders()
	if err != nil {
		return nil, fmt.Errorf("list folders: %w", err)
	}
	return b.GetFolderStatus(folders)
}

// --- Cleanup rules ---

func (b *LocalBackend) GetAllCleanupRules() ([]*models.CleanupRule, error) {
	return b.cache.GetAllCleanupRules()
}

func (b *LocalBackend) SaveCleanupRule(rule *models.CleanupRule) error {
	return b.cache.SaveCleanupRule(rule)
}

func (b *LocalBackend) DeleteCleanupRule(id int64) error {
	return b.cache.DeleteCleanupRule(id)
}

func (b *LocalBackend) PreviewCleanupRulesDryRun(req models.RuleDryRunRequest) (*models.RuleDryRunReport, error) {
	rules := []*models.CleanupRule{}
	if req.CleanupRule != nil {
		rules = []*models.CleanupRule{req.CleanupRule}
		req.IncludeDisabled = true
	} else {
		var err error
		rules, err = b.cache.GetAllCleanupRules()
		if err != nil {
			return nil, err
		}
		if req.RuleID != 0 {
			req.IncludeDisabled = true
		}
	}

	report := &models.RuleDryRunReport{
		Kind:        models.RuleDryRunKindCleanup,
		Scope:       backendDryRunScope(req, "cleanup rules"),
		Folder:      req.Folder,
		DryRun:      true,
		GeneratedAt: time.Now(),
	}
	matches := make(map[string]bool)
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		if req.RuleID != 0 && rule.ID != req.RuleID {
			continue
		}
		if !req.IncludeDisabled && !rule.Enabled {
			continue
		}
		report.RuleCount++
		emails, err := b.cache.FindEmailsMatchingCleanupRule(rule)
		if err != nil {
			return nil, err
		}
		for _, email := range b.filterByValidIDs(emails) {
			if req.Folder != "" && !req.AllFolders && email.Folder != req.Folder {
				continue
			}
			ref := email.MessageRef()
			matches[email.MessageID] = true
			report.Rows = append(report.Rows, models.RuleDryRunRow{
				RuleID:    rule.ID,
				RuleName:  cleanupRuleName(rule),
				SourceID:  ref.SourceID,
				AccountID: ref.AccountID,
				LocalID:   ref.LocalID,
				MessageID: email.MessageID,
				Sender:    email.Sender,
				Domain:    backendSenderDomain(email.Sender),
				Folder:    email.Folder,
				Subject:   email.Subject,
				Date:      email.Date,
				Action:    rule.Action,
				Target:    cleanupActionTarget(rule.Action),
			})
		}
	}
	report.MatchCount = len(matches)
	report.ActionCount = len(report.Rows)
	return report, nil
}

func backendDryRunScope(req models.RuleDryRunRequest, noun string) string {
	scope := "selected"
	if req.RuleID == 0 && req.Rule == nil && req.CleanupRule == nil {
		scope = "all"
	}
	if req.AllFolders {
		return scope + " " + noun + " / all folders"
	}
	if req.Folder != "" {
		return scope + " " + noun + " / " + req.Folder
	}
	return scope + " " + noun
}

func cleanupRuleName(rule *models.CleanupRule) string {
	if strings.TrimSpace(rule.Name) != "" {
		return rule.Name
	}
	return rule.MatchType + ":" + rule.MatchValue
}

func cleanupActionTarget(action string) string {
	if action == "delete" {
		return "Trash"
	}
	return "Archive"
}

func backendSenderDomain(sender string) string {
	sender = strings.TrimSpace(sender)
	if lt := strings.LastIndex(sender, "<"); lt >= 0 {
		if gt := strings.Index(sender[lt:], ">"); gt >= 0 {
			sender = sender[lt+1 : lt+gt]
		}
	}
	at := strings.LastIndex(sender, "@")
	if at < 0 {
		return ""
	}
	return strings.ToLower(sender[at+1:])
}

func (b *LocalBackend) UpdateRawDraftForAccount(_ models.SourceID, uid uint32, folder string, raw []byte) (uint32, string, error) {
	updater, ok := b.mailSource.(interface {
		UpdateDraft(context.Context, uint32, string, []byte) (uint32, string, error)
	})
	if !ok {
		return 0, "", ErrDraftUpdateUnsupported
	}
	return updater.UpdateDraft(context.Background(), uid, folder, raw)
}

func (b *LocalBackend) CacheBodyTextByRef(ref models.MessageRef, text string) error {
	return b.cache.CacheBodyTextByRef(ref, text)
}
