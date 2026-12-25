package models

import (
	"time"
)

// EmailData represents a cached email message
type EmailData struct {
	SourceID    SourceID  `db:"source_id"`
	AccountID   AccountID `db:"account_id"`
	LocalID     string    `db:"local_id"`
	UIDValidity uint32    `db:"uid_validity"`

	MessageID        string    `db:"message_id"`
	UID              uint32    `db:"uid"`
	Sender           string    `db:"sender"`
	Subject          string    `db:"subject"`
	InReplyTo        string    `db:"in_reply_to"`
	References       string    `db:"references_header"`
	ProviderThreadID string    `db:"provider_thread_id"`
	Date             time.Time `db:"date"`
	Size             int       `db:"size"`
	HasAttachments   bool      `db:"has_attachments"`
	Folder           string    `db:"folder"`
	LastUpdated      time.Time `db:"last_updated"`
	IsRead           bool      `db:"is_read"`
	IsStarred        bool      `db:"is_starred"`
	IsDraft          bool      `db:"is_draft"`
}

func (e EmailData) MessageRef() MessageRef {
	return MessageRef{
		SourceID:    e.SourceID,
		AccountID:   e.AccountID,
		Folder:      e.Folder,
		UID:         e.UID,
		UIDValidity: e.UIDValidity,
		MessageID:   e.MessageID,
		LocalID:     e.LocalID,
	}.WithDefaults()
}

// SenderStats represents statistics for a sender
type SenderStats struct {
	TotalEmails     int       `json:"total_emails"`
	AvgSize         float64   `json:"avg_size"`
	WithAttachments int       `json:"with_attachments"`
	FirstEmail      time.Time `json:"first_email"`
	LastEmail       time.Time `json:"last_email"`
}

// ProgressInfo represents the current processing state
type ProgressInfo struct {
	SourceID     SourceID  `json:"source_id,omitempty"`
	AccountID    AccountID `json:"account_id,omitempty"`
	CollectionID string    `json:"collection_id,omitempty"`
	ItemID       string    `json:"item_id,omitempty"`

	Phase           string
	Current         int
	Total           int
	ProcessedEmails int
	NewEmails       int
	Message         string
}

const (
	SyncPhaseSyncStarted      = "sync_started"
	SyncPhaseSnapshotReady    = "snapshot_ready"
	SyncPhaseRowsCached       = "rows_cached"
	SyncPhaseCountsUpdated    = "counts_updated"
	SyncPhaseReconcileStarted = "reconcile_started"
	SyncPhaseComplete         = "sync_complete"
	SyncPhaseError            = "sync_error"
)

// FolderSyncEvent is an internal sync-stream event consumed by the TUI to keep
// folder loading flowing forward without repainting on every raw IMAP update.
type FolderSyncEvent struct {
	SourceID  SourceID
	AccountID AccountID

	CollectionID string `json:"collection_id,omitempty"`
	Folder       string
	Generation   int64
	Phase        string
	Message      string
	Current      int
	Total        int
	EventCount   int
	Error        string
}

type DeletionResult struct {
	SourceID    SourceID     `json:"source_id,omitempty"`
	AccountID   AccountID    `json:"account_id,omitempty"`
	LocalID     string       `json:"local_id,omitempty"`
	MessageRef  MessageRef   `json:"message_ref,omitempty"`
	MessageRefs []MessageRef `json:"message_refs,omitempty"`

	MessageID          string   `json:"message_id"`
	Sender             string   `json:"sender"`
	Folder             string   `json:"folder"`
	DeletedCount       int      `json:"deleted_count"`
	IsDomain           bool     `json:"is_domain"`
	IsArchive          bool     `json:"is_archive"`
	AffectedMessageIDs []string `json:"affected_message_ids,omitempty"`
	Error              error
	ConnectionLost     bool // true when the IMAP connection dropped during deletion
}

// FolderStatus holds message counts for a mailbox
type FolderStatus struct {
	Total  int
	Unseen int
}

// EmailBody holds the fetched body content of a single email message.
type EmailBody struct {
	From                string
	To                  string
	CC                  string
	BCC                 string
	Subject             string
	TextPlain           string
	TextHTML            string
	InlineImages        []InlineImage
	Attachments         []Attachment
	CalendarInvitations []CalendarInvitationPart
	IsFromHTML          bool   // TextPlain was converted from HTML; render via markdown
	HasComplexMIME      bool   `json:",omitempty"` // MIME cannot be safely reconstructed as one plain-text part
	ListID              string // raw List-ID header value, empty when unknown
	ListUnsubscribe     string // raw List-Unsubscribe header value
	ListUnsubscribePost string // raw List-Unsubscribe-Post header value (RFC 8058)
	MessageID           string // raw Message-ID header from the fetched MIME message
	InReplyTo           string // raw In-Reply-To header from the fetched MIME message
	References          string // raw References header from the fetched MIME message
}

// PreviewCachePruneResult summarizes binary data removed from persistent
// preview-cache rows after applying a stricter offline cache policy.
type PreviewCachePruneResult struct {
	RowsScanned             int
	RowsChanged             int
	AttachmentBytesRemoved  int64
	InlineImageBytesRemoved int64
}

// PreviewCacheStorageEstimate summarizes cached preview binary payloads and
// how many bytes the selected offline-cache policy can remove.
type PreviewCacheStorageEstimate struct {
	Policy                      string
	RowsScanned                 int
	RowsReclaimable             int
	CurrentBytes                int64
	ReclaimableBytes            int64
	EstimatedAfterBytes         int64
	AttachmentBytes             int64
	InlineImageBytes            int64
	ReclaimableAttachmentBytes  int64
	ReclaimableInlineImageBytes int64
}

// PreviewCacheReclaimResult reports an explicit offline-cache reclaim action:
// estimate first, policy prune second, and best-effort SQLite compaction last.
type PreviewCacheReclaimResult struct {
	Estimate        PreviewCacheStorageEstimate
	PruneResult     PreviewCachePruneResult
	Compacted       bool
	CompactionError string
}

// PreservationMode controls how much of an original HTML message Herald keeps
// when replying or forwarding with preserved inline content.
type PreservationMode string

const (
	PreservationModeSafe     PreservationMode = "safe"
	PreservationModeFidelity PreservationMode = "fidelity"
	PreservationModePrivacy  PreservationMode = "privacy"
)

// NormalizePreservationMode returns a supported preservation mode, defaulting
// to Safe for empty or unknown values.
func NormalizePreservationMode(mode PreservationMode) PreservationMode {
	switch mode {
	case PreservationModeSafe, PreservationModeFidelity, PreservationModePrivacy:
		return mode
	default:
		return PreservationModeSafe
	}
}

// PreservedMessageKind identifies whether a preserved context is being sent as
// a reply or forward.
type PreservedMessageKind string

const (
	PreservedMessageKindReply   PreservedMessageKind = "reply"
	PreservedMessageKindForward PreservedMessageKind = "forward"
)

// PreservedMessageOriginal is the original email context embedded below a new
// top note when replying or forwarding.
type PreservedMessageOriginal struct {
	MessageID    string
	InReplyTo    string
	References   string
	Sender       string
	Subject      string
	Date         time.Time
	TextPlain    string
	TextHTML     string
	InlineImages []InlineImage
	Attachments  []Attachment
}

// ForwardedAttachment tracks an original attachment staged for forwarding.
type ForwardedAttachment struct {
	Attachment Attachment
	Include    bool
	LoadError  string
}

// ReplyEmailOptions configures a preserved reply send.
type ReplyEmailOptions struct {
	Body             string
	PreservationMode PreservationMode
}

// ForwardEmailOptions configures a preserved forward send.
type ForwardEmailOptions struct {
	To                             string
	Body                           string
	PreservationMode               PreservationMode
	OmitOriginalAttachments        bool
	OmittedOriginalAttachmentNames []string
}

// InlineImage is an image MIME part embedded inline in an email body.
type InlineImage struct {
	ContentID string
	MIMEType  string
	Data      []byte
}

// Attachment represents a downloadable email attachment (not inline).
type Attachment struct {
	Filename string
	MIMEType string
	Size     int    // bytes
	PartPath string // MIME part path for targeted fetch (e.g. "2", "1.2")
	Data     []byte // populated during FetchEmailBody (full message already in memory)
}

// CalendarInvitationPart records an inline text/calendar part or .ics
// attachment detected while parsing a message body.
type CalendarInvitationPart struct {
	Filename string
	MIMEType string
	Method   string
	PartPath string
	Data     string
}

// ComposeAttachment is a local file staged for sending.
type ComposeAttachment struct {
	Path     string
	Filename string
	Size     int64
	Data     []byte // loaded at add time; nil = load error
}

// Deletion Request
type DeletionRequest struct {
	SourceID    SourceID     `json:"source_id,omitempty"`
	AccountID   AccountID    `json:"account_id,omitempty"`
	LocalID     string       `json:"local_id,omitempty"`
	MessageRef  MessageRef   `json:"message_ref,omitempty"`
	MessageRefs []MessageRef `json:"message_refs,omitempty"`

	MessageID          string   `json:"message_id"`
	Sender             string   `json:"sender"`
	IsDomain           bool     `json:"is_domain"` // True if Sender is a domain, not a full email
	Folder             string   `json:"folder"`
	IsArchive          bool     `json:"is_archive"` // True = archive instead of delete
	AffectedMessageIDs []string `json:"affected_message_ids,omitempty"`
	Response           chan DeletionResult
}

// NewEmailsNotification carries new emails found by background polling
type NewEmailsNotification struct {
	SourceID     SourceID
	AccountID    AccountID
	CollectionID string `json:"collection_id,omitempty"`
	Emails       []*EmailData
	Folder       string
}

type ValidIDsNotification struct {
	SourceID     SourceID  `json:"source_id,omitempty"`
	AccountID    AccountID `json:"account_id,omitempty"`
	CollectionID string    `json:"collection_id,omitempty"`
	IDs          map[string]bool
}

// SavedSearch represents a user-saved search query
type SavedSearch struct {
	ID        int
	Name      string
	Query     string
	Folder    string
	CreatedAt time.Time
}

// ContactAddr is a parsed email address from headers (From/To/CC/BCC)
type ContactAddr struct {
	Email string
	Name  string
}

// EmbeddingChunk is one chunk of a message's embedding
type EmbeddingChunk struct {
	MessageID   string // message this chunk belongs to
	ChunkIndex  int
	Embedding   []float32
	ContentHash string // SHA256 hex of the chunk text
}

// SemanticSearchResult pairs an email with its similarity score.
type SemanticSearchResult struct {
	Email *EmailData
	Score float64 // cosine similarity 0.0–1.0
}

// Draft represents a saved compose draft.
type Draft struct {
	UID               uint32
	Folder            string
	From              string
	To                string
	CC                string
	BCC               string
	Subject           string
	Body              string // Markdown body as stored
	Date              time.Time
	BodyLoaded        bool
	HasComplexContent bool
}

// UnsubscribedSender records a sender the user has unsubscribed from.
type UnsubscribedSender struct {
	ID             int64
	Sender         string
	UnsubbedAt     time.Time
	Method         string
	UnsubscribeURL string
}

// ContactSearchResult pairs a contact with its similarity score from semantic search.
type ContactSearchResult struct {
	Contact ContactData
	Score   float64 // cosine similarity 0.0–1.0
}

// ContactData represents an enriched contact from the contacts table
type ContactData struct {
	ID          int64
	Email       string
	DisplayName string
	Company     string
	Topics      []string // stored as JSON in DB, deserialized here
	Notes       string
	FirstSeen   time.Time
	LastSeen    time.Time
	EmailCount  int
	SentCount   int
	CardDAVUID  string
	EnrichedAt  *time.Time // nil if never enriched
	Embedding   []float32  // nil if not yet embedded; stored as little-endian float32 BLOB (same encoding as email_embedding_chunks)
}

// VirtualFolderResult carries the result of a derived, non-server folder view.
type VirtualFolderResult struct {
	Name         string
	Supported    bool
	Reason       string
	SourceFolder string
	Emails       []*EmailData
}
