package backend

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/demo"
	"github.com/herald-email/herald-mail-app/internal/imap"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
	rulesengine "github.com/herald-email/herald-mail-app/internal/rules"
	"github.com/herald-email/herald-mail-app/internal/searchquery"
)

// DemoBackendMarker is detected by the app to show [DEMO] in the status bar.
type DemoBackendMarker interface {
	IsDemo() bool
}

// DemoBackend implements Backend with synthetic in-memory data.
// No IMAP connection or SQLite database is required.
type DemoBackend struct {
	mailLabels          map[string]map[string]bool
	mu                  sync.Mutex
	emails              []*models.EmailData
	rules               []*models.Rule
	cleanupRules        []*models.CleanupRule
	prompts             []*models.CustomPrompt
	classifications     map[string]string
	savedSearches       []*models.SavedSearch
	calendarCollections []models.CalendarCollection
	calendarEvents      []models.CalendarEvent
	deletedIDs          map[string]bool
	movedIDs            map[string]bool
	moveFolders         map[string]bool
	progressCh          chan models.ProgressInfo
	syncEventsCh        chan models.FolderSyncEvent
	newEmailsCh         chan models.NewEmailsNotification
	validIDsCh          chan map[string]bool
	groupByDomain       bool
	bodyCache           map[string]string // messageID → cached body text
	nextSearchID        int
	nextRuleID          int64
	nextCleanupRuleID   int64
	nextPromptID        int64
	unsubscribedSenders map[string]bool
	draftBodies         map[string]*models.EmailBody
	draftAccount        AccountInfo
	nextDraftUID        uint32
}

// compile-time check that DemoBackend satisfies the Backend interface.
var _ Backend = (*DemoBackend)(nil)

// NewDemoBackend creates a DemoBackend pre-loaded with synthetic email data.
func NewDemoBackend() *DemoBackend {
	d := &DemoBackend{
		emails:              seedDemoEmails(),
		draftBodies:         make(map[string]*models.EmailBody),
		draftAccount:        AccountInfo{Address: "demo@demo.local"},
		rules:               seedDemoRules(),
		cleanupRules:        seedDemoCleanupRules(),
		classifications:     demo.Classifications(),
		calendarCollections: demo.CalendarCollections(),
		calendarEvents:      demo.CalendarEvents(),
		deletedIDs:          make(map[string]bool),
		bodyCache:           make(map[string]string),
		unsubscribedSenders: make(map[string]bool),
		progressCh:          make(chan models.ProgressInfo, 100),
		syncEventsCh:        make(chan models.FolderSyncEvent, 100),
		newEmailsCh:         make(chan models.NewEmailsNotification, 10),
		validIDsCh:          make(chan map[string]bool, 1),
		nextSearchID:        1,
		nextRuleID:          100,
		nextCleanupRuleID:   100,
		nextPromptID:        1,
	}
	for _, email := range d.emails {
		d.nextDraftUID = max(d.nextDraftUID, email.UID)
	}
	return d
}

func NewScopedDemoBackend(info AccountInfo) *DemoBackend {
	info = normalizeAccountInfo(info)
	d := NewDemoBackend()
	d.draftAccount = info
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, email := range d.emails {
		email.SourceID = info.SourceID
		email.AccountID = info.AccountID
		ref := email.MessageRef()
		email.LocalID = ref.LocalID
	}
	calendarSourceID := scopedDemoCalendarSourceID(info.SourceID)
	for i := range d.calendarCollections {
		d.calendarCollections[i].Ref.SourceID = calendarSourceID
		d.calendarCollections[i].Ref.AccountID = info.AccountID
	}
	for i := range d.calendarEvents {
		d.calendarEvents[i].Ref.SourceID = calendarSourceID
		d.calendarEvents[i].Ref.AccountID = info.AccountID
		d.calendarEvents[i].Ref.LocalID = ""
		d.calendarEvents[i].Ref = d.calendarEvents[i].Ref.WithDefaults()
	}
	return d
}

func scopedDemoCalendarSourceID(mailSourceID models.SourceID) models.SourceID {
	value := strings.TrimSpace(string(mailSourceID))
	value = strings.TrimSuffix(value, "-mail")
	if value == "" || value == string(models.DefaultMailSourceID) {
		return demo.CalendarSourceID
	}
	return models.SourceID(value + "-calendar")
}

func NewMultiDemoBackend() *MultiBackend {
	work := AccountInfo{
		SourceID:    "work-mail",
		AccountID:   "work",
		DisplayName: "Work Mail",
		Provider:    "demo-imap",
		Address:     "work@demo.local",
	}
	personal := AccountInfo{
		SourceID:    "personal-mail",
		AccountID:   "personal",
		DisplayName: "Personal",
		Provider:    "demo-imap",
		Address:     "personal@demo.local",
	}
	backend, err := NewMultiBackend([]AccountBackend{
		{Info: work, Backend: NewScopedDemoBackend(work)},
		{Info: personal, Backend: NewScopedDemoBackend(personal)},
	})
	if err != nil {
		return nil
	}
	return backend
}

func seedDemoRules() []*models.Rule {
	return []*models.Rule{
		{
			ID:           1,
			Name:         "Archive Packet Press newsletters",
			Enabled:      true,
			TriggerType:  models.TriggerSender,
			TriggerValue: "newsletter@packetpress.example",
			Actions: []models.RuleAction{{
				Type:       models.ActionMove,
				DestFolder: "Newsletters",
			}},
			CreatedAt: time.Now().AddDate(0, 0, -14),
		},
		{
			ID:           2,
			Name:         "Notify important cloud billing",
			Enabled:      true,
			TriggerType:  models.TriggerCategory,
			TriggerValue: "Important",
			Actions: []models.RuleAction{{
				Type:        models.ActionNotify,
				NotifyTitle: "Important mail",
			}},
			CreatedAt: time.Now().AddDate(0, 0, -7),
		},
	}
}

func seedDemoCleanupRules() []*models.CleanupRule {
	return []*models.CleanupRule{
		{
			ID:            1,
			Name:          "Archive old Packet Press",
			MatchType:     "sender",
			MatchValue:    "newsletter@packetpress.example",
			Action:        "archive",
			OlderThanDays: 10,
			Enabled:       true,
			CreatedAt:     time.Now().AddDate(0, 0, -10),
		},
		{
			ID:            2,
			Name:          "Delete old travel offers",
			MatchType:     "domain",
			MatchValue:    "trailpost.example",
			Action:        "delete",
			OlderThanDays: 7,
			Enabled:       true,
			CreatedAt:     time.Now().AddDate(0, 0, -10),
		},
	}
}

// IsDemo satisfies DemoBackendMarker.
func (d *DemoBackend) IsDemo() bool { return true }

func (d *DemoBackend) EstimateOfflineCacheStorageReclaim(policy string) (models.PreviewCacheStorageEstimate, error) {
	d.mu.Lock()
	rows := len(d.emails)
	d.mu.Unlock()
	return models.PreviewCacheStorageEstimate{
		Policy:      config.NormalizeCacheStoragePolicy(policy),
		RowsScanned: rows,
	}, nil
}

func (d *DemoBackend) ReclaimOfflineCacheStorage(policy string) (models.PreviewCacheReclaimResult, error) {
	estimate, err := d.EstimateOfflineCacheStorageReclaim(policy)
	if err != nil {
		return models.PreviewCacheReclaimResult{}, err
	}
	return models.PreviewCacheReclaimResult{
		Estimate:  estimate,
		Compacted: true,
	}, nil
}

// --- Backend interface ---

// Load sends fake progress events and then signals completion.
func (d *DemoBackend) Load(folder string) {
	go func() {
		generation := time.Now().UnixNano()
		d.syncEventsCh <- withDefaultFolderSyncScope(models.FolderSyncEvent{
			Folder:     folder,
			Generation: generation,
			Phase:      models.SyncPhaseSyncStarted,
			Message:    "Connecting to demo backend…",
		})
		d.syncEventsCh <- withDefaultFolderSyncScope(models.FolderSyncEvent{
			Folder:     folder,
			Generation: generation,
			Phase:      models.SyncPhaseSnapshotReady,
			Message:    "Rendering demo data…",
		})
		d.mu.Lock()
		count := len(d.emails)
		d.mu.Unlock()
		phases := []models.ProgressInfo{
			{Phase: "connecting", Message: "Connecting to demo backend…"},
			{Phase: "scanning", Message: "Scanning demo emails…", Current: 25, Total: 50},
			{Phase: "scanning", Message: "Scanning demo emails…", Current: 50, Total: 50},
			{Phase: "complete", Message: "Demo data loaded", ProcessedEmails: count, NewEmails: count},
		}
		for _, p := range phases {
			time.Sleep(50 * time.Millisecond)
			d.progressCh <- p
			eventPhase := models.SyncPhaseSyncStarted
			eventCount := 0
			if p.Current > 0 {
				eventPhase = models.SyncPhaseRowsCached
				eventCount = p.Current
			}
			if p.Phase == "complete" {
				eventPhase = models.SyncPhaseComplete
				eventCount = 1
			}
			d.syncEventsCh <- withDefaultFolderSyncScope(models.FolderSyncEvent{
				Folder:     folder,
				Generation: generation,
				Phase:      eventPhase,
				Message:    p.Message,
				Current:    p.Current,
				Total:      p.Total,
				EventCount: eventCount,
			})
		}
	}()
}

// Progress returns the read-only progress channel.
func (d *DemoBackend) Progress() <-chan models.ProgressInfo {
	return d.progressCh
}

func (d *DemoBackend) SyncEvents() <-chan models.FolderSyncEvent {
	return d.syncEventsCh
}

// GetSenderStatistics computes stats from the in-memory email slice.
func (d *DemoBackend) GetSenderStatistics(folder string) (map[string]*models.SenderStats, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	stats := make(map[string]*models.SenderStats)
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		key := e.Sender
		if d.groupByDomain {
			key = extractDemoEmailDomain(e.Sender)
		}
		s, ok := stats[key]
		if !ok {
			s = &models.SenderStats{
				FirstEmail: e.Date,
				LastEmail:  e.Date,
			}
			stats[key] = s
		}
		s.TotalEmails++
		s.AvgSize = (s.AvgSize*float64(s.TotalEmails-1) + float64(e.Size)) / float64(s.TotalEmails)
		if e.HasAttachments {
			s.WithAttachments++
		}
		if e.Date.Before(s.FirstEmail) {
			s.FirstEmail = e.Date
		}
		if e.Date.After(s.LastEmail) {
			s.LastEmail = e.Date
		}
	}
	return stats, nil
}

// GetEmailsBySender returns emails grouped by sender.
func (d *DemoBackend) GetEmailsBySender(folder string) (map[string][]*models.EmailData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	result := make(map[string][]*models.EmailData)
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		key := e.Sender
		if d.groupByDomain {
			key = extractDemoEmailDomain(e.Sender)
		}
		result[key] = append(result[key], e)
	}
	return result, nil
}

// GetTimelineEmails returns all emails sorted by date descending.
func (d *DemoBackend) GetTimelineEmails(folder string) ([]*models.EmailData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out []*models.EmailData
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date.After(out[j].Date)
	})
	return out, nil
}

// GetAllMailOnlyView returns an unsupported diagnostic result in demo mode.
func (d *DemoBackend) GetAllMailOnlyView() (*models.VirtualFolderResult, error) {
	return &models.VirtualFolderResult{
		Name:      "All Mail only",
		Supported: false,
		Reason:    "Demo mode does not expose All Mail only diagnostics",
		Emails:    []*models.EmailData{},
	}, nil
}

// GetEmailByID returns a single email by message ID.
func (d *DemoBackend) GetEmailByID(messageID string) (*models.EmailData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, e := range d.emails {
		if e.MessageID == messageID {
			return e, nil
		}
	}
	return nil, nil
}

func (d *DemoBackend) GetEmailByRef(ref models.MessageRef) (*models.EmailData, error) {
	// A citation can name the account and message without knowing the folder.
	// Do not turn that omission into an exact match for a synthetic local ID.
	partial := ref.MessageID != "" && ref.Folder == "" && ref.LocalID == ""
	ref = ref.WithDefaults()
	if partial {
		ref.LocalID = ""
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	var match *models.EmailData
	for _, email := range d.emails {
		if d.deletedIDs[email.MessageID] {
			continue
		}
		emailRef := email.MessageRef()
		if ref.LocalID != "" && emailRef.LocalID != ref.LocalID {
			continue
		}
		if ref.MessageID != "" && emailRef.MessageID != ref.MessageID {
			continue
		}
		if ref.SourceID != "" && emailRef.SourceID != ref.SourceID {
			continue
		}
		if ref.AccountID != "" && emailRef.AccountID != ref.AccountID {
			continue
		}
		if ref.Folder != "" && emailRef.Folder != ref.Folder {
			continue
		}
		if ref.UID != 0 && emailRef.UID != ref.UID {
			continue
		}
		if !partial {
			return email, nil
		}
		if match != nil {
			return nil, nil // The same Message-ID may occur in multiple folders.
		}
		match = email
	}
	return match, nil
}

// Callers hold d.mu. Return a copy so reader edits cannot mutate a saved draft.
func (d *DemoBackend) demoBodyLocked(messageID string) (*models.EmailBody, bool) {
	if body := d.draftBodies[messageID]; body != nil {
		return cloneEmailBody(body), true
	}
	return demo.BodyByMessageID(messageID)
}

// FetchEmailBody returns a synthetic email body.
func (d *DemoBackend) FetchEmailBody(folder string, uid uint32) (*models.EmailBody, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, e := range d.emails {
		if e.UID == uid && (folder == "" || folder == e.Folder) {
			if body, ok := d.demoBodyLocked(e.MessageID); ok {
				d.bodyCache[e.MessageID] = body.TextPlain
				return body, nil
			}
		}
	}
	return &models.EmailBody{TextPlain: "(Demo body unavailable)"}, nil
}

// ErrDemoAttachmentSave distinguishes a simulated save from a write to disk.
var ErrDemoAttachmentSave = errors.New("demo attachment save simulated")

func (d *DemoBackend) SaveAttachment(attachment *models.Attachment, destPath string) error {
	return ErrDemoAttachmentSave
}

// DeleteSenderEmails removes all emails from a sender.
func (d *DemoBackend) DeleteSenderEmails(sender, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, e := range d.emails {
		if e.Sender == sender && (folder == "" || e.Folder == folder) {
			d.deletedIDs[e.MessageID] = true
		}
	}
	return nil
}

// DeleteDomainEmails removes all emails from a domain.
func (d *DemoBackend) DeleteDomainEmails(domain, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	for _, e := range d.emails {
		if extractDemoEmailDomain(e.Sender) == domain && (folder == "" || e.Folder == folder) {
			d.deletedIDs[e.MessageID] = true
		}
	}
	return nil
}

// DeleteEmail removes a single email.
func (d *DemoBackend) DeleteEmail(messageID, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.deletedIDs[messageID] = true
	return nil
}

func (d *DemoBackend) DeleteCachedEmail(ref models.MessageRef) error {
	ref = ref.WithDefaults()
	if strings.TrimSpace(ref.MessageID) == "" {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()

	d.deletedIDs[ref.MessageID] = true
	delete(d.bodyCache, ref.MessageID)
	return nil
}

// ArchiveEmail marks a single email as archived (removed from active list).
func (d *DemoBackend) ArchiveEmail(messageID, folder string) error {
	return d.DeleteEmail(messageID, folder)
}

// ArchiveSenderEmails archives all emails from a sender.
func (d *DemoBackend) ArchiveSenderEmails(sender, folder string) error {
	return d.DeleteSenderEmails(sender, folder)
}

// MoveEmail preserves synthetic mail in its destination so demo moves can be
// exercised without an IMAP server. Replace the row to keep UI snapshots stable.
func (d *DemoBackend) MoveEmail(messageID, fromFolder, toFolder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if strings.TrimSpace(toFolder) == "" {
		return fmt.Errorf("destination folder is empty")
	}
	for i, email := range d.emails {
		if email.MessageID != messageID || d.deletedIDs[messageID] || !d.demoEmailInFolder(email, fromFolder) {
			continue
		}
		if d.movedIDs == nil {
			d.movedIDs = make(map[string]bool)
		}
		if d.moveFolders == nil {
			d.moveFolders = make(map[string]bool)
		}
		d.moveFolders[email.Folder] = true
		d.moveFolders[toFolder] = true
		copy := *email
		copy.Folder = toFolder
		d.emails[i] = &copy
		d.movedIDs[messageID] = true
		return nil
	}
	return fmt.Errorf("message not found in source folder")
}

// The seeded demo historically treats INBOX as an aggregate. Preserve that
// tutorial behavior for untouched rows, but respect explicit user moves.
func (d *DemoBackend) demoEmailInFolder(email *models.EmailData, folder string) bool {
	return folder == "" || email.Folder == folder || (folder == "INBOX" && !d.movedIDs[email.MessageID] && d.draftBodies[email.MessageID] == nil)
}

// ListFolders returns a fixed folder list derived from demo emails.
func (d *DemoBackend) ListFolders() ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	seen := make(map[string]bool)
	var folders []string
	for _, e := range d.emails {
		if !seen[e.Folder] {
			seen[e.Folder] = true
			folders = append(folders, e.Folder)
		}
	}
	for folder := range d.moveFolders {
		if !seen[folder] {
			folders = append(folders, folder)
		}
	}
	sort.Strings(folders)
	return folders, nil
}

// GetFolderStatus returns synthetic message counts per folder.
func (d *DemoBackend) GetFolderStatus(folders []string) (map[string]models.FolderStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	result := make(map[string]models.FolderStatus)
	for _, f := range folders {
		var total, unseen int
		for _, e := range d.emails {
			if d.deletedIDs[e.MessageID] {
				continue
			}
			if e.Folder == f {
				total++
				if !e.IsRead {
					unseen++
				}
			}
		}
		result[f] = models.FolderStatus{Total: total, Unseen: unseen}
	}
	return result, nil
}

// GetClassifications returns the in-memory classification map.
func (d *DemoBackend) GetClassifications(folder string) (map[string]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	out := make(map[string]string)
	for k, v := range d.classifications {
		out[k] = v
	}
	return out, nil
}

// SetClassification stores a classification for a message.
func (d *DemoBackend) SetClassification(messageID, category string) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.classifications[messageID] = category
	return nil
}

func (d *DemoBackend) SetClassificationByRef(ref models.MessageRef, category string) error {
	ref = ref.WithDefaults()
	d.mu.Lock()
	defer d.mu.Unlock()

	d.classifications[ref.MessageID] = category
	if ref.LocalID != "" {
		d.classifications[ref.LocalID] = category
	}
	return nil
}

// GetUnclassifiedIDs returns message IDs without a classification.
func (d *DemoBackend) GetUnclassifiedIDs(folder string) ([]string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var ids []string
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		if _, classified := d.classifications[e.MessageID]; !classified {
			ids = append(ids, e.MessageID)
		}
	}
	return ids, nil
}

// SetGroupByDomain toggles domain-level grouping.
func (d *DemoBackend) SetGroupByDomain(v bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.groupByDomain = v
}

// Close is a no-op for the demo backend.
func (d *DemoBackend) Close() error {
	return nil
}

// --- Search ---

func (d *DemoBackend) SearchEmails(folder, query string, bodySearch bool) ([]*models.EmailData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var out []*models.EmailData
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		bodyText := ""
		if bodySearch {
			if body, ok := d.demoBodyLocked(e.MessageID); ok {
				bodyText = body.TextPlain
			}
		}
		if searchquery.MatchTerms(query, e.Subject, e.Sender, bodyText) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (d *DemoBackend) SearchEmailsCrossFolder(query string) ([]*models.EmailData, error) {
	return d.SearchEmails("", query, false)
}

func (d *DemoBackend) SearchEmailsIMAP(folder, query string) ([]*models.EmailData, error) {
	return d.SearchEmails(folder, query, false)
}

func (d *DemoBackend) SearchEmailsSemantic(folder, query string, limit int, minScore float64) ([]*models.EmailData, error) {
	return d.SearchEmails(folder, query, false)
}

// --- Saved Searches ---

func (d *DemoBackend) GetSavedSearches() ([]*models.SavedSearch, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.savedSearches, nil
}

func (d *DemoBackend) SaveSearch(name, query, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.savedSearches = append(d.savedSearches, &models.SavedSearch{
		ID:        d.nextSearchID,
		Name:      name,
		Query:     query,
		Folder:    folder,
		CreatedAt: time.Now(),
	})
	d.nextSearchID++
	return nil
}

func (d *DemoBackend) DeleteSavedSearch(id int) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, ss := range d.savedSearches {
		if ss.ID == id {
			d.savedSearches = append(d.savedSearches[:i], d.savedSearches[i+1:]...)
			return nil
		}
	}
	return nil
}

// --- Read/Unread ---

func (d *DemoBackend) MarkRead(messageID, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.emails {
		if e.MessageID == messageID {
			e.IsRead = true
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) MarkUnread(messageID, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.emails {
		if e.MessageID == messageID {
			e.IsRead = false
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) MarkStarred(messageID, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.emails {
		if e.MessageID == messageID {
			e.IsStarred = true
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) UnmarkStarred(messageID, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.emails {
		if e.MessageID == messageID {
			e.IsStarred = false
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) GetEmailsByThread(folder, subject string) ([]*models.EmailData, error) {
	return nil, nil
}

func (d *DemoBackend) SendEmail(to, subject, body, from string) error {
	return nil
}

func (d *DemoBackend) UpdateUnsubscribeHeaders(messageID, listUnsub, listUnsubPost string) error {
	return nil
}

// --- Body text caching ---

func (d *DemoBackend) CacheBodyText(messageID, bodyText string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.bodyCache[messageID] = bodyText
	return nil
}

// --- Embeddings ---

func (d *DemoBackend) StoreEmbedding(messageID string, embedding []float32, hash string) error {
	return nil
}

func (d *DemoBackend) GetUnembeddedIDs(folder string) ([]string, error) {
	return nil, nil
}

func (d *DemoBackend) GetUnembeddedIDsWithBody(folder string) ([]string, error) {
	return nil, nil
}

func (d *DemoBackend) GetUncachedBodyIDs(folder string, limit int) ([]string, error) {
	return nil, nil
}

func (d *DemoBackend) GetEmbeddingProgress(folder string) (done, total int, err error) {
	return 0, 0, nil
}

func (d *DemoBackend) StoreEmbeddingChunks(messageID string, chunks []models.EmbeddingChunk) error {
	return nil
}

func (d *DemoBackend) SearchSemanticChunked(folder string, queryVec []float32, limit int, minScore float64) ([]*models.SemanticSearchResult, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	var candidates []*models.EmailData
	for _, e := range d.emails {
		if d.deletedIDs[e.MessageID] {
			continue
		}
		if !d.demoEmailInFolder(e, folder) {
			continue
		}
		candidates = append(candidates, e)
	}
	return demo.SemanticResults(candidates, queryVec, limit, minScore), nil
}

func (d *DemoBackend) GetBodyText(messageID string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if body := d.bodyCache[messageID]; body != "" {
		return body, nil
	}
	if body, ok := d.demoBodyLocked(messageID); ok {
		return body.TextPlain, nil
	}
	return "", nil
}

func (d *DemoBackend) FetchAndCacheBody(messageID string) (*models.EmailBody, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, e := range d.emails {
		if e.MessageID == messageID {
			if body, ok := d.demoBodyLocked(messageID); ok {
				d.bodyCache[messageID] = body.TextPlain
				return body, nil
			}
		}
	}
	return nil, nil
}

// --- Background sync ---

func (d *DemoBackend) NewEmailsCh() <-chan models.NewEmailsNotification {
	return d.newEmailsCh
}

func (d *DemoBackend) StartIDLE(folder string) error            { return nil }
func (d *DemoBackend) StopIDLE()                                {}
func (d *DemoBackend) StartPolling(folder string, interval int) {}
func (d *DemoBackend) StopPolling()                             {}

func (d *DemoBackend) ValidIDsCh() <-chan map[string]bool {
	return d.validIDsCh
}

// --- Rules ---

func (d *DemoBackend) SaveRule(r *models.Rule) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if r.ID == 0 {
		r.ID = d.nextRuleID
		d.nextRuleID++
		r.CreatedAt = time.Now()
		d.rules = append(d.rules, r)
	} else {
		for i, existing := range d.rules {
			if existing.ID == r.ID {
				d.rules[i] = r
				return nil
			}
		}
		d.rules = append(d.rules, r)
	}
	return nil
}

func (d *DemoBackend) GetAllRules() ([]*models.Rule, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return append([]*models.Rule(nil), d.rules...), nil
}

func (d *DemoBackend) GetEnabledRules() ([]*models.Rule, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []*models.Rule
	for _, r := range d.rules {
		if r.Enabled {
			out = append(out, r)
		}
	}
	return out, nil
}

func (d *DemoBackend) PreviewRulesDryRun(req models.RuleDryRunRequest) (*models.RuleDryRunReport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rules := d.rules
	if req.Rule != nil {
		rules = []*models.Rule{req.Rule}
		req.IncludeDisabled = true
	} else if req.RuleID != 0 {
		req.IncludeDisabled = true
	}

	emails := make([]*models.EmailData, 0, len(d.emails))
	for _, email := range d.emails {
		if email == nil || d.deletedIDs[email.MessageID] {
			continue
		}
		emailCopy := *email
		emails = append(emails, &emailCopy)
	}
	classifications := make(map[string]string, len(d.classifications))
	for id, category := range d.classifications {
		classifications[id] = category
	}
	return rulesengine.PlanDryRun(req, rules, emails, classifications)
}

func (d *DemoBackend) DeleteRule(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, r := range d.rules {
		if r.ID == id {
			d.rules = append(d.rules[:i], d.rules[i+1:]...)
			return nil
		}
	}
	return nil
}

// --- Custom Prompts ---

func (d *DemoBackend) GetAllCustomPrompts() ([]*models.CustomPrompt, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.prompts, nil
}

func (d *DemoBackend) SaveCustomPrompt(p *models.CustomPrompt) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if p.ID == 0 {
		p.ID = d.nextPromptID
		d.nextPromptID++
		p.CreatedAt = time.Now()
		d.prompts = append(d.prompts, p)
	} else {
		for i, existing := range d.prompts {
			if existing.ID == p.ID {
				d.prompts[i] = p
				return nil
			}
		}
		d.prompts = append(d.prompts, p)
	}
	return nil
}

func (d *DemoBackend) GetCustomPrompt(id int64) (*models.CustomPrompt, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.prompts {
		if p.ID == id {
			return p, nil
		}
	}
	return nil, nil
}

func (d *DemoBackend) AppendActionLog(entry *models.RuleActionLogEntry) error {
	return nil
}

func (d *DemoBackend) TouchRuleLastTriggered(ruleID int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	now := time.Now()
	for _, r := range d.rules {
		if r.ID == ruleID {
			r.LastTriggered = &now
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) SaveCustomCategory(messageID string, promptID int64, result string) error {
	return nil
}

// --- Contacts (stubs for DemoBackend) ---

func (d *DemoBackend) GetContactsToEnrich(minCount, limit int) ([]models.ContactData, error) {
	return nil, nil
}

func (d *DemoBackend) GetRecentSubjectsByContact(email string, limit int) ([]string, error) {
	return demo.RecentSubjectsByContact(email, limit), nil
}

func (d *DemoBackend) UpdateContactEnrichment(email, company string, topics []string) error {
	return nil
}

func (d *DemoBackend) UpdateContactEmbedding(email string, embedding []float32) error {
	return nil
}

func (d *DemoBackend) SearchContactsSemantic(queryVec []float32, limit int, minScore float64) ([]*models.ContactSearchResult, error) {
	return demo.ContactSemanticResults(queryVec, limit, minScore), nil
}

func (d *DemoBackend) ListContacts(limit int, sortBy string) ([]models.ContactData, error) {
	contacts := seedDemoContacts()
	if limit > 0 && len(contacts) > limit {
		contacts = contacts[:limit]
	}
	return contacts, nil
}

func (d *DemoBackend) SearchContacts(query string) ([]models.ContactData, error) {
	q := strings.ToLower(query)
	all := seedDemoContacts()
	var out []models.ContactData
	for _, c := range all {
		if strings.Contains(strings.ToLower(c.DisplayName), q) ||
			strings.Contains(strings.ToLower(c.Email), q) ||
			strings.Contains(strings.ToLower(c.Company), q) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (d *DemoBackend) UpsertContacts(addrs []models.ContactAddr, direction string) error {
	return nil
}

// --- Herald Memories ---

func (d *DemoBackend) SearchMemories(ctx context.Context, query memory.Query) ([]memory.Memory, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	memories := d.seedDemoMemories()
	out := make([]memory.Memory, 0, len(memories))
	for _, mem := range memories {
		if memory.MemoryMatches(mem, query) {
			out = append(out, mem)
		}
	}
	memory.SortMemoriesNewestFirst(out)
	if query.Limit > 0 && len(out) > query.Limit {
		out = out[:query.Limit]
	}
	return out, nil
}

func (d *DemoBackend) ExploreMemories(ctx context.Context, query memory.ExploreQuery) (memory.ExploreResult, error) {
	if err := ctx.Err(); err != nil {
		return memory.ExploreResult{}, err
	}
	if query.Now.IsZero() {
		query.Now = time.Now()
	}
	query.Settings = memory.DefaultSettings()
	return memory.BuildExploreResult(d.seedDemoMemories(), query), nil
}

func (d *DemoBackend) BuildReplyMemoryContext(ctx context.Context, query memory.ReplyPrepQuery) (memory.ReplyPrep, error) {
	if err := ctx.Err(); err != nil {
		return memory.ReplyPrep{}, err
	}
	matches, err := d.SearchMemories(ctx, memory.Query{
		People:               memory.CompactStrings([]string{query.Recipient}),
		Domain:               demoMemoryDomain(query.Recipient),
		Topic:                query.Subject,
		MinConfidence:        0.35,
		Limit:                12,
		IncludeLowConfidence: true,
	})
	if err != nil {
		return memory.ReplyPrep{}, err
	}
	if strings.TrimSpace(query.Subject) != "" {
		byTopic, err := d.SearchMemories(ctx, memory.Query{
			Topic:                query.Subject,
			MinConfidence:        0.35,
			Limit:                12,
			IncludeLowConfidence: true,
		})
		if err != nil {
			return memory.ReplyPrep{}, err
		}
		matches = mergeDemoMemoryMatches(matches, byTopic, 12)
	}
	return memory.BuildReplyPrepFromMemories(query, matches, memory.DefaultSettings()), nil
}

func mergeDemoMemoryMatches(primary, secondary []memory.Memory, limit int) []memory.Memory {
	if limit <= 0 {
		limit = 12
	}
	seen := make(map[string]bool, len(primary)+len(secondary))
	out := make([]memory.Memory, 0, len(primary)+len(secondary))
	for _, mem := range append(primary, secondary...) {
		if mem.ID == "" || seen[mem.ID] {
			continue
		}
		seen[mem.ID] = true
		out = append(out, mem)
	}
	memory.SortMemoriesNewestFirst(out)
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Memory activity is relative to today, but the cited message has a
// fixed date and belongs to the mailbox that supplied this memory.
func (d *DemoBackend) demoAssessmentEvidence() memory.Evidence {
	evidence := memory.Evidence{
		SourceType: memory.SourceEmail,
		MessageID:  "demo-example-thread-with-cobalt-works@demo.local",
		Folder:     "INBOX",
		Snippet:    "For next steps, we'd like to invite you to complete our technical assessment. Rae will reach out separately with a scheduling link and more details on what to expect.",
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, email := range d.emails {
		if email.MessageID == evidence.MessageID {
			ref := email.MessageRef()
			evidence.SourceID = string(ref.SourceID)
			evidence.AccountID = string(ref.AccountID)
			evidence.LocalID = ref.LocalID
			evidence.Folder = ref.Folder
			evidence.Date = email.Date
			break
		}
	}
	return evidence
}

func (d *DemoBackend) seedDemoMemories() []memory.Memory {
	now := time.Now().Add(-2 * time.Hour)
	return []memory.Memory{
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-sergey-open-question",
			Kind:           memory.KindOpenQuestion,
			Claim:          "Sergey asked whether the take-home follow-up is still on track.",
			Summary:        "Sergey asked whether the take-home follow-up is still on track.",
			Topic:          "Senior engineer interview",
			People:         []string{"sergey@example.com", "Sergey"},
			Company:        "Example",
			Domain:         "example.com",
			Status:         memory.StatusWaiting,
			Confidence:     0.92,
			LastActivityAt: now,
			ObsidianTarget: "Job search/active/Example/Memory.md",
			Tags:           []string{"#herald/memory"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceEmail,
				MessageID:  "demo-sergey-followup",
				Folder:     "INBOX",
				Date:       now,
				Snippet:    "Are we still on track for the take-home follow-up?",
			}},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-sergey-last-reply",
			Kind:           memory.KindLastUserReply,
			Claim:          "You last told Sergey you would send availability by Friday.",
			Summary:        "You last told Sergey you would send availability by Friday.",
			Topic:          "Senior engineer interview",
			People:         []string{"sergey@example.com", "Sergey"},
			Company:        "Example",
			Domain:         "example.com",
			Status:         memory.StatusWaiting,
			Confidence:     0.89,
			LastActivityAt: now.Add(-24 * time.Hour),
			ObsidianTarget: "Job search/active/Example/Memory.md",
			Tags:           []string{"#herald/memory"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceSentEmail,
				MessageID:  "demo-sergey-sent-availability",
				Folder:     "Sent",
				Date:       now.Add(-24 * time.Hour),
				Snippet:    "I will send my availability by Friday.",
			}},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-cobalt-open-loop",
			Kind:           memory.KindOpenQuestion,
			Claim:          "Mina invited Rowan to complete a technical assessment. Rae will send the scheduling link and details separately.",
			Summary:        "Rowan is waiting for Rae's assessment scheduling link.",
			Topic:          "Senior engineer interview",
			People:         []string{"Rowan Finch (candidate)", "Rae Stone <rae@cobalt-works.example>", "Mina Park <mina@cobalt-works.example>", "mina@cobalt-works.example"},
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusWaiting,
			Confidence:     0.93,
			LastActivityAt: now.Add(30 * time.Minute),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Tags:           []string{"#herald/memory"},
			Evidence: []memory.Evidence{
				d.demoAssessmentEvidence(),
				{
					SourceType: memory.SourceSentEmail,
					MessageID:  "demo-cobalt-interview-availability-sent",
					Folder:     "Sent",
					Date:       now.Add(23 * time.Minute),
					Snippet:    "I'll watch for the assessment link from Rae.",
				},
				{
					SourceType: memory.SourceAttachment,
					ID:         "Rowan_Finch_Resume.pdf",
					Folder:     "INBOX",
					Date:       now.Add(20 * time.Minute),
					Snippet:    "Candidate resume attached with Go, Postgres, Kafka, and AWS experience.",
				},
				{
					SourceType: memory.SourceObsidian,
					Path:       "Job search/active/Cobalt Works/Memory.md",
					Date:       now.Add(15 * time.Minute),
					Snippet:    "Track the Cobalt Works assessment and follow up if the link does not arrive.",
				},
			},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-cobalt-low-confidence-review",
			Kind:           memory.KindRelationshipContext,
			Claim:          "Cobalt Works may be pausing the platform role until budget review clears.",
			Summary:        "Possible hiring pause needs review before it influences replies.",
			Topic:          "Cobalt Works hiring signal",
			People:         []string{"Mina Park", "mina@cobalt-works.example"},
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusActive,
			Confidence:     0.41,
			LastActivityAt: now.Add(-5 * time.Hour),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Tags:           []string{"#herald/memory", "#review"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceResearch,
				URL:        "https://research.local/cobalt-works-hiring",
				Date:       now.Add(-5 * time.Hour),
				Snippet:    "Unconfirmed budget review note mentioned a platform-role pause.",
			}},
			Details: memory.MemoryDetails{ReviewReason: "low-confidence external signal"},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-cobalt-stale-followup",
			Kind:           memory.KindCommitment,
			Claim:          "You planned to send Cobalt Works a system design follow-up.",
			Summary:        "The follow-up is older than the configured freshness window.",
			Topic:          "Cobalt Works follow-up",
			People:         []string{"Mina Park", "mina@cobalt-works.example"},
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusStale,
			Freshness:      memory.FreshnessStale,
			Confidence:     0.86,
			LastActivityAt: now.Add(-42 * 24 * time.Hour),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Tags:           []string{"#herald/memory", "#stale"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceSentEmail,
				MessageID:  "demo-cobalt-system-design-followup",
				Folder:     "Sent",
				Date:       now.Add(-42 * 24 * time.Hour),
				Snippet:    "I will send a concise system design follow-up next week.",
			}},
		}, now),
		memory.PrepareMemoryForAppend(memory.Memory{
			ID:             "demo-memory-cobalt-conflict",
			Kind:           memory.KindTrackStatus,
			Claim:          "Cobalt Works interview loop is both marked waiting and canceled by conflicting sources.",
			Summary:        "Mail and note evidence disagree about whether the loop is still active.",
			Topic:          "Cobalt Works interview state",
			People:         []string{"Mina Park", "mina@cobalt-works.example"},
			Company:        "Cobalt Works",
			Domain:         "cobalt-works.example",
			Status:         memory.StatusConflict,
			Confidence:     0.91,
			LastActivityAt: now.Add(-18 * time.Hour),
			ObsidianTarget: "Job search/active/Cobalt Works/Memory.md",
			Tags:           []string{"#herald/memory", "#conflict"},
			Evidence: []memory.Evidence{{
				SourceType: memory.SourceEmail,
				MessageID:  "demo-cobalt-active-loop",
				Folder:     "INBOX",
				Date:       now.Add(-18 * time.Hour),
				Snippet:    "Looking forward to the next loop conversation.",
			}, {
				SourceType: memory.SourceObsidian,
				Path:       "Job search/active/Cobalt Works/Memory.md",
				Date:       now.Add(-16 * time.Hour),
				Snippet:    "Marked canceled after budget review.",
			}},
			Details: memory.MemoryDetails{ReviewReason: "email and Obsidian state disagree"},
		}, now),
	}
}

func demoMemoryDomain(recipient string) string {
	if at := strings.LastIndex(recipient, "@"); at >= 0 {
		return strings.Trim(strings.ToLower(recipient[at+1:]), " >")
	}
	return ""
}

// --- Cleanup rules ---

func (d *DemoBackend) GetAllCleanupRules() ([]*models.CleanupRule, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := make([]*models.CleanupRule, len(d.cleanupRules))
	copy(out, d.cleanupRules)
	return out, nil
}

func (d *DemoBackend) SaveCleanupRule(rule *models.CleanupRule) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if rule.ID == 0 {
		rule.ID = d.nextCleanupRuleID
		d.nextCleanupRuleID++
		if rule.CreatedAt.IsZero() {
			rule.CreatedAt = time.Now()
		}
		d.cleanupRules = append(d.cleanupRules, rule)
		return nil
	}
	for i, existing := range d.cleanupRules {
		if existing.ID == rule.ID {
			d.cleanupRules[i] = rule
			return nil
		}
	}
	d.cleanupRules = append(d.cleanupRules, rule)
	return nil
}

func (d *DemoBackend) DeleteCleanupRule(id int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, rule := range d.cleanupRules {
		if rule.ID == id {
			d.cleanupRules = append(d.cleanupRules[:i], d.cleanupRules[i+1:]...)
			return nil
		}
	}
	return nil
}

func (d *DemoBackend) PreviewCleanupRulesDryRun(req models.RuleDryRunRequest) (*models.RuleDryRunReport, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	rules := d.cleanupRules
	if req.CleanupRule != nil {
		rules = []*models.CleanupRule{req.CleanupRule}
		req.IncludeDisabled = true
	} else if req.RuleID != 0 {
		req.IncludeDisabled = true
	}

	report := &models.RuleDryRunReport{
		Kind:        models.RuleDryRunKindCleanup,
		Scope:       backendDryRunScope(req, "cleanup rules"),
		Folder:      req.Folder,
		DryRun:      true,
		GeneratedAt: time.Now(),
	}
	matches := make(map[string]bool)
	cutoff := time.Now()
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
		olderThan := cutoff.AddDate(0, 0, -rule.OlderThanDays)
		for _, email := range d.emails {
			if email == nil || d.deletedIDs[email.MessageID] {
				continue
			}
			if req.Folder != "" && !req.AllFolders && email.Folder != req.Folder {
				continue
			}
			if !email.Date.Before(olderThan) || !demoCleanupRuleMatches(rule, email) {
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
				Domain:    extractDemoEmailDomain(email.Sender),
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

func (d *DemoBackend) GetContactEmails(contactEmail string, limit int) ([]*models.EmailData, error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	q := strings.ToLower(contactEmail)
	var out []*models.EmailData
	for _, e := range d.emails {
		if strings.Contains(strings.ToLower(e.Sender), q) {
			out = append(out, e)
			if limit > 0 && len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// --- Unsubscribed senders ---

func (d *DemoBackend) RecordUnsubscribe(sender, method, url string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.unsubscribedSenders[sender] = true
	return nil
}

func (d *DemoBackend) IsUnsubscribedSender(sender string) (bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.unsubscribedSenders[sender], nil
}

// --- Reply / Forward / Attachments ---

func (d *DemoBackend) ReplyToEmail(_, _ string) error    { return nil }
func (d *DemoBackend) ForwardEmail(_, _, _ string) error { return nil }
func (d *DemoBackend) ReplyToEmailWithOptions(_ string, _ models.ReplyEmailOptions) error {
	return nil
}
func (d *DemoBackend) ForwardEmailWithOptions(_ string, _ models.ForwardEmailOptions) error {
	return nil
}

func (d *DemoBackend) ListAttachments(messageID string) ([]models.Attachment, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if body, ok := d.demoBodyLocked(messageID); ok {
		return body.Attachments, nil
	}
	return nil, nil
}

func (d *DemoBackend) GetAttachment(messageID, partPath string) (*models.Attachment, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if body, ok := d.demoBodyLocked(messageID); ok {
		for _, attachment := range body.Attachments {
			if attachment.PartPath == partPath || attachment.Filename == partPath {
				att := attachment
				return &att, nil
			}
		}
	}
	return nil, nil
}

// --- Drafts ---

func (d *DemoBackend) SaveDraft(to, cc, bcc, subject, body string) (uint32, string, error) {
	return d.storeDraft(&models.EmailBody{From: d.draftAccount.Address, To: to, CC: cc, BCC: bcc, Subject: subject, TextPlain: body}, len(body))
}

func (d *DemoBackend) SaveRawDraft(raw []byte) (uint32, string, error) {
	body, err := imap.ParseMIMEBody(raw)
	if err != nil {
		return 0, "", err
	}
	return d.storeDraft(body, len(raw))
}

// Use the same rows as the folder, reader and search. Session drafts never
// mutate demo fixtures or write MIME, attachments or metadata to disk.
func (d *DemoBackend) storeDraft(body *models.EmailBody, size int) (uint32, string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.nextDraftUID++
	body.MessageID = fmt.Sprintf("demo-session-draft-%s-%d@demo.local", d.draftAccount.SourceID, d.nextDraftUID)
	email := &models.EmailData{
		SourceID: d.draftAccount.SourceID, AccountID: d.draftAccount.AccountID,
		MessageID: body.MessageID, UID: d.nextDraftUID, Folder: "Drafts",
		Sender: body.From, Subject: body.Subject, Date: time.Now(), Size: size,
		IsDraft: true, IsRead: true, HasAttachments: len(body.Attachments) > 0,
		InReplyTo: body.InReplyTo, References: body.References,
	}
	email.LocalID = email.MessageRef().LocalID
	d.draftBodies[email.MessageID] = body
	d.emails = append(d.emails, email)
	return email.UID, email.Folder, nil
}

func (d *DemoBackend) ListDrafts() ([]*models.Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	var out []*models.Draft
	for _, email := range d.emails {
		body := d.draftBodies[email.MessageID]
		if body == nil || d.deletedIDs[email.MessageID] || email.Folder != "Drafts" {
			continue
		}
		out = append(out, &models.Draft{
			UID: email.UID, Folder: email.Folder, Date: email.Date,
			To: body.To, CC: body.CC, BCC: body.BCC,
			Subject: body.Subject, Body: firstNonEmpty(body.TextPlain, body.TextHTML), From: body.From, BodyLoaded: true, HasComplexContent: DraftHasComplexContent(body),
		})
	}
	return out, nil
}

func (d *DemoBackend) DeleteDraft(uid uint32, folder string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	for i, email := range d.emails {
		if email != nil && email.IsDraft && email.UID == uid && (folder == "" || email.Folder == folder) {
			if d.draftBodies[email.MessageID] != nil {
				delete(d.draftBodies, email.MessageID)
				delete(d.bodyCache, email.MessageID)
				d.emails = append(d.emails[:i], d.emails[i+1:]...)
			} else {
				d.deletedIDs[email.MessageID] = true
			}
			break
		}
	}
	return nil
}

func (d *DemoBackend) SendDraft(uid uint32, folder string) error {
	return d.DeleteDraft(uid, folder)
}

// --- Bulk operations ---

func (d *DemoBackend) DeleteThread(folder, subject string) error           { return nil }
func (d *DemoBackend) BulkDelete(messageIDs []string) error                { return nil }
func (d *DemoBackend) ArchiveThread(folder, subject string) error          { return nil }
func (d *DemoBackend) BulkMove(messageIDs []string, toFolder string) error { return nil }
func (d *DemoBackend) UnsubscribeSender(messageID string) error            { return nil }
func (d *DemoBackend) SoftUnsubscribeSender(sender, toFolder string) error { return nil }

// --- Folder management ---

func (d *DemoBackend) CreateFolder(_ string) error                            { return nil }
func (d *DemoBackend) RenameFolder(_, _ string) error                         { return nil }
func (d *DemoBackend) DeleteFolder(_ string) error                            { return nil }
func (d *DemoBackend) SyncAllFolders() (int, error)                           { return 0, nil }
func (d *DemoBackend) GetSyncStatus() (map[string]models.FolderStatus, error) { return nil, nil }

// extractDemoEmailDomain extracts the domain part from a sender string like "Name <addr@domain.com>".
func extractDemoEmailDomain(sender string) string {
	addr := sender
	if lt := strings.LastIndex(sender, "<"); lt >= 0 {
		addr = sender[lt+1:]
		if gt := strings.Index(addr, ">"); gt >= 0 {
			addr = addr[:gt]
		}
	}
	if at := strings.LastIndex(addr, "@"); at >= 0 {
		return addr[at+1:]
	}
	return addr
}

func demoCleanupRuleMatches(rule *models.CleanupRule, email *models.EmailData) bool {
	switch rule.MatchType {
	case "sender":
		return strings.EqualFold(email.Sender, rule.MatchValue) ||
			strings.EqualFold(extractDemoEmailAddress(email.Sender), extractDemoEmailAddress(rule.MatchValue))
	case "domain":
		return strings.EqualFold(extractDemoEmailDomain(email.Sender), rule.MatchValue)
	default:
		return false
	}
}

func extractDemoEmailAddress(sender string) string {
	sender = strings.TrimSpace(sender)
	if lt := strings.LastIndex(sender, "<"); lt >= 0 {
		if gt := strings.Index(sender[lt:], ">"); gt >= 0 {
			return strings.ToLower(strings.TrimSpace(sender[lt+1 : lt+gt]))
		}
	}
	return strings.ToLower(sender)
}
