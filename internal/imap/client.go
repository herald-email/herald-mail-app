package imap

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net"
	"net/mail"
	"strings"
	"sync"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap-idle"
	"github.com/emersion/go-imap/client"
	"github.com/herald-email/herald-mail-app/internal/bridgetls"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/oauth"
)

// ErrIDLENotSupported is returned by StartIDLE when the server lacks IDLE capability.
var ErrIDLENotSupported = errors.New("imap: server does not support IDLE")

// ErrMessageNotFound means a successful UID fetch returned no message.
var ErrMessageNotFound = errors.New("imap: message not found")

const fetchGmailLabels imap.FetchItem = "X-GM-LABELS"

func isDraftFolderName(folder string) bool {
	name := strings.ToLower(strings.TrimSpace(folder))
	if name == "" {
		return false
	}
	for _, candidate := range draftFolderCandidates {
		if name == strings.ToLower(candidate) {
			return true
		}
	}
	return strings.HasSuffix(name, "/drafts") || strings.HasSuffix(name, ".drafts")
}

func isDraftMarker(value string) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	return value == "\\draft" || value == "draft" || value == "[gmail]/drafts"
}

func messageFlagStateFromIMAP(uid uint32, flags []string, folder string, labels ...string) cache.EmailFlagState {
	state := cache.EmailFlagState{
		UID:     uid,
		IsDraft: isDraftFolderName(folder),
	}
	for _, flag := range flags {
		switch strings.ToLower(flag) {
		case strings.ToLower(imap.SeenFlag):
			state.IsRead = true
		case strings.ToLower(imap.FlaggedFlag):
			state.IsStarred = true
		case "\\draft":
			state.IsDraft = true
		}
	}
	for _, label := range labels {
		if isDraftMarker(label) {
			state.IsDraft = true
		}
	}
	return state
}

func emailDataFromIMAPMessage(msg *imap.Message, folder string, uidValidity uint32) (*models.EmailData, bool) {
	if msg == nil || msg.Envelope == nil {
		return nil, false
	}
	sender := ""
	if len(msg.Envelope.From) > 0 && msg.Envelope.From[0] != nil {
		addr := msg.Envelope.From[0]
		if addr.MailboxName != "" && addr.HostName != "" {
			sender = addr.MailboxName + "@" + addr.HostName
		}
	}
	messageID := msg.Envelope.MessageId
	if messageID == "" && msg.Uid > 0 {
		messageID = fmt.Sprintf("uid-%d", msg.Uid)
	}
	hasAttach := false
	if msg.BodyStructure != nil {
		hasAttach = checkBodyStructureForAttachments(msg.BodyStructure)
	}
	flagState := messageFlagStateFromIMAP(msg.Uid, msg.Flags, folder, gmailLabelsFromMessage(msg)...)
	return &models.EmailData{
		MessageID:      messageID,
		UID:            msg.Uid,
		UIDValidity:    uidValidity,
		Sender:         sender,
		Subject:        msg.Envelope.Subject,
		InReplyTo:      msg.Envelope.InReplyTo,
		Date:           msg.Envelope.Date,
		Size:           int(msg.Size),
		HasAttachments: hasAttach,
		IsRead:         flagState.IsRead,
		IsStarred:      flagState.IsStarred,
		IsDraft:        flagState.IsDraft,
		Folder:         folder,
	}, true
}

func gmailLabelsFromMessage(msg *imap.Message) []string {
	if msg == nil || msg.Items == nil {
		return nil
	}
	return appendGmailLabels(nil, msg.Items[fetchGmailLabels])
}

func appendGmailLabels(labels []string, value interface{}) []string {
	switch v := value.(type) {
	case nil:
		return labels
	case []interface{}:
		for _, item := range v {
			labels = appendGmailLabels(labels, item)
		}
	case []string:
		labels = append(labels, v...)
	case string:
		labels = append(labels, v)
	case imap.RawString:
		labels = append(labels, string(v))
	case []byte:
		labels = append(labels, string(v))
	}
	return labels
}

// xoauth2Client implements the XOAUTH2 SASL mechanism required by Gmail's IMAP server.
// XOAUTH2 is distinct from OAUTHBEARER (RFC 7628); Gmail only supports XOAUTH2.
// Format: "user=<username>\x01auth=Bearer <access_token>\x01\x01"
type xoauth2Client struct {
	username string
	token    string
}

func (c *xoauth2Client) Start() (string, []byte, error) {
	ir := []byte("user=" + c.username + "\x01auth=Bearer " + c.token + "\x01\x01")
	return "XOAUTH2", ir, nil
}

func (c *xoauth2Client) Next(_ []byte) ([]byte, error) {
	// XOAUTH2 is a single-step mechanism. If the server sends a challenge it
	// means authentication failed; respond with an empty string to get the error.
	return []byte{}, nil
}

var discardLogger = log.New(io.Discard, "", 0)

const fetchCacheBatchSize = 50

// Client wraps the IMAP client with business logic.
// mu serializes all operations that use the underlying IMAP connection;
// the go-imap client is not safe for concurrent use.
type Client struct {
	cfg           *config.Config
	configPath    string // path to write refreshed OAuth tokens back to disk
	client        *client.Client
	cache         *cache.Cache
	sourceID      models.SourceID
	accountID     models.AccountID
	groupByDomain bool
	progressCh    chan models.ProgressInfo
	mu            sync.Mutex
	trashFolder   string

	// IDLE support
	idleStop chan struct{}
	idleMu   sync.Mutex
}

// New creates a new IMAP client. configPath is used to persist refreshed OAuth tokens;
// pass an empty string if OAuth is not in use.
func New(cfg *config.Config, configPath string, cache *cache.Cache, progressCh chan models.ProgressInfo) *Client {
	return &Client{
		cfg:        cfg,
		configPath: configPath,
		cache:      cache.ForMailSync(models.DefaultMailSourceID, models.DefaultAccountID),
		progressCh: progressCh,
	}
}

// SetSourceScope assigns the source identity used for emails fetched through
// this IMAP connection. Legacy single-account clients leave this unset and use
// the default mail scope.
func (c *Client) SetSourceScope(sourceID models.SourceID, accountID models.AccountID) {
	c.sourceID = models.NormalizeSourceID(sourceID, models.DefaultMailSourceID)
	c.accountID = models.NormalizeAccountID(accountID)
	c.cache = c.cache.ForMailSync(c.sourceID, c.accountID)
}

func (c *Client) sourceScope() (models.SourceID, models.AccountID) {
	if c == nil {
		return models.DefaultMailSourceID, models.DefaultAccountID
	}
	return models.NormalizeSourceID(c.sourceID, models.DefaultMailSourceID), models.NormalizeAccountID(c.accountID)
}

func (c *Client) applySourceScope(email *models.EmailData) *models.EmailData {
	if email == nil {
		return nil
	}
	sourceID, accountID := c.sourceScope()
	if email.SourceID != sourceID || email.AccountID != accountID {
		email.LocalID = ""
	}
	email.SourceID = sourceID
	email.AccountID = accountID
	ref := email.MessageRef()
	email.SourceID = ref.SourceID
	email.AccountID = ref.AccountID
	email.LocalID = ref.LocalID
	email.UIDValidity = ref.UIDValidity
	return email
}

func (c *Client) newEmailsNotification(folder string, emails []*models.EmailData) models.NewEmailsNotification {
	sourceID, accountID := c.sourceScope()
	for _, email := range emails {
		c.applySourceScope(email)
	}
	return models.NewEmailsNotification{
		SourceID:     sourceID,
		AccountID:    accountID,
		CollectionID: folder,
		Emails:       emails,
		Folder:       folder,
	}
}

// Local servers negotiate STARTTLS. Remote providers use implicit TLS.
func (c *Client) isLocalServer() bool {
	h := c.cfg.Server.Host
	return strings.EqualFold(h, "localhost") || net.ParseIP(h).IsLoopback()
}

func (c *Client) supportsGmailLabels() bool {
	if c == nil || c.cfg == nil {
		return false
	}
	vendor := strings.ToLower(strings.TrimSpace(c.cfg.Vendor))
	host := strings.ToLower(strings.TrimSpace(c.cfg.Server.Host))
	return vendor == "gmail" || strings.Contains(host, "gmail.com")
}

func (c *Client) fetchItemsWithGmailLabels(items []imap.FetchItem) []imap.FetchItem {
	if !c.supportsGmailLabels() {
		return items
	}
	for _, item := range items {
		if item == fetchGmailLabels {
			return items
		}
	}
	out := make([]imap.FetchItem, 0, len(items)+1)
	out = append(out, items...)
	out = append(out, fetchGmailLabels)
	return out
}

// Connect establishes connection to IMAP server. It is a no-op if already connected.
func (c *Client) Connect() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.connectLocked()
}

// connectLocked establishes an authenticated connection with c.mu held.
func (c *Client) connectLocked() error {
	if c.client != nil {
		logger.Debug("Connect: reusing existing IMAP connection")
		return nil // reuse existing connection
	}
	connected := false
	defer func() {
		if !connected && c.client != nil {
			_ = c.client.Terminate()
			c.client = nil
		}
	}()

	addr := net.JoinHostPort(c.cfg.Server.Host, fmt.Sprint(c.cfg.Server.Port))
	logger.Debug("Connect: dialing IMAP addr=%s localServer=%v vendor=%s", addr, c.isLocalServer(), c.cfg.Vendor)

	tlsCfg, err := bridgetls.Config(c.cfg.Vendor, c.cfg.Server.Host, c.cfg.BridgeCertificate)
	if err != nil {
		return err
	}
	if c.isLocalServer() {
		c.client, err = client.Dial(addr)
		if err != nil {
			return fmt.Errorf("failed to connect to IMAP server: %w", err)
		}
		c.client.ErrorLog = discardLogger
		if err := c.client.StartTLS(tlsCfg); err != nil {
			return fmt.Errorf("failed to start TLS: %w", bridgetls.WrapError(c.cfg.Vendor, c.cfg.Server.Host, c.cfg.BridgeCertificate, err))
		}
	} else {
		// External provider (Gmail, Fastmail, Outlook…): implicit TLS on port 993
		// with proper certificate verification.
		c.client, err = client.DialTLS(addr, tlsCfg)
		if err != nil {
			return fmt.Errorf("failed to connect to IMAP server: %w", err)
		}
		c.client.ErrorLog = discardLogger
	}

	// Authenticate
	if c.cfg.IsGmailOAuth() {
		logger.Debug("Attempting Gmail XOAUTH2 authentication for: %s", c.cfg.Gmail.Email)
		accessToken, err := oauth.RefreshIfNeeded(context.Background(), c.cfg)
		if err != nil {
			return fmt.Errorf("failed to refresh OAuth token: %w", err)
		}
		// Persist any refreshed tokens so the next launch doesn't need a new refresh.
		if c.configPath != "" {
			if saveErr := c.cfg.Save(c.configPath); saveErr != nil {
				logger.Warn("Failed to persist refreshed OAuth token: %v", saveErr)
			}
		}
		saslClient := &xoauth2Client{username: c.cfg.Gmail.Email, token: accessToken}
		if err := c.client.Authenticate(saslClient); err != nil {
			logger.Error("XOAUTH2 authentication failed: %v", err)
			return fmt.Errorf("IMAP XOAUTH2 authentication failed: %w", err)
		}
	} else {
		logger.Debug("Attempting to authenticate with username: %s", c.cfg.Credentials.Username)
		password, err := c.cfg.Credentials.ResolvePassword(context.Background())
		if err != nil {
			return fmt.Errorf("IMAP password: %w", err)
		}
		if err := c.client.Login(c.cfg.Credentials.Username, password); err != nil {
			if c.cfg.Credentials.PasswordCommand != nil {
				// A server may echo credentials in its error response.
				return errors.New("IMAP login failed with command-provided password")
			}
			logger.Error("Authentication failed: %v", err)
			return fmt.Errorf("IMAP login failed: %w", err)
		}
	}

	logger.Info("Successfully connected to IMAP server at %s", addr)
	connected = true
	return nil
}

// Close closes the IMAP connection
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		err := c.client.Logout()
		c.client = nil
		return err
	}
	return nil
}

// Reconnect tears down the current IMAP connection and establishes a new one.
// Must be called with c.mu held.
func (c *Client) Reconnect() error {
	logger.Info("Reconnecting to IMAP server…")
	if c.client != nil {
		_ = c.client.Logout() // best-effort close
		c.client = nil
	}
	return c.connectLocked()
}

// isConnectionError returns true if the error indicates the IMAP TCP connection
// is dead and a reconnect should be attempted.
func isConnectionError(err error) bool {
	if err == nil {
		return false
	}
	s := err.Error()
	// "Not logged in" (Dovecot BAD/NO) means the session lost auth state;
	// treat as a connection problem so callers reconnect and retry.
	if strings.Contains(strings.ToLower(s), "not logged in") {
		return true
	}
	return strings.Contains(s, "broken pipe") ||
		strings.Contains(s, "connection reset") ||
		strings.Contains(s, "connection closed") ||
		strings.Contains(s, "i/o timeout") ||
		strings.Contains(s, "use of closed network connection") ||
		strings.Contains(s, "EOF")
}

func retryAfterReconnect[T any](attempt func() (T, error), reconnect func() error) (T, error) {
	value, err := attempt()
	if err == nil || !isConnectionError(err) {
		return value, err
	}
	if reconnectErr := reconnect(); reconnectErr != nil {
		var zero T
		return zero, fmt.Errorf("reconnect after IMAP failure: %w (original error: %v)", reconnectErr, err)
	}
	return attempt()
}

func chunkUint32s(items []uint32, size int) [][]uint32 {
	if len(items) == 0 {
		return nil
	}
	if size <= 0 {
		size = len(items)
	}
	chunks := make([][]uint32, 0, (len(items)+size-1)/size)
	for start := 0; start < len(items); start += size {
		end := start + size
		if end > len(items) {
			end = len(items)
		}
		chunks = append(chunks, items[start:end])
	}
	return chunks
}

func uint32Range(start, end uint32) []uint32 {
	if start == 0 || end < start {
		return nil
	}
	out := make([]uint32, 0, int(end-start+1))
	for n := start; ; n++ {
		out = append(out, n)
		if n == end {
			break
		}
	}
	return out
}

func newestFirstSeqNumChunks(start, end uint32, size int) [][]uint32 {
	if start == 0 || end < start {
		return nil
	}
	// A width larger than any valid sequence range fits in a single batch.
	width := int64(size)
	if width <= 0 || width > math.MaxUint32 {
		return [][]uint32{uint32Range(start, end)}
	}
	chunkSize := uint32(width)
	chunks := make([][]uint32, 0, 1+(end-start)/chunkSize)
	for chunkEnd := end; ; {
		chunkStart := start
		if chunkEnd-start+1 > chunkSize {
			chunkStart = chunkEnd - chunkSize + 1
		}
		chunks = append(chunks, uint32Range(chunkStart, chunkEnd))
		if chunkStart == start {
			break
		}
		chunkEnd = chunkStart - 1
	}
	return chunks
}

func syncStrategyName(strategy syncStrategy) string {
	switch strategy {
	case syncStrategyNone:
		return "none"
	case syncStrategyIncremental:
		return "incremental"
	case syncStrategyFull:
		return "full"
	default:
		return fmt.Sprintf("unknown(%d)", strategy)
	}
}

// GetFolderStatus fetches MESSAGES and UNSEEN counts for a list of folders via IMAP STATUS
func (c *Client) GetFolderStatus(folders []string) (map[string]models.FolderStatus, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}
	logger.Debug("GetFolderStatus: requesting %d folders", len(folders))
	result := make(map[string]models.FolderStatus)
	items := []imap.StatusItem{imap.StatusMessages, imap.StatusUnseen}
	for _, folder := range folders {
		status, err := c.client.Status(folder, items)
		if err != nil {
			logger.Warn("Failed to get status for folder %s: %v", folder, err)
			continue
		}
		result[folder] = models.FolderStatus{
			Total:  int(status.Messages),
			Unseen: int(status.Unseen),
		}
		logger.Debug("GetFolderStatus: folder=%s total=%d unseen=%d", folder, status.Messages, status.Unseen)
	}
	return result, nil
}

// ListFolders returns all mailbox names from the server
func (c *Client) ListFolders() ([]string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}
	logger.Debug("ListFolders: requesting mailbox list")
	mailboxes := make(chan *imap.MailboxInfo, 20)
	done := make(chan error, 1)
	go func() {
		done <- c.client.List("", "*", mailboxes)
	}()
	var folders []string
	for m := range mailboxes {
		folders = append(folders, m.Name)
	}
	if err := <-done; err != nil {
		return nil, fmt.Errorf("failed to list folders: %w", err)
	}
	logger.Debug("ListFolders: received %d folders", len(folders))
	return folders, nil
}

// syncStrategy describes how ProcessEmailsIncremental should sync a folder.
type syncStrategy int

const (
	syncStrategyNone        syncStrategy = iota // UIDNEXT unchanged — no new mail
	syncStrategyIncremental                     // fetch only UIDs >= storedNext
	syncStrategyFull                            // UIDVALIDITY changed — clear cache + full fetch
)

// decideSyncStrategy computes which sync strategy to use given stored and server values.
// storedValidity==0 means no prior sync has been recorded (first run).
func decideSyncStrategy(storedValidity, storedNext, serverValidity, serverNext uint32) syncStrategy {
	if storedValidity == 0 || storedValidity != serverValidity {
		return syncStrategyFull
	}
	if storedNext == serverNext {
		return syncStrategyNone
	}
	return syncStrategyIncremental
}

func adjustSyncStrategyForCacheRecovery(strategy syncStrategy, storedValidity, serverValidity uint32, cachedCount, serverMessages int) syncStrategy {
	if strategy != syncStrategyNone && !(strategy == syncStrategyIncremental && cachedCount == 0) {
		return strategy
	}
	if storedValidity == 0 || storedValidity != serverValidity {
		return strategy
	}
	if serverMessages <= 0 {
		return strategy
	}
	if cachedCount <= 0 || cachedCount < serverMessages {
		return syncStrategyFull
	}
	return strategy
}

// uidMsgPair holds a message-ID string and its IMAP UID as returned by the cache.
type uidMsgPair struct {
	MessageID string
	UID       uint32
}

// buildValidIDSet partitions cached entries into valid IDs, stale UIDs, and stale message IDs.
// A cache row is valid only when it has a non-zero UID that still exists on the server.
// Legacy/incomplete rows with uid==0 are invalidated by message ID so they do not linger forever.
// Stale UIDs are returned sorted descending (highest/newest first).
func buildValidIDSet(cached []uidMsgPair, serverUIDs map[uint32]bool) (validIDs map[string]bool, staleUIDs []uint32, staleMessageIDs []string) {
	validIDs = make(map[string]bool, len(cached))
	for _, row := range cached {
		if row.UID == 0 {
			staleMessageIDs = append(staleMessageIDs, row.MessageID)
		} else if serverUIDs[row.UID] {
			validIDs[row.MessageID] = true
		} else {
			staleUIDs = append(staleUIDs, row.UID)
		}
	}
	// Sort descending so newest (highest UID) are deleted first
	for i, j := 0, len(staleUIDs)-1; i < j; i, j = i+1, j-1 {
		staleUIDs[i], staleUIDs[j] = staleUIDs[j], staleUIDs[i]
	}
	// Simple insertion sort to ensure descending order (staleUIDs is small in the common case)
	for i := 1; i < len(staleUIDs); i++ {
		for j := i; j > 0 && staleUIDs[j] > staleUIDs[j-1]; j-- {
			staleUIDs[j], staleUIDs[j-1] = staleUIDs[j-1], staleUIDs[j]
		}
	}
	return validIDs, staleUIDs, staleMessageIDs
}

// ProcessEmailsIncremental performs a UIDVALIDITY-aware incremental sync for folder.
// It replaces the ProcessEmails + CleanupCache combination in the Load() path.
func (c *Client) ProcessEmailsIncremental(folder string) (syncErr error) {
	sourceID, accountID := c.sourceScope()
	defer func() {
		if syncErr != nil {
			if err := c.cache.RecordMailSync(string(sourceID), string(accountID), folder, "error", nil); err != nil {
				logger.Warn("record failed sync: %v", err)
			}
		}
	}()
	c.mu.Lock()
	defer c.mu.Unlock()
	logger.Info("ProcessEmailsIncremental: starting for folder %s", folder)
	logger.Debug("ProcessEmailsIncremental: selecting folder=%s readOnly=false", folder)

	c.sendProgress(models.ProgressInfo{
		Phase:   "scanning",
		Message: fmt.Sprintf("Opening %s...", folder),
	})

	mbox, err := retryAfterReconnect(func() (*imap.MailboxStatus, error) {
		return c.client.Select(folder, false)
	}, c.Reconnect)
	if err != nil {
		return fmt.Errorf("select folder %s: %w", folder, err)
	}
	logger.Debug(
		"ProcessEmailsIncremental: selected folder=%s messages=%d recent=%d unseen=%d uidvalidity=%d uidnext=%d",
		folder,
		mbox.Messages,
		mbox.Recent,
		mbox.Unseen,
		mbox.UidValidity,
		mbox.UidNext,
	)

	c.sendProgress(models.ProgressInfo{
		Phase:   "scanning",
		Total:   int(mbox.Messages),
		Message: fmt.Sprintf("Checking sync state in %s (%d messages on server)...", folder, mbox.Messages),
	})

	storedValidity, storedNext, err := c.cache.GetFolderSyncState(folder)
	if err != nil {
		return fmt.Errorf("get folder sync state: %w", err)
	}

	totalMessages := int(mbox.Messages)
	strategy := decideSyncStrategy(storedValidity, storedNext, mbox.UidValidity, mbox.UidNext)
	cachedCount, err := c.cache.CountEmailsInFolder(folder)
	if err != nil {
		return fmt.Errorf("count cached emails in %s: %w", folder, err)
	}
	logger.Debug(
		"ProcessEmailsIncremental: discovered state folder=%s cached=%d serverMessages=%d storedValidity=%d storedNext=%d serverValidity=%d serverNext=%d initialStrategy=%s",
		folder,
		cachedCount,
		totalMessages,
		storedValidity,
		storedNext,
		mbox.UidValidity,
		mbox.UidNext,
		syncStrategyName(strategy),
	)
	if recovered := adjustSyncStrategyForCacheRecovery(strategy, storedValidity, mbox.UidValidity, cachedCount, totalMessages); recovered != strategy {
		logger.Warn(
			"ProcessEmailsIncremental: cache recovery triggered for %s (cached=%d server=%d uidvalidity=%d)",
			folder, cachedCount, totalMessages, mbox.UidValidity,
		)
		c.sendProgress(models.ProgressInfo{
			Phase:   "scanning",
			Total:   totalMessages,
			Current: cachedCount,
			Message: fmt.Sprintf("Recovering incomplete %s cache (%d/%d cached)...", folder, cachedCount, totalMessages),
		})
		strategy = recovered
		logger.Debug("ProcessEmailsIncremental: recovery strategy override folder=%s -> %s", folder, syncStrategyName(strategy))
	}
	logger.Info("ProcessEmailsIncremental: strategy=%d stored(v=%d n=%d) server(v=%d n=%d)",
		strategy, storedValidity, storedNext, mbox.UidValidity, mbox.UidNext)
	logger.Debug("ProcessEmailsIncremental: strategy name for %s is %s", folder, syncStrategyName(strategy))

	logger.Info("ProcessEmailsIncremental: server reports %d total messages in %s", totalMessages, folder)

	switch strategy {
	case syncStrategyNone:
		logger.Info("ProcessEmailsIncremental: no new mail in %s", folder)
		logger.Debug("ProcessEmailsIncremental: settled without fetch folder=%s cached=%d serverMessages=%d", folder, cachedCount, totalMessages)
		c.sendProgress(models.ProgressInfo{
			Phase:   "scanning",
			Total:   totalMessages,
			Current: totalMessages,
			Message: fmt.Sprintf("No new mail in %s — %d messages already current", folder, totalMessages),
		})

	case syncStrategyFull:
		logger.Info("ProcessEmailsIncremental: UIDVALIDITY changed or first run — full resync of %s", folder)
		logger.Debug("ProcessEmailsIncremental: full sync folder=%s storedValidity=%d serverValidity=%d cached=%d serverMessages=%d", folder, storedValidity, mbox.UidValidity, cachedCount, totalMessages)
		c.sendProgress(models.ProgressInfo{
			Phase:   "scanning",
			Total:   totalMessages,
			Message: fmt.Sprintf("Refreshing %s from the server...", folder),
		})
		cacheCleared := false
		if storedValidity != 0 && storedValidity != mbox.UidValidity {
			if err := c.cache.ClearFolder(folder); err != nil {
				return fmt.Errorf("clear folder on uidvalidity change: %w", err)
			}
			cacheCleared = true
		}
		if totalMessages > 0 {
			if cacheCleared || cachedCount == 0 {
				if err := c.fetchAndCacheRangeNewestFirst(folder, 1, mbox.Messages, totalMessages, mbox.UidValidity); err != nil {
					return err
				}
			} else if err := c.fetchAndCacheRange(folder, 1, mbox.Messages, totalMessages, mbox.UidValidity); err != nil {
				return err
			}
		}

	case syncStrategyIncremental:
		logger.Info("ProcessEmailsIncremental: fetching new UIDs [%d:*] in %s", storedNext, folder)
		logger.Debug("ProcessEmailsIncremental: incremental sync folder=%s startUID=%d serverMessages=%d cached=%d", folder, storedNext, totalMessages, cachedCount)
		c.sendProgress(models.ProgressInfo{
			Phase:   "scanning",
			Total:   totalMessages,
			Message: fmt.Sprintf("Checking for new mail in %s...", folder),
		})
		if totalMessages > 0 {
			if err := c.fetchAndCacheUIDRange(folder, storedNext, totalMessages, mbox.UidValidity); err != nil {
				return err
			}
		}
	}

	matched, err := c.refreshCachedFlags(folder, totalMessages, mbox.UidValidity)
	if err != nil {
		return err
	}

	if err := c.cache.SetFolderSyncState(folder, mbox.UidValidity, mbox.UidNext); err != nil {
		logger.Warn("ProcessEmailsIncremental: failed to persist sync state: %v", err)
	} else {
		logger.Debug("ProcessEmailsIncremental: persisted sync state folder=%s uidvalidity=%d uidnext=%d", folder, mbox.UidValidity, mbox.UidNext)
	}
	persisted, err := c.cache.CountEmailsInFolder(folder)
	if err != nil {
		return fmt.Errorf("count persisted memberships: %w", err)
	}
	state := "synced"
	if persisted != totalMessages || matched != totalMessages {
		state = "partial"
	}
	logger.Info("IMAP sync folder=%s before=%d persisted=%d uid_matches=%d server=%d state=%s", folder, cachedCount, persisted, matched, totalMessages, state)
	if err := c.cache.RecordMailSync(string(sourceID), string(accountID), folder, state, &totalMessages); err != nil {
		logger.Warn("Failed to record mail sync observation: %v", err)
	}
	return nil
}

func (c *Client) refreshCachedFlags(folder string, totalMessages int, uidValidity uint32) (int, error) {
	if totalMessages == 0 {
		return 0, nil
	}
	serverUIDs, flagStates, err := c.fetchAllServerUIDFlagStates(folder)
	if err != nil {
		return 0, fmt.Errorf("refresh cached flags for %s: %w", folder, err)
	}
	if err := c.cache.BatchUpdateEmailFlagsByUID(folder, flagStates); err != nil {
		return 0, fmt.Errorf("refresh cached flags in %s: %w", folder, err)
	}
	logger.Debug("refreshCachedFlags: folder=%s refreshed=%d", folder, len(flagStates))
	cached, err := c.cache.GetCachedUIDs(folder)
	if err != nil {
		return 0, err
	}
	// The flag scan is authoritative even if the cached count and UIDNEXT
	// look current. Repair only missing UIDs, without clearing valid bodies.
	missing := make([]uint32, 0)
	for uid := range serverUIDs {
		if !cached[uid] {
			missing = append(missing, uid)
		}
	}
	if len(missing) == 0 {
		return len(serverUIDs), nil
	}
	for _, batch := range chunkUint32s(missing, fetchCacheBatchSize) {
		if err := c.fetchMissingUIDs(batch, folder, uidValidity); err != nil {
			return 0, err
		}
	}
	cached, err = c.cache.GetCachedUIDs(folder)
	if err != nil {
		return 0, err
	}
	matched := 0
	for uid := range serverUIDs {
		if cached[uid] {
			matched++
		}
	}
	logger.Info("IMAP membership repair requested=%d remaining=%d", len(missing), len(serverUIDs)-matched)
	return matched, nil
}

func (c *Client) fetchAndCacheRangeNewestFirst(folder string, start, end uint32, total int, uidValidity uint32) error {
	logger.Debug("fetchAndCacheRangeNewestFirst: folder=%s seq=%d:%d serverTotal=%d", folder, start, end, total)
	if start == 0 || end < start {
		return nil
	}
	totalToFetch := int(end-start) + 1
	c.sendProgress(models.ProgressInfo{
		Phase:   "fetching",
		Current: 0,
		Total:   totalToFetch,
		Message: fmt.Sprintf("Fetching %d new emails for %s...", totalToFetch, folder),
	})

	cachedCount := 0
	chunks := newestFirstSeqNumChunks(start, end, fetchCacheBatchSize)
	for i, chunk := range chunks {
		logger.Debug("fetchAndCacheRangeNewestFirst: chunk %d/%d folder=%s size=%d seq=%d..%d", i+1, len(chunks), folder, len(chunk), chunk[0], chunk[len(chunk)-1])
		if err := c.batchFetchDetails(chunk, folder, uidValidity); err != nil {
			return err
		}
		cachedCount += len(chunk)
		c.sendProgress(models.ProgressInfo{
			Phase:   "fetching",
			Current: cachedCount,
			Total:   totalToFetch,
			Message: fmt.Sprintf("Fetched %d/%d new emails into cache", cachedCount, totalToFetch),
		})
	}
	return nil
}

// fetchAndCacheRange fetches sequence numbers start:end and caches each message.
// Reuses the existing processMessage path.
func (c *Client) fetchAndCacheRange(folder string, start, end uint32, total int, uidValidity uint32) error {
	logger.Debug("fetchAndCacheRange: folder=%s seq=%d:%d serverTotal=%d", folder, start, end, total)
	seqset := new(imap.SeqSet)
	seqset.AddRange(start, end)
	processed := 0
	var newSeqNums []uint32
	cachedUIDs, err := c.cache.GetCachedUIDs(folder)
	if err != nil {
		return fmt.Errorf("fetch envelopes cached UIDs: %w", err)
	}
	logger.Debug("fetchAndCacheRange: folder=%s cachedUIDs=%d", folder, len(cachedUIDs))
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "fetch envelopes",
		Folder:        folder,
		Phase:         "scanning",
		RangeLabel:    fmt.Sprintf("%d:%d", start, end),
		MessageBuffer: 10,
	}, func(messages chan *imap.Message) error {
		return c.client.Fetch(seqset, []imap.FetchItem{imap.FetchUid}, messages)
	}, func(msg *imap.Message) error {
		processed++
		if processed%100 == 0 {
			c.sendProgress(models.ProgressInfo{
				Phase:   "scanning",
				Current: processed,
				Total:   total,
				Message: fmt.Sprintf("Scanning messages... [%d%%] (%d/%d)", processed*100/total, processed, total),
			})
		}
		if msg.Uid != 0 && !cachedUIDs[msg.Uid] {
			newSeqNums = append(newSeqNums, msg.SeqNum)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("fetch envelopes: %w", err)
	}
	logger.Debug("fetchAndCacheRange: discovered %d uncached messages in %s", len(newSeqNums), folder)
	if len(newSeqNums) > 0 {
		logger.Info("fetchAndCacheRange: caching %d uncached messages in %s (server total %d)", len(newSeqNums), folder, total)
		c.sendProgress(models.ProgressInfo{
			Phase:   "fetching",
			Current: 0,
			Total:   len(newSeqNums),
			Message: fmt.Sprintf("Fetching %d new emails for %s...", len(newSeqNums), folder),
		})
		cachedCount := 0
		chunks := chunkUint32s(newSeqNums, fetchCacheBatchSize)
		for i, chunk := range chunks {
			logger.Debug("fetchAndCacheRange: chunk %d/%d folder=%s size=%d seq=%d..%d", i+1, len(chunks), folder, len(chunk), chunk[0], chunk[len(chunk)-1])
			if err := c.batchFetchDetails(chunk, folder, uidValidity); err != nil {
				return err
			}
			cachedCount += len(chunk)
			logger.Debug("fetchAndCacheRange: chunk %d/%d cached folder=%s progress=%d/%d", i+1, len(chunks), folder, cachedCount, len(newSeqNums))
			c.sendProgress(models.ProgressInfo{
				Phase:   "fetching",
				Current: cachedCount,
				Total:   len(newSeqNums),
				Message: fmt.Sprintf("Fetched %d/%d new emails into cache", cachedCount, len(newSeqNums)),
			})
		}
	} else {
		logger.Info("fetchAndCacheRange: no uncached messages to fetch in %s", folder)
	}
	return nil
}

// fetchAndCacheUIDRange fetches messages with UID >= startUID using UidFetch.
func (c *Client) fetchAndCacheUIDRange(folder string, startUID uint32, total int, uidValidity uint32) error {
	logger.Debug("fetchAndCacheUIDRange: folder=%s startUID=%d serverTotal=%d", folder, startUID, total)
	seqset := new(imap.SeqSet)
	// AddRange(start, 0) means start:* in go-imap (0 = *)
	seqset.AddRange(startUID, 0)
	var newSeqNums []uint32
	cachedUIDs, err := c.cache.GetCachedUIDs(folder)
	if err != nil {
		return fmt.Errorf("uid fetch cached UIDs: %w", err)
	}
	logger.Debug("fetchAndCacheUIDRange: folder=%s cachedUIDs=%d", folder, len(cachedUIDs))
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "uid fetch new range",
		Folder:        folder,
		Phase:         "scanning",
		RangeLabel:    fmt.Sprintf("%d:*", startUID),
		MessageBuffer: 10,
	}, func(messages chan *imap.Message) error {
		return c.client.UidFetch(seqset, []imap.FetchItem{imap.FetchUid}, messages)
	}, func(msg *imap.Message) error {
		if msg.Uid != 0 && !cachedUIDs[msg.Uid] {
			newSeqNums = append(newSeqNums, msg.SeqNum)
		}
		return nil
	}); err != nil {
		return fmt.Errorf("uid fetch new range: %w", err)
	}
	logger.Debug("fetchAndCacheUIDRange: discovered %d uncached messages in %s", len(newSeqNums), folder)
	if len(newSeqNums) > 0 {
		logger.Info("fetchAndCacheUIDRange: caching %d new messages in %s (server total %d)", len(newSeqNums), folder, total)
		c.sendProgress(models.ProgressInfo{
			Phase:   "fetching",
			Current: 0,
			Total:   len(newSeqNums),
			Message: fmt.Sprintf("Fetching %d new emails for %s...", len(newSeqNums), folder),
		})
		cachedCount := 0
		chunks := chunkUint32s(newSeqNums, fetchCacheBatchSize)
		for i, chunk := range chunks {
			logger.Debug("fetchAndCacheUIDRange: chunk %d/%d folder=%s size=%d seq=%d..%d", i+1, len(chunks), folder, len(chunk), chunk[0], chunk[len(chunk)-1])
			if err := c.batchFetchDetails(chunk, folder, uidValidity); err != nil {
				return err
			}
			cachedCount += len(chunk)
			logger.Debug("fetchAndCacheUIDRange: chunk %d/%d cached folder=%s progress=%d/%d", i+1, len(chunks), folder, cachedCount, len(newSeqNums))
			c.sendProgress(models.ProgressInfo{
				Phase:   "fetching",
				Current: cachedCount,
				Total:   len(newSeqNums),
				Message: fmt.Sprintf("Fetched %d/%d new emails into cache", cachedCount, len(newSeqNums)),
			})
		}
	} else {
		logger.Info("fetchAndCacheUIDRange: no new uncached messages to fetch in %s", folder)
	}
	return nil
}

// fetchAllServerUIDFlagStates returns the set of all UIDs and flag states
// currently on the server for the already-selected folder. Caller must hold c.mu.
func (c *Client) fetchAllServerUIDFlagStates(folder string) (map[uint32]bool, []cache.EmailFlagState, error) {
	seqset := new(imap.SeqSet)
	seqset.AddRange(1, 0) // 1:*
	serverUIDs := make(map[uint32]bool)
	flagStates := make([]cache.EmailFlagState, 0)
	labelFolder := folder
	if labelFolder == "" {
		labelFolder = "<selected>"
	}
	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "uid fetch all flags",
		Folder:        labelFolder,
		Phase:         "refresh-flags",
		RangeLabel:    "1:*",
		MessageBuffer: 50,
	}, func(messages chan *imap.Message) error {
		return c.client.UidFetch(seqset, c.fetchItemsWithGmailLabels([]imap.FetchItem{imap.FetchUid, imap.FetchFlags}), messages)
	}, func(msg *imap.Message) error {
		if msg.Uid > 0 {
			serverUIDs[msg.Uid] = true
			flagStates = append(flagStates, messageFlagStateFromIMAP(msg.Uid, msg.Flags, folder, gmailLabelsFromMessage(msg)...))
		}
		return nil
	}); err != nil {
		return nil, nil, fmt.Errorf("uid fetch all: %w", err)
	}
	return serverUIDs, flagStates, nil
}

// fetchAllServerUIDs returns the set of all UIDs currently on the server for the
// already-selected folder. Caller must hold c.mu.
func (c *Client) fetchAllServerUIDs() (map[uint32]bool, error) {
	serverUIDs, _, err := c.fetchAllServerUIDFlagStates("")
	return serverUIDs, err
}

// StartBackgroundReconcile fetches all server UIDs for folder, immediately sends
// the valid-ID set on validIDsCh, then gradually deletes stale cache rows
// (newest-first, in batches of 50) before closing the channel.
func (c *Client) StartBackgroundReconcile(folder string, validIDsCh chan<- map[string]bool) {
	go func() {
		logger.Debug("StartBackgroundReconcile: starting for folder=%s", folder)
		// Fetch all server UIDs (lightweight — no envelopes).
		c.mu.Lock()
		if c.client == nil {
			c.mu.Unlock()
			logger.Warn("StartBackgroundReconcile: client unavailable for %s", folder)
			close(validIDsCh)
			return
		}
		if _, err := c.client.Select(folder, true); err != nil {
			c.mu.Unlock()
			logger.Warn("StartBackgroundReconcile: select %s: %v", folder, err)
			close(validIDsCh)
			return
		}
		serverUIDs, flagStates, err := c.fetchAllServerUIDFlagStates(folder)
		if err != nil {
			c.mu.Unlock()
			logger.Warn("StartBackgroundReconcile: fetchAllServerUIDs: %v", err)
			close(validIDsCh)
			return
		}
		// Publish the snapshot before a later flag change can use this
		// connection and commit its newer state to the cache.
		err = c.cache.BatchUpdateEmailFlagsByUID(folder, flagStates)
		c.mu.Unlock()
		logger.Info("StartBackgroundReconcile: %d UIDs on server for %s", len(serverUIDs), folder)
		if err != nil {
			logger.Warn("StartBackgroundReconcile: refresh flags: %v", err)
		}

		// Build valid-ID set from cache without holding the IMAP mutex.
		rawRows, err := c.cache.GetCachedUIDsAndMessageIDs(folder)
		if err != nil {
			logger.Warn("StartBackgroundReconcile: GetCachedUIDsAndMessageIDs: %v", err)
			close(validIDsCh)
			return
		}
		pairs := make([]uidMsgPair, len(rawRows))
		logger.Debug("StartBackgroundReconcile: folder=%s cachedRows=%d", folder, len(rawRows))
		for i, r := range rawRows {
			pairs[i] = uidMsgPair{MessageID: r.MessageID, UID: r.UID}
		}
		validIDs, staleUIDs, staleMessageIDs := buildValidIDSet(pairs, serverUIDs)
		logger.Info(
			"StartBackgroundReconcile: %d valid, %d stale uid-backed, %d stale legacy/no-uid in %s",
			len(validIDs), len(staleUIDs), len(staleMessageIDs), folder,
		)

		// Broadcast valid IDs immediately — UI can filter right away.
		logger.Debug("StartBackgroundReconcile: broadcasting validIDs for %s count=%d", folder, len(validIDs))
		validIDsCh <- validIDs

		// Gradually delete stale rows (newest first for UID-backed rows, batches of 50).
		const batchSize = 50
		for i := 0; i < len(staleUIDs); i += batchSize {
			end := i + batchSize
			if end > len(staleUIDs) {
				end = len(staleUIDs)
			}
			if err := c.cache.DeleteEmailsByUIDs(folder, staleUIDs[i:end]); err != nil {
				logger.Warn("StartBackgroundReconcile: delete batch: %v", err)
			}
			logger.Debug("StartBackgroundReconcile: deleted stale uid batch folder=%s size=%d remaining=%d", folder, end-i, len(staleUIDs)-end)
			time.Sleep(100 * time.Millisecond)
		}
		for i := 0; i < len(staleMessageIDs); i += batchSize {
			end := i + batchSize
			if end > len(staleMessageIDs) {
				end = len(staleMessageIDs)
			}
			if err := c.cache.DeleteEmailsByMessageIDs(folder, staleMessageIDs[i:end]); err != nil {
				logger.Warn("StartBackgroundReconcile: delete legacy batch: %v", err)
			}
			logger.Debug("StartBackgroundReconcile: deleted legacy batch folder=%s size=%d remaining=%d", folder, end-i, len(staleMessageIDs)-end)
			time.Sleep(100 * time.Millisecond)
		}
		logger.Info("StartBackgroundReconcile: done for %s", folder)
		close(validIDsCh)
	}()
}

// ProcessEmails reads and processes all emails from specified folder
func (c *Client) ProcessEmails(folder string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	logger.Info("Starting to process emails in folder: %s", folder)

	// Select folder
	logger.Debug("Selecting folder: %s", folder)
	mbox, err := c.client.Select(folder, false)
	if err != nil {
		logger.Error("Failed to select folder %s: %v", folder, err)
		return fmt.Errorf("failed to select folder %s: %w", folder, err)
	}

	totalMessages := int(mbox.Messages)
	logger.Info("Found %d messages in folder %s", totalMessages, folder)
	logger.Debug("Mailbox status - Messages: %d, Recent: %d, Unseen: %d",
		mbox.Messages, mbox.Recent, mbox.Unseen)

	if totalMessages == 0 {
		logger.Info("Folder %s is empty, skipping fetch", folder)
		return nil
	}

	c.sendProgress(models.ProgressInfo{
		Phase:   "scanning",
		Total:   totalMessages,
		Message: fmt.Sprintf("Found %d emails in %s", totalMessages, folder),
	})

	// Get cached message IDs
	logger.Debug("Getting cached message IDs...")
	cachedIDs, err := c.cache.GetCachedIDs(folder)
	if err != nil {
		logger.Error("Failed to get cached IDs: %v", err)
		return fmt.Errorf("failed to get cached IDs: %w", err)
	}
	logger.Info("Found %d cached message IDs", len(cachedIDs))

	// Find new messages
	newMessages := []uint32{}
	seqset := new(imap.SeqSet)
	seqset.AddRange(1, mbox.Messages)

	// Fetch message IDs for all messages (using Envelope which contains Message-ID)
	messages := make(chan *imap.Message, 10)
	done := make(chan error, 1)

	go func() {
		done <- c.client.Fetch(seqset, []imap.FetchItem{imap.FetchEnvelope}, messages)
	}()

	processed := 0
	for msg := range messages {
		processed++
		if processed%100 == 0 {
			progress := (processed * 100) / totalMessages
			c.sendProgress(models.ProgressInfo{
				Phase:   "scanning",
				Current: processed,
				Total:   totalMessages,
				Message: fmt.Sprintf("Scanning messages... [%d%%] (%d/%d)", progress, processed, totalMessages),
			})
		}

		// Extract message ID
		messageID := extractMessageID(msg)
		if messageID != "" && !cachedIDs[messageID] {
			newMessages = append(newMessages, msg.SeqNum)
			logger.Debug("Found new message: %s (seq: %d)", messageID, msg.SeqNum)
		}
	}

	if err := <-done; err != nil {
		return fmt.Errorf("failed to fetch message headers: %w", err)
	}

	newCount := len(newMessages)
	logger.Info("Found %d new messages to process", newCount)

	if totalMessages > 0 {
		cacheHitRate := float64(len(cachedIDs)) / float64(totalMessages) * 100
		logger.Debug("Cache hit rate: %.1f%% (%d cached / %d total)",
			cacheHitRate, len(cachedIDs), totalMessages)
	}

	if newCount > 0 {
		c.sendProgress(models.ProgressInfo{
			Phase:     "processing",
			Total:     newCount,
			NewEmails: newCount,
			Message:   fmt.Sprintf("Processing %d new emails...", newCount),
		})

		// Process new messages
		for i, seqNum := range newMessages {
			logger.Debug("Processing message %d/%d (seqNum: %d)", i+1, newCount, seqNum)
			if err := c.processMessage(seqNum, folder, mbox.UidValidity); err != nil {
				logger.Warn("Error processing message %d: %v", seqNum, err)
				continue
			}

			progress := ((i + 1) * 100) / newCount
			c.sendProgress(models.ProgressInfo{
				Phase:           "processing",
				Current:         i + 1,
				Total:           newCount,
				ProcessedEmails: i + 1,
				Message:         fmt.Sprintf("Processing emails... [%d%%] (%d/%d)", progress, i+1, newCount),
			})
		}
	} else {
		// Do NOT send "complete" here — Load() owns that signal.
		// Sending "complete" from ProcessEmails leaves a stale message in the
		// buffered channel that poisons the next folder switch.
		logger.Info("No new emails in %s (all %d cached)", folder, len(cachedIDs))
	}

	return nil
}

// batchFetchDetails fetches Envelope, UID, Flags, Size, and BodyStructure for
// all seqNums in a single IMAP round trip, then persists results in one SQLite
// transaction. This replaces serial processMessage calls for large batches.
func (c *Client) batchFetchDetails(seqNums []uint32, folder string, uidValidity uint32) error {
	if len(seqNums) == 0 {
		return nil
	}
	logger.Debug("batchFetchDetails: folder=%s size=%d firstSeq=%d lastSeq=%d", folder, len(seqNums), seqNums[0], seqNums[len(seqNums)-1])
	seqset := new(imap.SeqSet)
	for _, s := range seqNums {
		seqset.AddNum(s)
	}
	return c.fetchDetails(seqset, folder, uidValidity, false, true)
}

// Some Bridge messages are absent from an otherwise successful BODYSTRUCTURE
// response. Retry just those UIDs with envelope, size and flags.
func (c *Client) fetchMissingUIDs(uids []uint32, folder string, uidValidity uint32) error {
	set := new(imap.SeqSet)
	set.AddNum(uids...)
	if err := c.fetchDetails(set, folder, uidValidity, true, true); err != nil {
		return err
	}
	cached, err := c.cache.GetCachedUIDs(folder)
	if err != nil {
		return err
	}
	retry := new(imap.SeqSet)
	for _, uid := range uids {
		if !cached[uid] {
			retry.AddNum(uid)
		}
	}
	if retry.Empty() {
		return nil
	}
	return c.fetchDetails(retry, folder, uidValidity, true, false)
}

func (c *Client) fetchDetails(seqset *imap.SeqSet, folder string, uidValidity uint32, byUID, structure bool) error {
	items := []imap.FetchItem{imap.FetchEnvelope, imap.FetchUid, imap.FetchRFC822Size, imap.FetchFlags}
	if structure {
		items = append(items, imap.FetchBodyStructure)
	}
	items = c.fetchItemsWithGmailLabels(items)
	var emails []*models.EmailData
	var allFrom []models.ContactAddr
	var allTo []models.ContactAddr

	if err := c.runFetchStreamLocked(imapStreamCommandOptions{
		Name:          "fetch message details",
		Folder:        folder,
		Phase:         "fetching",
		RangeLabel:    seqset.String(),
		MessageBuffer: fetchCacheBatchSize,
	}, func(messages chan *imap.Message) error {
		if byUID {
			return c.client.UidFetch(seqset, items, messages)
		}
		return c.client.Fetch(seqset, items, messages)
	}, func(msg *imap.Message) error {
		if msg == nil {
			return nil
		}
		if msg.Envelope == nil {
			logger.Warn("batchFetchDetails: no envelope for seq %d, skipping", msg.SeqNum)
			return nil
		}

		emailData, ok := emailDataFromIMAPMessage(msg, folder, uidValidity)
		if !ok {
			return nil
		}
		c.applySourceScope(emailData)
		if emailData.Sender == "" {
			logger.Warn("batchFetchDetails: empty sender for seq %d, skipping", msg.SeqNum)
			return nil
		}
		emails = append(emails, emailData)

		allFrom = append(allFrom, extractEnvelopeAddrs(msg.Envelope.From)...)
		var toAddrs []models.ContactAddr
		toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.To)...)
		toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.Cc)...)
		toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.Bcc)...)
		allTo = append(allTo, toAddrs...)
		return nil
	}); err != nil {
		return fmt.Errorf("batchFetchDetails: fetch: %w", err)
	}
	logger.Debug("batchFetchDetails: folder=%s byUID=%t structure=%t fetched=%d", folder, byUID, structure, len(emails))

	if err := c.cache.BatchCacheEmails(emails); err != nil {
		return fmt.Errorf("batchFetchDetails: cache: %w", err)
	}
	logger.Debug("batchFetchDetails: cached folder=%s emails=%d contactsFrom=%d contactsTo=%d", folder, len(emails), len(allFrom), len(allTo))

	sourceID, accountID := c.sourceScope()
	if len(allFrom) > 0 {
		if err := c.cache.UpsertSourceContacts(accountID, sourceID, allFrom, "from"); err != nil {
			logger.Warn("batchFetchDetails: UpsertContacts (from): %v", err)
		}
	}
	if len(allTo) > 0 {
		if err := c.cache.UpsertSourceContacts(accountID, sourceID, allTo, "to"); err != nil {
			logger.Warn("batchFetchDetails: UpsertContacts (to): %v", err)
		}
	}

	return nil
}

// processMessage processes a single message using Envelope (avoids parsing errors)
func (c *Client) processMessage(seqNum uint32, folder string, uidValidity uint32) error {
	seqset := new(imap.SeqSet)
	seqset.AddNum(seqNum)

	messages := make(chan *imap.Message, 1)
	done := make(chan error, 1)

	// Fetch using Envelope + basic fields to avoid RFC822 parsing issues
	items := c.fetchItemsWithGmailLabels([]imap.FetchItem{imap.FetchEnvelope, imap.FetchUid, imap.FetchRFC822Size, imap.FetchBodyStructure, imap.FetchFlags})

	go func() {
		done <- c.client.Fetch(seqset, items, messages)
	}()

	msg := <-messages
	if err := <-done; err != nil {
		logger.Warn("Error fetching message %d: %v, skipping", seqNum, err)
		return nil // Skip problematic messages
	}

	if msg == nil || msg.Envelope == nil {
		logger.Warn("No envelope for message %d, skipping", seqNum)
		return nil
	}

	emailData, ok := emailDataFromIMAPMessage(msg, folder, uidValidity)
	if !ok {
		return nil
	}
	c.applySourceScope(emailData)
	if emailData.Sender == "" {
		logger.Warn("Empty sender for message %d, skipping", seqNum)
		return nil
	}

	// Cache the email
	if err := c.cache.CacheEmail(emailData); err != nil {
		return err
	}

	// Upsert contacts from envelope headers
	fromAddrs := extractEnvelopeAddrs(msg.Envelope.From)
	if err := c.cache.UpsertSourceContacts(emailData.AccountID, emailData.SourceID, fromAddrs, "from"); err != nil {
		logger.Warn("UpsertContacts (from) for message %s: %v", emailData.MessageID, err)
	}

	var toAddrs []models.ContactAddr
	toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.To)...)
	toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.Cc)...)
	toAddrs = append(toAddrs, extractEnvelopeAddrs(msg.Envelope.Bcc)...)
	if err := c.cache.UpsertSourceContacts(emailData.AccountID, emailData.SourceID, toAddrs, "to"); err != nil {
		logger.Warn("UpsertContacts (to) for message %s: %v", emailData.MessageID, err)
	}

	return nil
}

// GetEmailsBySender retrieves all emails grouped by sender
func (c *Client) GetEmailsBySender(folder string) (map[string][]*models.EmailData, error) {
	return c.cache.GetAllEmails(folder, c.groupByDomain)
}

// GetSenderStatistics generates statistics for each sender
func (c *Client) GetSenderStatistics(folder string) (map[string]*models.SenderStats, error) {
	emailsBySender, err := c.GetEmailsBySender(folder)
	if err != nil {
		return nil, err
	}

	stats := make(map[string]*models.SenderStats)

	for sender, emails := range emailsBySender {
		if len(emails) == 0 {
			continue
		}

		totalSize := 0
		withAttachments := 0
		var firstEmail, lastEmail time.Time

		for i, email := range emails {
			totalSize += email.Size
			if email.HasAttachments {
				withAttachments++
			}

			if i == 0 {
				firstEmail = email.Date
				lastEmail = email.Date
			} else {
				if email.Date.Before(firstEmail) {
					firstEmail = email.Date
				}
				if email.Date.After(lastEmail) {
					lastEmail = email.Date
				}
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

	return stats, nil
}

// SetGroupByDomain sets the grouping mode
func (c *Client) SetGroupByDomain(groupByDomain bool) {
	c.groupByDomain = groupByDomain
}

// SearchIMAP performs a server-side IMAP search for messages matching the query text
// in the From, Subject, or Body fields. Returns matching emails fetched from the server.
func (c *Client) SearchIMAP(folder, query string) ([]*models.EmailData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}
	mbox, err := c.client.Select(folder, true)
	if err != nil {
		return nil, fmt.Errorf("failed to select folder: %w", err)
	}

	criteria := imap.NewSearchCriteria()
	criteria.Text = []string{query}
	seqNums, err := c.client.Search(criteria)
	if err != nil {
		return nil, fmt.Errorf("IMAP search failed: %w", err)
	}
	if len(seqNums) == 0 {
		return nil, nil
	}

	seqset := new(imap.SeqSet)
	seqset.AddNum(seqNums...)
	messages := make(chan *imap.Message, 20)
	done := make(chan error, 1)
	go func() {
		done <- c.client.Fetch(seqset, []imap.FetchItem{imap.FetchEnvelope, imap.FetchRFC822Size, imap.FetchUid}, messages)
	}()

	var emails []*models.EmailData
	for msg := range messages {
		emailData, ok := emailDataFromIMAPMessage(msg, folder, mbox.UidValidity)
		if !ok {
			continue
		}
		c.applySourceScope(emailData)
		emails = append(emails, emailData)
	}
	if err := <-done; err != nil {
		return nil, err
	}
	return emails, nil
}

// PollForNewEmails checks for messages newer than sinceDate and returns them.
// This is used by the background polling goroutine for auto-refresh.
func (c *Client) PollForNewEmails(folder string, sinceDate time.Time) ([]*models.EmailData, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return nil, fmt.Errorf("not connected")
	}
	mbox, err := c.client.Select(folder, true)
	if err != nil {
		return nil, fmt.Errorf("failed to select folder: %w", err)
	}

	criteria := imap.NewSearchCriteria()
	// IMAP SINCE compares dates without a time or zone. Overlap the prior
	// calendar day and use cached UIDs to avoid announcing the overlap again.
	if !sinceDate.IsZero() {
		criteria.Since = sinceDate.AddDate(0, 0, -1)
	}
	uids, err := c.client.UidSearch(criteria)
	if err != nil {
		return nil, err
	}
	if len(uids) == 0 {
		return nil, nil
	}

	if c.cache != nil {
		validity, _, err := c.cache.GetFolderSyncState(folder)
		if err != nil {
			return nil, err
		}
		if validity == 0 || validity == mbox.UidValidity {
			cached, err := c.cache.GetCachedUIDs(folder)
			if err != nil {
				return nil, err
			}
			pending := uids[:0]
			for _, uid := range uids {
				if !cached[uid] {
					pending = append(pending, uid)
				}
			}
			uids = pending
		}
	}
	if len(uids) == 0 {
		return nil, nil
	}
	seqset := new(imap.SeqSet)
	seqset.AddNum(uids...)
	messages := make(chan *imap.Message, 20)
	done := make(chan error, 1)
	go func() {
		done <- c.client.UidFetch(seqset, []imap.FetchItem{imap.FetchEnvelope, imap.FetchRFC822Size, imap.FetchUid, imap.FetchFlags, imap.FetchBodyStructure}, messages)
	}()

	var emails []*models.EmailData
	for msg := range messages {
		emailData, ok := emailDataFromIMAPMessage(msg, folder, mbox.UidValidity)
		if !ok {
			continue
		}
		c.applySourceScope(emailData)
		emails = append(emails, emailData)
	}
	if err := <-done; err != nil {
		return nil, err
	}
	return emails, nil
}

// sendProgress sends progress update through channel
func (c *Client) sendProgress(info models.ProgressInfo) {
	select {
	case c.progressCh <- info:
	default:
		// Channel is full, skip this update
	}
}

// Helper functions

func extractMessageID(msg *imap.Message) string {
	// Use Envelope.MessageId which is much faster and more reliable
	if msg.Envelope != nil && msg.Envelope.MessageId != "" {
		return msg.Envelope.MessageId
	}

	// Fallback to body parsing if envelope not available
	if len(msg.Body) == 0 {
		return ""
	}

	bodyReader := msg.Body[&imap.BodySectionName{}]
	if bodyReader == nil {
		return ""
	}

	mailMsg, err := mail.ReadMessage(bodyReader)
	if err != nil {
		return ""
	}

	return mailMsg.Header.Get("Message-Id")
}

func extractMessageIDFromMail(msg *mail.Message) string {
	return msg.Header.Get("Message-Id")
}

func extractSender(msg *mail.Message) string {
	from := msg.Header.Get("From")
	if from == "" {
		return ""
	}

	// Parse the From header
	addr, err := mail.ParseAddress(from)
	if err != nil {
		// If parsing fails, return the raw from header
		return from
	}

	return addr.Address
}

func parseDate(dateStr string) time.Time {
	if dateStr == "" {
		return time.Time{}
	}

	// Try various date formats
	formats := []string{
		"Mon, 02 Jan 2006 15:04:05 -0700", // RFC2822
		"Mon, 2 Jan 2006 15:04:05 -0700",
		"2 Jan 2006 15:04:05 -0700",
		time.RFC3339,
		"2006-01-02T15:04:05Z",
	}

	for _, format := range formats {
		if t, err := time.Parse(format, dateStr); err == nil {
			return t
		}
	}

	logger.Warn("Could not parse date '%s'", dateStr)
	return time.Time{}
}

func hasAttachments(msg *mail.Message) bool {
	contentType := msg.Header.Get("Content-Type")
	return strings.Contains(strings.ToLower(contentType), "multipart")
}

// StartIDLE starts an IMAP IDLE session on the given folder, sending a
// NewEmailsNotification on newEmailsCh whenever new messages arrive.
// Returns ErrIDLENotSupported if the server does not support IDLE.
// Note: IDLE holds the connection; no other IMAP commands should be issued
// while IDLE is active. Call StopIDLE before issuing further commands.
func (c *Client) StartIDLE(folder string, newEmailsCh chan<- models.NewEmailsNotification) error {
	// Lock ordering: idleMu must be acquired before c.mu to avoid deadlock.
	// All paths that hold both locks must follow this order.
	c.idleMu.Lock()
	defer c.idleMu.Unlock()

	if c.idleStop != nil {
		return nil // already running
	}

	idleClient := idle.NewClient(c.client)
	supported, err := idleClient.SupportIdle()
	if err != nil {
		return fmt.Errorf("imap idle: capability check: %w", err)
	}
	if !supported {
		return ErrIDLENotSupported
	}

	c.mu.Lock()
	if c.client == nil {
		c.mu.Unlock()
		return fmt.Errorf("imap idle: not connected")
	}
	if _, err := c.client.Select(folder, true); err != nil {
		c.mu.Unlock()
		return fmt.Errorf("imap idle: select folder %s: %w", folder, err)
	}
	// Set up the updates channel before starting IDLE so we don't miss events.
	updates := make(chan client.Update, 10)
	c.client.Updates = updates
	c.mu.Unlock()

	stop := make(chan struct{})
	c.idleStop = stop

	go func() {
		defer func() {
			c.mu.Lock()
			if c.client != nil {
				c.client.Updates = nil
			}
			c.mu.Unlock()
		}()

		// idleErrCh carries the result of IdleWithFallback so we can log it.
		idleErrCh := make(chan error, 1)
		go func() {
			idleErrCh <- idleClient.IdleWithFallback(stop, 0)
		}()

		lastPoll := time.Now()
		for {
			select {
			case <-stop:
				<-idleErrCh // drain
				return
			case err := <-idleErrCh:
				if err != nil {
					logger.Warn("IMAP IDLE ended with error: %v", err)
				}
				return
			case upd, ok := <-updates:
				if !ok {
					return
				}
				if _, isMailbox := upd.(*client.MailboxUpdate); isMailbox {
					emails, err := c.PollForNewEmails(folder, lastPoll)
					if err != nil {
						logger.Warn("IDLE poll for new emails failed: %v", err)
						continue
					}
					if len(emails) > 0 {
						lastPoll = time.Now()
						// StopIDLE must finish all channel sends before the backend
						// closes its notification channel, including a poll already in flight.
						c.idleMu.Lock()
						if c.idleStop == stop {
							select {
							case newEmailsCh <- c.newEmailsNotification(folder, emails):
							default:
							}
						}
						c.idleMu.Unlock()
					}
				}
			}
		}
	}()

	return nil
}

// StopIDLE stops a running IDLE session.
func (c *Client) StopIDLE() {
	c.idleMu.Lock()
	defer c.idleMu.Unlock()
	if c.idleStop != nil {
		close(c.idleStop)
		c.idleStop = nil
	}
}

// extractEnvelopeAddrs converts an imap envelope address list to ContactAddr slice.
// Entries with empty MailboxName or HostName are skipped.
func extractEnvelopeAddrs(addrs []*imap.Address) []models.ContactAddr {
	out := make([]models.ContactAddr, 0, len(addrs))
	for _, addr := range addrs {
		if addr == nil || addr.MailboxName == "" || addr.HostName == "" {
			continue
		}
		out = append(out, models.ContactAddr{
			Email: addr.MailboxName + "@" + addr.HostName,
			Name:  addr.PersonalName,
		})
	}
	return out
}

// CreateMailbox creates a new IMAP mailbox with the given name.
func (c *Client) CreateMailbox(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return fmt.Errorf("not connected")
	}
	if err := c.client.Create(name); err != nil {
		return fmt.Errorf("create mailbox %q: %w", name, err)
	}
	return nil
}

// RenameMailbox renames an existing IMAP mailbox.
func (c *Client) RenameMailbox(existingName, newName string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return fmt.Errorf("not connected")
	}
	if err := c.client.Rename(existingName, newName); err != nil {
		return fmt.Errorf("rename mailbox %q to %q: %w", existingName, newName, err)
	}
	return nil
}

// DeleteMailbox deletes an IMAP mailbox permanently.
func (c *Client) DeleteMailbox(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client == nil {
		return fmt.Errorf("not connected")
	}
	if err := c.client.Delete(name); err != nil {
		return fmt.Errorf("delete mailbox %q: %w", name, err)
	}
	return nil
}

// checkBodyStructureForAttachments recursively checks if a body structure contains attachments
func checkBodyStructureForAttachments(bs *imap.BodyStructure) bool {
	if bs == nil {
		return false
	}

	// Check if this part is an attachment
	if bs.Disposition == "attachment" {
		return true
	}

	// Check nested parts for multipart messages
	for _, part := range bs.Parts {
		if checkBodyStructureForAttachments(part) {
			return true
		}
	}

	return false
}
