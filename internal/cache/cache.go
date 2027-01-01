package cache

import (
	"database/sql"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/searchquery"
)

// Cache manages the SQLite email cache
type Cache struct {
	db      *sql.DB
	source  models.SourceID
	account models.AccountID
}

const (
	cacheMetaEmbeddingModelKey  = "embedding_model"
	legacyEmbeddingModelDefault = "nomic-embed-text"
)

// New creates a new cache instance
func New(dbPath string) (*Cache, error) {
	return newWithKeyPath(dbPath, dbPath)
}

func newWithKeyPath(dbPath, keyPath string) (*Cache, error) {
	if err := prepareCache(dbPath); err != nil {
		return nil, fmt.Errorf("cache storage: %w", err)
	}
	db, err := openCacheDBKeyed(dbPath, keyPath, "")
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// Enable WAL mode for safe concurrent access (TUI + MCP server running simultaneously)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL`); err != nil {
		logger.Warn("WAL mode not available: %v", err)
	}
	if _, err := db.Exec(`PRAGMA busy_timeout=5000`); err != nil {
		logger.Warn("busy_timeout not available: %v", err)
	}

	cache := &Cache{db: db}
	if err := cache.initDB(); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("failed to initialize database: %w", err)
	}

	return cache, nil
}

// Close closes the database connection
func (c *Cache) Close() error {
	return c.db.Close()
}

// initDB creates the cache tables if they don't exist
func (c *Cache) initDB() error {
	query := createEmails
	if _, err := c.db.Exec(query); err != nil {
		return err
	}

	// Add UID column to existing table if it doesn't exist
	if _, err := c.db.Exec(`ALTER TABLE emails ADD COLUMN uid INTEGER`); err != nil {
		logger.Debug("UID column might already exist: %v", err)
	}
	for _, stmt := range []string{
		`ALTER TABLE emails ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE emails ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`ALTER TABLE emails ADD COLUMN local_id TEXT`,
		`ALTER TABLE emails ADD COLUMN uid_validity INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE emails ADD COLUMN in_reply_to TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE emails ADD COLUMN references_header TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE emails ADD COLUMN provider_thread_id TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_emails_provider_thread ON emails(source_id, account_id, provider_thread_id)`,
		`CREATE INDEX IF NOT EXISTS idx_emails_source_folder_date ON emails(source_id, account_id, folder, date DESC)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_emails_local_id ON emails(local_id) WHERE local_id IS NOT NULL`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity email migration might already be applied: %v", err)
		}
	}

	// Classifications table
	classQuery := createEmailClassifications
	if _, err := c.db.Exec(classQuery); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE email_classifications ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE email_classifications ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`ALTER TABLE email_classifications ADD COLUMN local_id TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_email_classifications_scope ON email_classifications(source_id, account_id, local_id)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity classification migration might already be applied: %v", err)
		}
	}

	// body_text column for FTS search (added lazily — ignore error if already exists)
	if _, err := c.db.Exec(`ALTER TABLE emails ADD COLUMN body_text TEXT`); err != nil {
		logger.Debug("body_text column might already exist: %v", err)
	}

	if _, err := c.db.Exec(createEmailPreviewBodies); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE email_preview_bodies ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE email_preview_bodies ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`ALTER TABLE email_preview_bodies ADD COLUMN local_id TEXT`,
		`ALTER TABLE email_preview_bodies ADD COLUMN uid_validity INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE email_preview_bodies ADD COLUMN cache_policy TEXT NOT NULL DEFAULT 'no_attachments'`,
		`ALTER TABLE email_preview_bodies ADD COLUMN invalidated_at DATETIME`,
		`ALTER TABLE email_preview_bodies ADD COLUMN list_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE email_preview_bodies ADD COLUMN calendar_invitations_json TEXT NOT NULL DEFAULT '[]'`,
		`CREATE INDEX IF NOT EXISTS idx_preview_bodies_scope ON email_preview_bodies(source_id, account_id, local_id)`,
		`CREATE INDEX IF NOT EXISTS idx_preview_bodies_invalidated ON email_preview_bodies(invalidated_at)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("preview source lifecycle migration might already be applied: %v", err)
		}
	}

	// is_read column for read/unread tracking
	if _, err := c.db.Exec(`ALTER TABLE emails ADD COLUMN is_read INTEGER NOT NULL DEFAULT 0`); err != nil {
		logger.Debug("is_read column might already exist: %v", err)
	}

	// is_starred column for star/pin tracking
	_, _ = c.db.Exec(`ALTER TABLE emails ADD COLUMN is_starred INTEGER NOT NULL DEFAULT 0`)

	// is_draft column for IMAP/Gmail draft workflow tracking
	_, _ = c.db.Exec(`ALTER TABLE emails ADD COLUMN is_draft INTEGER NOT NULL DEFAULT 0`)
	if err := c.backfillDraftFolderFlags(); err != nil {
		logger.Warn("Failed to backfill draft folder flags: %v", err)
	}

	// list_unsubscribe columns for one-click unsubscribe
	if _, err := c.db.Exec(`ALTER TABLE emails ADD COLUMN list_unsubscribe TEXT`); err != nil {
		logger.Debug("list_unsubscribe column might already exist: %v", err)
	}
	if _, err := c.db.Exec(`ALTER TABLE emails ADD COLUMN list_unsubscribe_post TEXT`); err != nil {
		logger.Debug("list_unsubscribe_post column might already exist: %v", err)
	}

	ftsAvailable := true
	ftsNeedsRebuild, err := c.ensureScopedFTSIndex()
	if err != nil {
		logger.Warn("Failed to create FTS5 table (SQLite might lack FTS5 support): %v", err)
		ftsAvailable = false
		// Drop any stale FTS triggers left from a previous run when FTS5 was available.
		// If these triggers exist they will fire on INSERT and fail with "no such table: emails_fts".
		c.dropFTSTriggers()
	}

	// Triggers to keep FTS index in sync with emails table — only when FTS5 is available.
	if ftsAvailable {
		triggers := []string{
			`CREATE TRIGGER emails_ai AFTER INSERT ON emails BEGIN
				INSERT INTO emails_fts(rowid, sender, subject, body_text, source_id, account_id, local_id)
				VALUES (new.rowid, new.sender, new.subject, new.body_text, new.source_id, new.account_id, new.local_id);
			END`,
			`CREATE TRIGGER emails_ad AFTER DELETE ON emails BEGIN
				INSERT INTO emails_fts(emails_fts, rowid, sender, subject, body_text, source_id, account_id, local_id)
				VALUES ('delete', old.rowid, old.sender, old.subject, old.body_text, old.source_id, old.account_id, old.local_id);
			END`,
			`CREATE TRIGGER emails_au AFTER UPDATE ON emails BEGIN
				INSERT INTO emails_fts(emails_fts, rowid, sender, subject, body_text, source_id, account_id, local_id)
				VALUES ('delete', old.rowid, old.sender, old.subject, old.body_text, old.source_id, old.account_id, old.local_id);
				INSERT INTO emails_fts(rowid, sender, subject, body_text, source_id, account_id, local_id)
				VALUES (new.rowid, new.sender, new.subject, new.body_text, new.source_id, new.account_id, new.local_id);
			END`,
		}
		// Replacing unchanged triggers on every open rewrites the database
		// and prevents a clean profile rollback after an ordinary restart.
		var current int
		err := c.db.QueryRow(`SELECT count(*) FROM sqlite_master
			WHERE type='trigger' AND sql IN (?,?,?)`, triggers[0], triggers[1], triggers[2]).Scan(&current)
		if err != nil {
			return err
		}
		if current != len(triggers) {
			c.dropFTSTriggers()
			for _, trigSQL := range triggers {
				if _, err := c.db.Exec(trigSQL); err != nil {
					return fmt.Errorf("FTS trigger creation: %w", err)
				}
			}
		}

	}

	// Embeddings table for semantic search
	embQuery := createEmailEmbeddings
	if _, err := c.db.Exec(embQuery); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE email_embeddings ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE email_embeddings ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`ALTER TABLE email_embeddings ADD COLUMN local_id TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_email_embeddings_scope ON email_embeddings(source_id, account_id, local_id)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity embedding migration might already be applied: %v", err)
		}
	}

	// Saved searches table
	savedQuery := `
		CREATE TABLE IF NOT EXISTS saved_searches (
			id         INTEGER PRIMARY KEY AUTOINCREMENT,
			name       TEXT NOT NULL,
			query      TEXT NOT NULL,
			folder     TEXT NOT NULL DEFAULT '',
			created_at DATETIME NOT NULL
		)
	`
	if _, err := c.db.Exec(savedQuery); err != nil {
		return err
	}

	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS cache_metadata (
			key        TEXT PRIMARY KEY,
			value      TEXT NOT NULL,
			updated_at DATETIME NOT NULL
		)
	`); err != nil {
		return err
	}

	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS folder_list_cache (
			folder     TEXT PRIMARY KEY,
			updated_at DATETIME NOT NULL
		)
	`); err != nil {
		return err
	}

	// folder_sync_state: persists UIDVALIDITY and UIDNEXT per folder for incremental sync
	if _, err := c.db.Exec(createFolderSyncState); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE folder_sync_state ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE folder_sync_state ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`CREATE INDEX IF NOT EXISTS idx_folder_sync_state_source ON folder_sync_state(source_id, account_id, folder)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity folder sync migration might already be applied: %v", err)
		}
	}

	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS calendar_collections (
			local_id TEXT PRIMARY KEY,
			source_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			calendar_id TEXT NOT NULL,
			display_name TEXT,
			color TEXT,
			sync_token TEXT,
			etag TEXT,
			access_role TEXT NOT NULL DEFAULT '',
			timezone TEXT NOT NULL DEFAULT '',
			last_synced DATETIME,
			updated_at DATETIME NOT NULL
		)
	`); err != nil {
		return err
	}
	if _, err := c.db.Exec(`ALTER TABLE calendar_collections ADD COLUMN timezone TEXT NOT NULL DEFAULT ''`); err != nil {
		if !strings.Contains(strings.ToLower(err.Error()), "duplicate column name") {
			return fmt.Errorf("migrate calendar collection timezone: %w", err)
		}
	}
	if _, err := c.db.Exec(`ALTER TABLE calendar_collections ADD COLUMN access_role TEXT NOT NULL DEFAULT ''`); err != nil {
		logger.Debug("calendar collection access_role migration might already be applied: %v", err)
	}
	if _, err := c.db.Exec(`
		CREATE UNIQUE INDEX IF NOT EXISTS idx_calendar_collections_scope
		ON calendar_collections(source_id, account_id, calendar_id)
	`); err != nil {
		return err
	}
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS calendar_events (
			local_id TEXT PRIMARY KEY,
			source_id TEXT NOT NULL,
			account_id TEXT NOT NULL,
			calendar_id TEXT NOT NULL,
			event_id TEXT NOT NULL,
			instance_id TEXT NOT NULL DEFAULT '',
			provider_uid TEXT,
			etag TEXT,
			revision TEXT,
			title TEXT,
			description TEXT,
			location TEXT,
			starts_at DATETIME,
			ends_at DATETIME,
			all_day INTEGER NOT NULL DEFAULT 0,
			status TEXT,
			updated_at DATETIME,
			raw TEXT,
			cached_at DATETIME NOT NULL,
			invalidated_at DATETIME
		)
	`); err != nil {
		return err
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_calendar_events_scope_time ON calendar_events(source_id, account_id, calendar_id, starts_at)`,
		`CREATE INDEX IF NOT EXISTS idx_calendar_events_invalidated ON calendar_events(invalidated_at)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			return err
		}
	}
	for _, stmt := range []string{
		`ALTER TABLE calendar_events ADD COLUMN timezone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN start_timezone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN end_timezone TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN organizer TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN organizer_email TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN attendees_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE calendar_events ADD COLUMN recurrence_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE calendar_events ADD COLUMN recurrence_summary TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE calendar_events ADD COLUMN attachments_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE calendar_events ADD COLUMN reminders_json TEXT NOT NULL DEFAULT '[]'`,
		`ALTER TABLE calendar_events ADD COLUMN alternate_timezones_json TEXT NOT NULL DEFAULT '[]'`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("calendar event migration might already be applied: %v", err)
		}
	}

	// custom_prompts: stores reusable AI prompt templates
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS custom_prompts (
			id            INTEGER PRIMARY KEY AUTOINCREMENT,
			name          TEXT    NOT NULL,
			system_text   TEXT    NOT NULL DEFAULT '',
			user_template TEXT    NOT NULL,
			output_var    TEXT    NOT NULL DEFAULT 'result',
			created_at    DATETIME NOT NULL
		)`); err != nil {
		return err
	}

	// email_rules: stores automation rules triggered on email events
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS email_rules (
			id               INTEGER PRIMARY KEY AUTOINCREMENT,
			name             TEXT    NOT NULL DEFAULT '' CHECK(name != ''),
			enabled          INTEGER NOT NULL DEFAULT 1,
			priority         INTEGER NOT NULL DEFAULT 0,
			trigger_type     TEXT    NOT NULL,
			trigger_value    TEXT    NOT NULL,
			custom_prompt_id INTEGER REFERENCES custom_prompts(id) ON DELETE SET NULL,
			actions_json     TEXT    NOT NULL DEFAULT '[]',
			created_at       DATETIME NOT NULL,
			last_triggered   DATETIME
		)`); err != nil {
		return err
	}

	// rule_action_log: audit trail for rule executions
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS rule_action_log (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			rule_id      INTEGER NOT NULL REFERENCES email_rules(id) ON DELETE CASCADE,
			message_id   TEXT    NOT NULL,
			action_type  TEXT    NOT NULL,
			status       TEXT    NOT NULL,
			detail       TEXT,
			executed_at  DATETIME NOT NULL
		);
		CREATE INDEX IF NOT EXISTS idx_rule_action_log_rule_id ON rule_action_log(rule_id);
	`); err != nil {
		return err
	}

	// email_embedding_chunks: chunked embeddings for semantic search
	if _, err := c.db.Exec(createEmailEmbeddingChunks); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE email_embedding_chunks ADD COLUMN source_id TEXT NOT NULL DEFAULT 'default-mail'`,
		`ALTER TABLE email_embedding_chunks ADD COLUMN account_id TEXT NOT NULL DEFAULT 'default'`,
		`ALTER TABLE email_embedding_chunks ADD COLUMN local_id TEXT`,
		`CREATE INDEX IF NOT EXISTS idx_email_embedding_chunks_scope ON email_embedding_chunks(source_id, account_id, local_id)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity embedding chunk migration might already be applied: %v", err)
		}
	}

	// contacts: enriched contact book built from email headers
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS contacts (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			email        TEXT UNIQUE NOT NULL,
			display_name TEXT NOT NULL DEFAULT '',
			company      TEXT NOT NULL DEFAULT '',
			topics       TEXT NOT NULL DEFAULT '[]',
			notes        TEXT NOT NULL DEFAULT '',
			first_seen   DATETIME NOT NULL,
			last_seen    DATETIME NOT NULL,
			email_count  INTEGER NOT NULL DEFAULT 0,
			sent_count   INTEGER NOT NULL DEFAULT 0,
			carddav_uid  TEXT,
			enriched_at  DATETIME,
			embedding    BLOB
		)
	`); err != nil {
		return err
	}

	if _, err := c.db.Exec(`CREATE INDEX IF NOT EXISTS idx_contacts_last_seen ON contacts(last_seen DESC)`); err != nil {
		return err
	}

	// Keep independent contributions so removing an account cannot leave its
	// recipient names or counters on a shared contact. An empty scope denotes
	// an independently imported address book entry.
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS contact_sources (
			email TEXT NOT NULL,
			account_id TEXT NOT NULL,
			source_id TEXT NOT NULL,
			display_name TEXT NOT NULL,
			first_seen DATETIME NOT NULL,
			last_seen DATETIME NOT NULL,
			email_count INTEGER NOT NULL,
			sent_count INTEGER NOT NULL,
			PRIMARY KEY(email, account_id, source_id)
		)`); err != nil {
		return err
	}

	// custom_categories: stores per-message results from running custom prompts
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS custom_categories (
			message_id    TEXT NOT NULL,
			prompt_id     INTEGER NOT NULL,
			result        TEXT NOT NULL,
			classified_at DATETIME NOT NULL,
			PRIMARY KEY (message_id, prompt_id)
		)
	`); err != nil {
		return err
	}

	// cleanup_rules: automated inbox cleanup rules
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS cleanup_rules (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			name            TEXT NOT NULL,
			source_id       TEXT NOT NULL DEFAULT '',
			account_id      TEXT NOT NULL DEFAULT '',
			match_type      TEXT NOT NULL CHECK(match_type IN ('sender','domain')),
			match_value     TEXT NOT NULL,
			action          TEXT NOT NULL CHECK(action IN ('delete','archive')),
			older_than_days INTEGER NOT NULL DEFAULT 30,
			enabled         INTEGER NOT NULL DEFAULT 1,
			last_run        DATETIME,
			created_at      DATETIME NOT NULL
		)
	`); err != nil {
		return err
	}
	for _, stmt := range []string{
		`ALTER TABLE cleanup_rules ADD COLUMN source_id TEXT NOT NULL DEFAULT ''`,
		`ALTER TABLE cleanup_rules ADD COLUMN account_id TEXT NOT NULL DEFAULT ''`,
		`CREATE INDEX IF NOT EXISTS idx_cleanup_rules_scope ON cleanup_rules(source_id, account_id)`,
	} {
		if _, err := c.db.Exec(stmt); err != nil {
			logger.Debug("source identity cleanup rule migration might already be applied: %v", err)
		}
	}

	// unsubscribed_senders: tracks senders the user has unsubscribed from
	if _, err := c.db.Exec(`
		CREATE TABLE IF NOT EXISTS unsubscribed_senders (
			id              INTEGER PRIMARY KEY AUTOINCREMENT,
			sender          TEXT NOT NULL UNIQUE,
			unsubbed_at     DATETIME NOT NULL,
			method          TEXT NOT NULL DEFAULT '',
			unsubscribe_url TEXT NOT NULL DEFAULT ''
		)
	`); err != nil {
		return err
	}

	if err := c.migrateMemberships(); err != nil {
		return err
	}
	if ftsAvailable {
		if err := c.verifyFTS(ftsNeedsRebuild); err != nil {
			return err
		}
	}
	// Only repair a canonical/copy pair that provably represents the
	// same IMAP membership. Arbitrary provider IDs and UID zero are untouched.
	if _, err = c.db.Exec(`DELETE FROM emails WHERE local_id IN (
 SELECT ordinary.local_id FROM emails copy JOIN emails ordinary
 ON ordinary.local_id='mail:'||copy.source_id||':'||copy.account_id||':'||copy.folder||':'||copy.message_id
 AND ordinary.source_id=copy.source_id AND ordinary.account_id=copy.account_id AND ordinary.folder=copy.folder
 AND ordinary.message_id=copy.message_id AND ordinary.uid=copy.uid AND ordinary.uid_validity=copy.uid_validity
 WHERE copy.local_id GLOB 'imap-copy:*' AND copy.uid>0 AND copy.uid_validity>0
 AND copy.local_id='imap-copy:'||copy.uid_validity||':'||copy.uid||':'||ordinary.local_id)`); err != nil {
		return fmt.Errorf("repair replayed IMAP membership: %w", err)
	}
	_, err = c.db.Exec(`CREATE INDEX IF NOT EXISTS idx_emails_message_id ON emails(message_id);
 CREATE INDEX IF NOT EXISTS idx_emails_mailbox_uid ON emails(folder,uid,source_id,account_id);
 CREATE UNIQUE INDEX IF NOT EXISTS idx_legacy_chunks ON email_embedding_chunks(source_id,account_id,message_id,chunk_index) WHERE local_id IS NULL`)
	return err
}

func (c *Cache) ensureScopedFTSIndex() (bool, error) {
	const createScopedFTS = `
		CREATE VIRTUAL TABLE IF NOT EXISTS emails_fts USING fts5(
			sender, subject, body_text,
			source_id UNINDEXED,
			account_id UNINDEXED,
			local_id UNINDEXED,
			content=emails,
			content_rowid=rowid
		)
	`
	existed, err := c.tableExists("emails_fts")
	if err != nil {
		return false, err
	}
	if _, err := c.db.Exec(createScopedFTS); err != nil {
		return false, err
	}
	cols, err := c.tableColumns("emails_fts")
	if err != nil {
		return false, err
	}
	for _, name := range []string{"source_id", "account_id", "local_id"} {
		if !cols[name] {
			c.dropFTSTriggers()
			if _, err := c.db.Exec(`DROP TABLE IF EXISTS emails_fts`); err != nil {
				return false, err
			}
			if _, err := c.db.Exec(createScopedFTS); err != nil {
				return false, err
			}
			return true, nil
		}
	}
	return !existed, nil
}

func (c *Cache) tableExists(name string) (bool, error) {
	var count int
	if err := c.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type IN ('table', 'view') AND name = ?`, name).Scan(&count); err != nil {
		return false, err
	}
	return count > 0, nil
}

func (c *Cache) tableColumns(name string) (map[string]bool, error) {
	rows, err := c.db.Query(`PRAGMA table_info(` + name + `)`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := make(map[string]bool)
	for rows.Next() {
		var cid int
		var colName, typ string
		var notNull int
		var defaultValue any
		var pk int
		if err := rows.Scan(&cid, &colName, &typ, &notNull, &defaultValue, &pk); err != nil {
			return nil, err
		}
		cols[colName] = true
	}
	return cols, rows.Err()
}

func (c *Cache) dropFTSTriggers() {
	for _, trig := range []string{"emails_ai", "emails_ad", "emails_au"} {
		if _, err := c.db.Exec("DROP TRIGGER IF EXISTS " + trig); err != nil {
			logger.Debug("FTS trigger drop %s: %v", trig, err)
		}
	}
}

func (c *Cache) backfillDraftFolderFlags() error {
	_, err := c.db.Exec(`
		UPDATE emails
		SET is_draft = 1
		WHERE COALESCE(is_draft, 0) = 0
		  AND (
			lower(trim(folder)) IN ('drafts', '[gmail]/drafts', 'inbox.drafts', 'inbox/drafts')
			OR lower(trim(folder)) LIKE '%/drafts'
			OR lower(trim(folder)) LIKE '%.drafts'
		  )
	`)
	return err
}

func (c *Cache) getMetadata(key string) (string, bool, error) {
	var value string
	err := c.db.QueryRow(`SELECT value FROM cache_metadata WHERE key = ?`, key).Scan(&value)
	if err == sql.ErrNoRows {
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	return value, true, nil
}

func (c *Cache) setMetadataTx(tx *sql.Tx, key, value string) error {
	_, err := tx.Exec(
		`INSERT INTO cache_metadata (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().Format(time.RFC3339),
	)
	return err
}

func (c *Cache) setMetadata(key, value string) error {
	_, err := c.db.Exec(
		`INSERT INTO cache_metadata (key, value, updated_at) VALUES (?, ?, ?)
		 ON CONFLICT(key) DO UPDATE SET value = excluded.value, updated_at = excluded.updated_at`,
		key, value, time.Now().Format(time.RFC3339),
	)
	return err
}

// GetMetadata returns a cache metadata value for provider-specific state such as
// sync cursors. The key namespace is owned by callers.
func (c *Cache) GetMetadata(key string) (string, bool, error) {
	return c.getMetadata(key)
}

// SetMetadata stores a cache metadata value for provider-specific state such as
// sync cursors. The key namespace is owned by callers.
func (c *Cache) SetMetadata(key, value string) error {
	return c.setMetadata(key, value)
}

func (c *Cache) hasAnyEmbeddings() (bool, error) {
	queries := []string{
		`SELECT EXISTS(SELECT 1 FROM email_embeddings LIMIT 1)`,
		`SELECT EXISTS(SELECT 1 FROM email_embedding_chunks LIMIT 1)`,
		`SELECT EXISTS(SELECT 1 FROM contacts WHERE embedding IS NOT NULL LIMIT 1)`,
	}
	for _, query := range queries {
		var exists int
		if err := c.db.QueryRow(query).Scan(&exists); err != nil {
			return false, err
		}
		if exists == 1 {
			return true, nil
		}
	}
	return false, nil
}

func (c *Cache) invalidateEmbeddingsTx(tx *sql.Tx, model string) error {
	for _, query := range []string{
		`DELETE FROM email_embeddings`,
		`DELETE FROM email_embedding_chunks`,
		`UPDATE contacts SET embedding = NULL`,
	} {
		if _, err := tx.Exec(query); err != nil {
			return err
		}
	}
	return c.setMetadataTx(tx, cacheMetaEmbeddingModelKey, model)
}

// EnsureEmbeddingModel records the active embedding model in cache metadata.
// When the configured model changes, it invalidates cached email and contact
// embeddings so semantic features can rebuild on a consistent vector space.
func (c *Cache) EnsureEmbeddingModel(model string) (bool, error) {
	model = strings.TrimSpace(model)
	if model == "" {
		return false, nil
	}

	current, found, err := c.getMetadata(cacheMetaEmbeddingModelKey)
	if err != nil {
		return false, err
	}
	if found && current == model {
		return false, nil
	}

	hasEmbeddings, err := c.hasAnyEmbeddings()
	if err != nil {
		return false, err
	}
	if !found {
		if !hasEmbeddings || model == legacyEmbeddingModelDefault {
			return false, c.setMetadata(cacheMetaEmbeddingModelKey, model)
		}
	} else if !hasEmbeddings {
		return false, c.setMetadata(cacheMetaEmbeddingModelKey, model)
	}

	tx, err := c.db.Begin()
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck

	if err := c.invalidateEmbeddingsTx(tx, model); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return true, nil
}

// GetFolderSyncState returns the stored UIDVALIDITY and UIDNEXT for a folder.
// Returns 0, 0, nil when no record exists yet.
func (c *Cache) GetFolderSyncState(folder string) (uidValidity, uidNext uint32, err error) {
	const base = `SELECT uidvalidity, uidnext FROM folder_sync_state WHERE folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	err = c.db.QueryRow(query, args...).Scan(&uidValidity, &uidNext)
	if err == sql.ErrNoRows {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	return uidValidity, uidNext, nil
}

// SetFolderSyncState persists UIDVALIDITY and UIDNEXT for a folder.
func (c *Cache) SetFolderSyncState(folder string, uidValidity, uidNext uint32) error {
	source, account := c.source, c.account
	// Legacy callers without a scoped view can infer a single owner when
	// writing a cursor. Never infer ownership later from the remaining rows.
	if source == "" {
		err := c.db.QueryRow(`SELECT min(source_id),min(account_id) FROM
 (SELECT DISTINCT source_id,account_id FROM emails WHERE folder=? LIMIT 2) HAVING count(*)=1`, folder).Scan(&source, &account)
		if err != nil && err != sql.ErrNoRows {
			return err
		}
	}
	_, err := c.db.Exec(
		`INSERT OR REPLACE INTO folder_sync_state (source_id, account_id,folder, uidvalidity, uidnext, updated_at) VALUES (?, ?, ?, ?,?,?)`,
		models.NormalizeSourceID(source, models.DefaultMailSourceID), models.NormalizeAccountID(account), folder, uidValidity, uidNext, time.Now().Format(time.RFC3339),
	)
	return err
}

// CountEmailsInFolder returns the number of cached email rows for a folder.
func (c *Cache) CountEmailsInFolder(folder string) (int, error) {
	const base = `SELECT COUNT(*) FROM emails WHERE folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	var count int
	err := c.db.QueryRow(query, args...).Scan(&count)
	return count, err
}

// GetCachedUIDsAndMessageIDs returns (message_id, uid) pairs for all rows in a folder.
// Rows with NULL uid are returned with UID=0.
func (c *Cache) GetCachedUIDsAndMessageIDs(folder string) ([]struct {
	MessageID string
	UID       uint32
}, error) {
	const base = `SELECT message_id, COALESCE(uid, 0) FROM emails WHERE folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []struct {
		MessageID string
		UID       uint32
	}
	for rows.Next() {
		var msgID string
		var uid uint32
		if err := rows.Scan(&msgID, &uid); err != nil {
			return nil, err
		}
		result = append(result, struct {
			MessageID string
			UID       uint32
		}{msgID, uid})
	}
	return result, rows.Err()
}

// ClearFolder removes all cached emails for a folder.
// Called when UIDVALIDITY changes and the cache must be rebuilt from scratch.
func (c *Cache) ClearFolder(folder string) error {
	return c.clearGeneration(folder, 0)
}

// DeleteEmailsByUIDs removes cache rows whose UID is in the given slice for a folder.
// No-op if uids is empty.
func (c *Cache) DeleteEmailsByUIDs(folder string, uids []uint32) error {
	if len(uids) == 0 {
		return nil
	}
	encoded, err := json.Marshal(uids)
	if err != nil {
		return err
	}
	const base = `DELETE FROM emails WHERE uid IN (SELECT value FROM json_each(?)) AND folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	_, err = c.db.Exec(query, append([]any{string(encoded)}, args...)...)
	return err
}

// DeleteEmailsByMessageIDs removes cache rows whose message IDs are in the given slice for a folder.
// No-op if messageIDs is empty.
func (c *Cache) DeleteEmailsByMessageIDs(folder string, messageIDs []string) error {
	if len(messageIDs) == 0 {
		return nil
	}
	encoded, err := json.Marshal(messageIDs)
	if err != nil {
		return err
	}
	const base = `DELETE FROM emails WHERE message_id IN (SELECT value FROM json_each(?)) AND folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	_, err = c.db.Exec(query, append([]any{string(encoded)}, args...)...)
	return err
}

// DeleteEmailByLocalID removes one source-scoped cache row by its provider-backed
// Herald local ID. It is a no-op for an empty local ID.
func (c *Cache) DeleteEmailByLocalID(localID string) error {
	localID = strings.TrimSpace(localID)
	if localID == "" {
		return nil
	}
	_, err := c.db.Exec(`DELETE FROM emails WHERE local_id = ?`, localID)
	return err
}

// SetClassification stores or updates an AI classification for a message
func (c *Cache) SetClassification(messageID, category string) error {
	return c.SetClassificationByRef(c.legacyMessageRef(messageID), category)
}

// SetClassificationByRef stores or updates an AI classification with scoped identity.
func (c *Cache) SetClassificationByRef(ref models.MessageRef, category string) error {
	if strings.TrimSpace(ref.MessageID) == "" && strings.TrimSpace(ref.LocalID) != "" {
		if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
			ref = parsed
		}
	}
	ref = ref.WithDefaults()
	_, err := c.db.Exec(
		`INSERT OR REPLACE INTO email_classifications (message_id, source_id, account_id, local_id, category, classified_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		ref.MessageID, string(ref.SourceID), string(ref.AccountID), ref.LocalID, category, time.Now().Format(time.RFC3339),
	)
	return err
}

func (c *Cache) GetClassifications(folder string) (map[string]string, error) {
	return c.classifications(folder, true)
}

// MembershipClassifications returns one category per local ID without RFC aliases.
func (c *Cache) MembershipClassifications(folder string) (map[string]string, error) {
	return c.classifications(folder, false)
}

func (c *Cache) classifications(folder string, aliases bool) (map[string]string, error) {
	rows, err := c.db.Query(`
		SELECT e.message_id, e.local_id, ec.category, (SELECT count(*) FROM emails copies WHERE copies.message_id=e.message_id AND copies.folder=e.folder)
		FROM email_classifications ec
		JOIN emails e ON ec.source_id=e.source_id AND ec.account_id=e.account_id AND ec.message_id=e.message_id
		 AND (ec.local_id=e.local_id OR ((ec.local_id IS NULL OR ec.local_id='mail:'||e.source_id||':'||e.account_id||'::'||e.message_id)
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)
 AND NOT EXISTS (SELECT 1 FROM email_classifications exact WHERE exact.local_id=e.local_id)))
		WHERE e.folder = ?`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[string]string)
	for rows.Next() {
		var id, localID, cat string
		var n int
		if err := rows.Scan(&id, &localID, &cat, &n); err != nil {
			return nil, err
		}
		if aliases && n == 1 {
			result[id] = cat
		}
		if strings.TrimSpace(localID) != "" {
			result[localID] = cat
		}
	}
	return result, rows.Err()
}

// GetUnclassifiedIDs returns message IDs in a folder that have no classification yet
func (c *Cache) GetUnclassifiedIDs(folder string) ([]string, error) {
	rows, err := c.db.Query(`
		SELECT e.message_id
		FROM emails e
		LEFT JOIN email_classifications ec ON ec.source_id=e.source_id AND ec.account_id=e.account_id AND ec.message_id=e.message_id
		 AND (ec.local_id=e.local_id OR ((ec.local_id IS NULL OR ec.local_id='mail:'||e.source_id||':'||e.account_id||'::'||e.message_id)
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)
 AND NOT EXISTS (SELECT 1 FROM email_classifications exact WHERE exact.local_id=e.local_id)))
		WHERE e.folder = ? AND ec.message_id IS NULL
		ORDER BY e.date DESC`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// GetCachedIDs returns all cached message IDs for a folder
func (c *Cache) GetCachedIDs(folder string) (map[string]bool, error) {
	const base = `SELECT message_id FROM emails WHERE folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	ids := make(map[string]bool)
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids[id] = true
	}

	return ids, rows.Err()
}

func normalizeEmailScope(email *models.EmailData) *models.EmailData {
	if email == nil {
		return nil
	}
	ref := email.MessageRef()
	email.SourceID = ref.SourceID
	email.AccountID = ref.AccountID
	email.LocalID = ref.LocalID
	email.UIDValidity = ref.UIDValidity
	return email
}

const upsertEmail = `
 INSERT INTO emails
 (message_id, uid, uid_validity, source_id, account_id, local_id, sender, subject, in_reply_to, references_header, provider_thread_id, date, size, has_attachments, folder, last_updated, is_read, is_starred, is_draft)
 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
 ON CONFLICT(local_id) DO UPDATE SET
   message_id=excluded.message_id, uid=excluded.uid, uid_validity=excluded.uid_validity,
   sender=excluded.sender, subject=excluded.subject, in_reply_to=excluded.in_reply_to,
   references_header=excluded.references_header, provider_thread_id=excluded.provider_thread_id,
   date=excluded.date, size=excluded.size, has_attachments=excluded.has_attachments,
   last_updated=excluded.last_updated, is_read=excluded.is_read, is_starred=excluded.is_starred, is_draft=excluded.is_draft
 WHERE emails.source_id=excluded.source_id AND emails.account_id=excluded.account_id AND emails.folder=excluded.folder
   AND (emails.uid_validity=0 OR emails.uid_validity<>excluded.uid_validity OR COALESCE(emails.uid,0)=0 OR emails.uid=excluded.uid)`

func (c *Cache) CacheEmail(email *models.EmailData) error {
	return c.BatchCacheEmails([]*models.EmailData{email})
}

// BatchCacheEmails preserves cached bodies and FTS rowids on metadata refresh.
func (c *Cache) BatchCacheEmails(emails []*models.EmailData) error {
	if len(emails) == 0 {
		return nil
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(upsertEmail)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().Format(time.RFC3339)
	for _, email := range emails {
		ref, err := preserveCopy(tx, email.MessageRef())
		if err != nil {
			return err
		}
		write := func() (int64, error) {
			result, err := stmt.Exec(email.MessageID, email.UID, ref.UIDValidity, ref.SourceID, ref.AccountID, ref.LocalID, email.Sender, email.Subject,
				email.InReplyTo, email.References, email.ProviderThreadID, email.Date.Format(time.RFC3339), email.Size, email.HasAttachments,
				email.Folder, now, email.IsRead, email.IsStarred, email.IsDraft)
			if err != nil {
				return 0, err
			}
			return result.RowsAffected()
		}
		n, err := write()
		// Preserve the historical local ID for the first copy. Some IMAP
		// mailboxes have additional copies with the same RFC Message-ID.
		if err == nil && n == 0 && ref.UID != 0 && ref.UIDValidity != 0 {
			ref.LocalID = ref.IMAPCopyID()
			n, err = write()
		}
		if err != nil {
			return fmt.Errorf("cache email: %w", err)
		}
		if n != 1 {
			return fmt.Errorf("conflicting mailbox identity")
		}
		email.SourceID, email.AccountID, email.LocalID = ref.SourceID, ref.AccountID, ref.LocalID
	}
	return tx.Commit()
}

// Compatibility calls without a mailbox select at most one row, in the
// same order as GetEmailByID. Never broadcast a mutation to every copy.
const preferredEmail = `rowid=(SELECT rowid FROM emails WHERE message_id=? ORDER BY folder='INBOX' DESC,local_id LIMIT 1)`

// MarkRead marks an email as read in the cache
func (c *Cache) MarkRead(messageID string) error {
	_, err := c.db.Exec(`UPDATE emails SET is_read=1 WHERE `+preferredEmail, messageID)
	return err
}

// MarkUnread marks an email as unread in the cache
func (c *Cache) MarkUnread(messageID string) error {
	_, err := c.db.Exec(`UPDATE emails SET is_read=0 WHERE `+preferredEmail, messageID)
	return err
}

// UpdateStarred sets or clears the starred flag for an email in the cache.
func (c *Cache) UpdateStarred(messageID string, starred bool) error {
	val := 0
	if starred {
		val = 1
	}
	_, err := c.db.Exec(`UPDATE emails SET is_starred=? WHERE `+preferredEmail, val, messageID)
	return err
}

// EmailFlagState is the authoritative IMAP flag state for one cached UID.
type EmailFlagState struct {
	UID       uint32
	IsRead    bool
	IsStarred bool
	IsDraft   bool
}

// BatchUpdateEmailFlagsByUID refreshes cached message flags from IMAP during
// reconcile without refetching envelopes.
func (c *Cache) BatchUpdateEmailFlagsByUID(folder string, states []EmailFlagState) error {
	const base = `UPDATE emails SET is_read=?, is_starred=?, is_draft=? WHERE uid=? AND (is_read<>?1 OR is_starred<>?2 OR is_draft<>?3) AND folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	if len(states) == 0 {
		return nil
	}
	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("BatchUpdateEmailFlagsByUID: begin tx: %w", err)
	}
	stmt, err := tx.Prepare(query)
	if err != nil {
		_ = tx.Rollback()
		return fmt.Errorf("BatchUpdateEmailFlagsByUID: prepare: %w", err)
	}
	defer stmt.Close()

	for _, state := range states {
		if _, err := stmt.Exec(append([]any{boolToInt(state.IsRead), boolToInt(state.IsStarred), boolToInt(state.IsDraft), state.UID}, args...)...); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("BatchUpdateEmailFlagsByUID: uid %d: %w", state.UID, err)
		}
	}
	return tx.Commit()
}

// GetBodyText returns the cached plain-text body for a message
func (c *Cache) GetBodyText(messageID string) (string, error) {
	return c.GetBodyTextByRef(models.MessageRef{MessageID: messageID})
}

// GetBodyTextByRef never falls back to another mailbox after a scoped miss.
func (c *Cache) GetBodyTextByRef(ref models.MessageRef) (string, error) {
	if ref.LocalID == "" {
		email, err := c.GetEmailByRef(ref)
		if err != nil {
			return "", err
		}
		ref = email.MessageRef()
	}
	var text sql.NullString
	err := c.db.QueryRow(`SELECT body_text FROM emails WHERE local_id=?`, ref.LocalID).Scan(&text)

	if err != nil {
		return "", err
	}
	if text.Valid && strings.TrimSpace(text.String) != "" {
		return text.String, nil
	}
	preview, err := c.GetPreviewBodyByRef(ref)
	if err != nil || preview == nil {
		return "", err
	}
	return preview.TextPlain, nil
}

// CachePreviewBody stores the preview body using the configured offline-cache
// policy. Lightweight caches keep text, headers, and attachment metadata only.
func (c *Cache) CachePreviewBody(messageID string, body *models.EmailBody, policy string) error {
	return c.CachePreviewBodyByRef(c.legacyMessageRef(messageID), body, policy)
}

// CachePreviewBodyByRef stores a scoped preview body using the configured
// offline-cache policy and mailbox identity.
func (c *Cache) CachePreviewBodyByRef(ref models.MessageRef, body *models.EmailBody, policy string) error {
	if strings.TrimSpace(ref.MessageID) == "" && body != nil && strings.TrimSpace(body.MessageID) != "" {
		ref.MessageID = body.MessageID
	}
	if strings.TrimSpace(ref.MessageID) == "" || body == nil {
		return nil
	}
	ref = ref.WithDefaults()
	policy = normalizePreviewStoragePolicy(policy)
	cached := previewBodyForPolicy(body, policy)
	inlineJSON, err := json.Marshal(cached.InlineImages)
	if err != nil {
		return fmt.Errorf("marshal inline preview images: %w", err)
	}
	attachmentsJSON, err := json.Marshal(cached.Attachments)
	if err != nil {
		return fmt.Errorf("marshal preview attachments: %w", err)
	}
	invitationsJSON, err := json.Marshal(cached.CalendarInvitations)
	if err != nil {
		return fmt.Errorf("marshal preview calendar invitations: %w", err)
	}
	_, err = c.db.Exec(`
		INSERT OR REPLACE INTO email_preview_bodies
		(message_id, source_id, account_id, local_id, uid_validity,
		 from_addr, to_addr, cc, bcc, subject, text_plain, text_html, is_from_html,
		 list_id, list_unsubscribe, list_unsubscribe_post, inline_images_json, attachments_json, calendar_invitations_json, cached_at,
		 cache_policy, invalidated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, NULL)
	`,
		ref.MessageID,
		string(ref.SourceID),
		string(ref.AccountID),
		ref.LocalID,
		ref.UIDValidity,
		cached.From,
		cached.To,
		cached.CC,
		cached.BCC,
		cached.Subject,
		cached.TextPlain,
		cached.TextHTML,
		boolToInt(cached.IsFromHTML),
		cached.ListID,
		cached.ListUnsubscribe,
		cached.ListUnsubscribePost,
		string(inlineJSON),
		string(attachmentsJSON),
		string(invitationsJSON),
		time.Now().Format(time.RFC3339),
		policy,
	)
	return err
}

// PutMessageBodyByRef stores a scoped full-body cache row. Only rows persisted
// with preserve_all are eligible for full-body reads.
func (c *Cache) PutMessageBodyByRef(ref models.MessageRef, body *models.EmailBody, policy string) error {
	if err := c.CachePreviewBodyByRef(ref, body, policy); err != nil {
		return err
	}
	if body != nil && strings.TrimSpace(ref.MessageID) != "" && strings.TrimSpace(body.TextPlain) != "" {
		if err := c.CacheBodyTextByRef(ref, body.TextPlain); err != nil {
			return err
		}
	}
	return nil
}

// GetPreviewBody returns a cached preview body, or nil when the message has not
// been cached for preview yet.
func (c *Cache) GetPreviewBody(messageID string) (*models.EmailBody, error) {
	return c.GetPreviewBodyByRef(c.legacyMessageRef(messageID))
}

// GetPreviewBodyByRef returns a scoped cached preview body, or nil when the
// preview is absent or has been invalidated.
func (c *Cache) GetPreviewBodyByRef(ref models.MessageRef) (*models.EmailBody, error) {
	body, _, err := c.getPreviewBodyByRef(ref)
	return body, err
}

// GetMessageBodyByRef returns a scoped cached full body only when the row was
// stored under preserve_all. Rows cached under lighter preview policies remain
// previews and are treated as a full-body miss.
func (c *Cache) GetMessageBodyByRef(ref models.MessageRef) (*models.EmailBody, error) {
	body, policy, err := c.getPreviewBodyByRef(ref)
	if err != nil || body == nil {
		return body, err
	}
	if normalizePreviewStoragePolicy(policy) != "preserve_all" {
		return nil, nil
	}
	return body, nil
}

func (c *Cache) getPreviewBodyByRef(ref models.MessageRef) (*models.EmailBody, string, error) {
	ref = ref.WithDefaults()
	if strings.TrimSpace(ref.MessageID) == "" && strings.TrimSpace(ref.LocalID) == "" {
		return nil, "", nil
	}
	var body models.EmailBody
	var isFromHTML int
	var messageID, inlineJSON, attachmentsJSON, invitationsJSON, policy string
	err := c.db.QueryRow(`
		SELECT message_id, from_addr, to_addr, cc, bcc, subject, text_plain, text_html, is_from_html,
		       list_id, list_unsubscribe, list_unsubscribe_post, inline_images_json, attachments_json, calendar_invitations_json, cache_policy
		FROM email_preview_bodies
		WHERE invalidated_at IS NULL AND (?=0 OR uid_validity=?)
		  AND (
		    (local_id = ? AND local_id <> '')
		    OR (source_id=? AND account_id=? AND message_id=? AND
 (local_id IS NULL OR local_id='mail:'||source_id||':'||account_id||'::'||message_id))
		  )
		ORDER BY CASE WHEN local_id = ? AND local_id <> '' THEN 0 ELSE 1 END
		LIMIT 1
	`, ref.UIDValidity, ref.UIDValidity, ref.LocalID, ref.SourceID, ref.AccountID, ref.MessageID, ref.LocalID).Scan(
		&messageID,
		&body.From,
		&body.To,
		&body.CC,
		&body.BCC,
		&body.Subject,
		&body.TextPlain,
		&body.TextHTML,
		&isFromHTML,
		&body.ListID,
		&body.ListUnsubscribe,
		&body.ListUnsubscribePost,
		&inlineJSON,
		&attachmentsJSON,
		&invitationsJSON,
		&policy,
	)
	if err == sql.ErrNoRows {
		return nil, "", nil
	}
	if err != nil {
		return nil, "", err
	}
	body.MessageID = messageID
	body.IsFromHTML = isFromHTML != 0
	if strings.TrimSpace(inlineJSON) != "" {
		if err := json.Unmarshal([]byte(inlineJSON), &body.InlineImages); err != nil {
			return nil, "", fmt.Errorf("unmarshal inline preview images: %w", err)
		}
	}
	if strings.TrimSpace(attachmentsJSON) != "" {
		if err := json.Unmarshal([]byte(attachmentsJSON), &body.Attachments); err != nil {
			return nil, "", fmt.Errorf("unmarshal preview attachments: %w", err)
		}
	}
	if strings.TrimSpace(invitationsJSON) != "" {
		if err := json.Unmarshal([]byte(invitationsJSON), &body.CalendarInvitations); err != nil {
			return nil, "", fmt.Errorf("unmarshal preview calendar invitations: %w", err)
		}
	}
	return &body, policy, nil
}

// InvalidatePreviewByRef marks a scoped preview/full-body cache row stale
// without deleting it, so background refreshes can make future reads fast again.
func (c *Cache) InvalidatePreviewByRef(ref models.MessageRef) error {
	ref = ref.WithDefaults()
	now := time.Now().Format(time.RFC3339)
	if strings.TrimSpace(ref.LocalID) != "" {
		if _, err := c.db.Exec(`UPDATE email_preview_bodies SET invalidated_at=? WHERE local_id=?`, now, ref.LocalID); err != nil {
			return err
		}
	}
	if strings.TrimSpace(ref.MessageID) != "" {
		if _, err := c.db.Exec(`UPDATE email_preview_bodies SET invalidated_at=? WHERE source_id=? AND account_id=? AND message_id=? AND (local_id IS NULL OR local_id='mail:'||source_id||':'||account_id||'::'||message_id)`, now, ref.SourceID, ref.AccountID, ref.MessageID); err != nil {
			return err
		}
	}
	return nil
}

// InvalidateMessageByRef marks the full message body stale and clears indexed
// body text so future foreground reads must refresh or replay a valid cache row.
func (c *Cache) InvalidateMessageByRef(ref models.MessageRef) error {
	ref = ref.WithDefaults()
	if err := c.InvalidatePreviewByRef(ref); err != nil {
		return err
	}
	if strings.TrimSpace(ref.LocalID) != "" {
		if _, err := c.db.Exec(`UPDATE emails SET body_text='' WHERE local_id=?`, ref.LocalID); err != nil {
			return err
		}
	}
	return nil
}

// EstimatePreviewCacheStorageForPolicy summarizes binary preview-cache bytes
// that would be removed by applying the given offline-cache policy.
func (c *Cache) EstimatePreviewCacheStorageForPolicy(policy string) (models.PreviewCacheStorageEstimate, error) {
	policy = normalizePreviewStoragePolicy(policy)
	estimate := models.PreviewCacheStorageEstimate{Policy: policy}

	rows, err := c.db.Query(`
		SELECT message_id, inline_images_json, attachments_json
		FROM email_preview_bodies
	`)
	if err != nil {
		return estimate, err
	}
	defer rows.Close()

	for rows.Next() {
		var messageID, inlineJSON, attachmentsJSON string
		if err := rows.Scan(&messageID, &inlineJSON, &attachmentsJSON); err != nil {
			return estimate, err
		}
		estimate.RowsScanned++

		var images []models.InlineImage
		if strings.TrimSpace(inlineJSON) != "" {
			if err := json.Unmarshal([]byte(inlineJSON), &images); err != nil {
				return estimate, fmt.Errorf("unmarshal inline preview images for %s: %w", messageID, err)
			}
		}
		var attachments []models.Attachment
		if strings.TrimSpace(attachmentsJSON) != "" {
			if err := json.Unmarshal([]byte(attachmentsJSON), &attachments); err != nil {
				return estimate, fmt.Errorf("unmarshal preview attachments for %s: %w", messageID, err)
			}
		}

		inlineBytes := inlineImageBytes(images)
		attachmentBytes := attachmentPayloadBytes(attachments)
		reclaimableInline := reclaimableInlineImageBytes(images, policy)
		reclaimableAttachments := reclaimableAttachmentBytes(attachments, policy)

		estimate.InlineImageBytes += inlineBytes
		estimate.AttachmentBytes += attachmentBytes
		estimate.CurrentBytes += inlineBytes + attachmentBytes
		estimate.ReclaimableInlineImageBytes += reclaimableInline
		estimate.ReclaimableAttachmentBytes += reclaimableAttachments
		if reclaimableInline+reclaimableAttachments > 0 {
			estimate.RowsReclaimable++
		}
	}
	if err := rows.Err(); err != nil {
		return estimate, err
	}

	estimate.ReclaimableBytes = estimate.ReclaimableInlineImageBytes + estimate.ReclaimableAttachmentBytes
	estimate.EstimatedAfterBytes = estimate.CurrentBytes - estimate.ReclaimableBytes
	if estimate.EstimatedAfterBytes < 0 {
		estimate.EstimatedAfterBytes = 0
	}
	return estimate, nil
}

// ReclaimPreviewCacheStorageForPolicy applies the selected policy to cached
// preview rows and then runs SQLite VACUUM as best-effort file compaction.
func (c *Cache) ReclaimPreviewCacheStorageForPolicy(policy string) (models.PreviewCacheReclaimResult, error) {
	policy = normalizePreviewStoragePolicy(policy)
	estimate, err := c.EstimatePreviewCacheStorageForPolicy(policy)
	if err != nil {
		return models.PreviewCacheReclaimResult{}, err
	}
	pruneResult, err := c.PrunePreviewBodiesForPolicy(policy)
	if err != nil {
		return models.PreviewCacheReclaimResult{Estimate: estimate}, err
	}
	result := models.PreviewCacheReclaimResult{
		Estimate:    estimate,
		PruneResult: pruneResult,
	}
	if _, err := c.db.Exec(`VACUUM`); err != nil {
		result.CompactionError = err.Error()
		return result, nil
	}
	result.Compacted = true
	return result, nil
}

// PrunePreviewBodiesForPolicy rewrites cached preview rows so they match the
// target offline-cache policy. It never removes text, headers, or attachment
// metadata; only binary payloads disallowed by the selected policy are pruned.
func (c *Cache) PrunePreviewBodiesForPolicy(policy string) (models.PreviewCachePruneResult, error) {
	policy = normalizePreviewStoragePolicy(policy)
	var result models.PreviewCachePruneResult
	if policy == "preserve_all" {
		return result, nil
	}

	rows, err := c.db.Query(`
		SELECT rowid, inline_images_json, attachments_json
		FROM email_preview_bodies
	`)
	if err != nil {
		return result, err
	}
	defer rows.Close()

	type previewPruneUpdate struct {
		messageID       string
		inlineJSON      string
		attachmentsJSON string
	}
	var updates []previewPruneUpdate
	for rows.Next() {
		var messageID, inlineJSON, attachmentsJSON string
		if err := rows.Scan(&messageID, &inlineJSON, &attachmentsJSON); err != nil {
			return result, err
		}
		result.RowsScanned++

		var images []models.InlineImage
		if strings.TrimSpace(inlineJSON) != "" {
			if err := json.Unmarshal([]byte(inlineJSON), &images); err != nil {
				return result, fmt.Errorf("unmarshal inline preview images for %s: %w", messageID, err)
			}
		}
		var attachments []models.Attachment
		if strings.TrimSpace(attachmentsJSON) != "" {
			if err := json.Unmarshal([]byte(attachmentsJSON), &attachments); err != nil {
				return result, fmt.Errorf("unmarshal preview attachments for %s: %w", messageID, err)
			}
		}

		prunedImages, inlineBytesRemoved, imagesChanged := pruneInlineImagesForPolicy(images, policy)
		prunedAttachments, attachmentBytesRemoved, attachmentsChanged := pruneAttachmentsForPolicy(attachments, policy)
		if !imagesChanged && !attachmentsChanged {
			continue
		}

		nextInlineJSON, err := json.Marshal(prunedImages)
		if err != nil {
			return result, fmt.Errorf("marshal pruned inline preview images for %s: %w", messageID, err)
		}
		nextAttachmentsJSON, err := json.Marshal(prunedAttachments)
		if err != nil {
			return result, fmt.Errorf("marshal pruned preview attachments for %s: %w", messageID, err)
		}
		updates = append(updates, previewPruneUpdate{
			messageID:       messageID,
			inlineJSON:      string(nextInlineJSON),
			attachmentsJSON: string(nextAttachmentsJSON),
		})
		result.RowsChanged++
		result.InlineImageBytesRemoved += inlineBytesRemoved
		result.AttachmentBytesRemoved += attachmentBytesRemoved
	}
	if err := rows.Err(); err != nil {
		return result, err
	}
	if len(updates) == 0 {
		return result, nil
	}

	tx, err := c.db.Begin()
	if err != nil {
		return result, err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()
	stmt, err := tx.Prepare(`
		UPDATE email_preview_bodies
		SET inline_images_json=?, attachments_json=?, cached_at=?, cache_policy=?
		WHERE rowid=?
	`)
	if err != nil {
		return result, err
	}
	defer stmt.Close()
	now := time.Now().Format(time.RFC3339)
	for _, update := range updates {
		if _, err := stmt.Exec(update.inlineJSON, update.attachmentsJSON, now, policy, update.messageID); err != nil {
			return result, err
		}
	}
	if err := tx.Commit(); err != nil {
		return result, err
	}
	tx = nil
	return result, nil
}

func previewBodyForPolicy(body *models.EmailBody, policy string) *models.EmailBody {
	policy = normalizePreviewStoragePolicy(policy)
	cached := *body
	cached.InlineImages = cloneInlineImagesForPolicy(body.InlineImages, policy)
	cached.Attachments = cloneAttachmentsForPolicy(body.Attachments, policy)
	cached.CalendarInvitations = cloneCalendarInvitations(body.CalendarInvitations)
	return &cached
}

func normalizePreviewStoragePolicy(policy string) string {
	switch strings.TrimSpace(policy) {
	case "lightweight":
		return "lightweight"
	case "no_attachments":
		return "no_attachments"
	case "preserve_all":
		return "preserve_all"
	default:
		return "no_attachments"
	}
}

func cloneInlineImagesForPolicy(images []models.InlineImage, policy string) []models.InlineImage {
	if policy == "lightweight" || len(images) == 0 {
		return nil
	}
	cloned := make([]models.InlineImage, len(images))
	for i, image := range images {
		cloned[i] = image
		if image.Data != nil {
			cloned[i].Data = append([]byte(nil), image.Data...)
		}
	}
	return cloned
}

func cloneAttachmentsForPolicy(attachments []models.Attachment, policy string) []models.Attachment {
	if len(attachments) == 0 {
		return nil
	}
	cloned := make([]models.Attachment, len(attachments))
	for i, attachment := range attachments {
		cloned[i] = attachment
		switch policy {
		case "preserve_all":
			if attachment.Data != nil {
				cloned[i].Data = append([]byte(nil), attachment.Data...)
			}
		default:
			cloned[i].Data = nil
		}
	}
	return cloned
}

func cloneCalendarInvitations(invitations []models.CalendarInvitationPart) []models.CalendarInvitationPart {
	if len(invitations) == 0 {
		return nil
	}
	cloned := make([]models.CalendarInvitationPart, len(invitations))
	copy(cloned, invitations)
	return cloned
}

func pruneInlineImagesForPolicy(images []models.InlineImage, policy string) ([]models.InlineImage, int64, bool) {
	if policy != "lightweight" || len(images) == 0 {
		return images, 0, false
	}
	var removed int64
	for _, image := range images {
		removed += int64(len(image.Data))
	}
	return nil, removed, true
}

func pruneAttachmentsForPolicy(attachments []models.Attachment, policy string) ([]models.Attachment, int64, bool) {
	if policy == "preserve_all" || len(attachments) == 0 {
		return attachments, 0, false
	}
	cloned := make([]models.Attachment, len(attachments))
	var removed int64
	changed := false
	for i, attachment := range attachments {
		cloned[i] = attachment
		if attachment.Data != nil {
			removed += int64(len(attachment.Data))
			cloned[i].Data = nil
			changed = true
		}
	}
	return cloned, removed, changed
}

func inlineImageBytes(images []models.InlineImage) int64 {
	var total int64
	for _, image := range images {
		total += int64(len(image.Data))
	}
	return total
}

func attachmentPayloadBytes(attachments []models.Attachment) int64 {
	var total int64
	for _, attachment := range attachments {
		total += int64(len(attachment.Data))
	}
	return total
}

func reclaimableInlineImageBytes(images []models.InlineImage, policy string) int64 {
	if policy != "lightweight" {
		return 0
	}
	return inlineImageBytes(images)
}

func reclaimableAttachmentBytes(attachments []models.Attachment, policy string) int64 {
	if policy == "preserve_all" {
		return 0
	}
	return attachmentPayloadBytes(attachments)
}

// GetUnreadEmails returns unread emails in a folder, newest first
func (c *Cache) GetUnreadEmails(folder string, limit int) ([]*models.EmailData, error) {
	q := `SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, is_read, COALESCE(is_starred,0), COALESCE(is_draft,0)
	      FROM emails WHERE folder=? AND is_read=0 ORDER BY date DESC`
	args := []interface{}{folder}
	if limit > 0 {
		q += ` LIMIT ?`
		args = append(args, limit)
	}
	rows, err := c.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEmailRowsWithRead(rows, folder)
}

// SearchByDate returns emails in a folder within an optional date range
func (c *Cache) SearchByDate(folder string, after, before time.Time) ([]*models.EmailData, error) {
	conds := []string{"folder=?"}
	args := []interface{}{folder}
	if !after.IsZero() {
		conds = append(conds, "date >= ?")
		args = append(args, after.Format(time.RFC3339))
	}
	if !before.IsZero() {
		conds = append(conds, "date <= ?")
		args = append(args, before.Format(time.RFC3339))
	}
	where := strings.Join(conds, " AND ")
	rows, err := c.db.Query(`SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, is_read, COALESCE(is_starred,0), COALESCE(is_draft,0)
	                          FROM emails WHERE `+where+` ORDER BY date DESC LIMIT 200`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEmailRowsWithRead(rows, folder)
}

// SearchBySender returns emails matching a sender prefix/exact, optionally scoped to a folder
func (c *Cache) SearchBySender(sender, folder string) ([]*models.EmailData, error) {
	like := "%" + escapeLike(sender) + "%"
	var rows *sql.Rows
	var err error
	if folder == "" {
		rows, err = c.db.Query(`SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, is_read, folder, COALESCE(is_starred,0), COALESCE(is_draft,0)
		                         FROM emails WHERE sender LIKE ? ESCAPE '\' ORDER BY date DESC LIMIT 200`, like)
	} else {
		rows, err = c.db.Query(`SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, is_read, folder, COALESCE(is_starred,0), COALESCE(is_draft,0)
		                         FROM emails WHERE folder=? AND sender LIKE ? ESCAPE '\' ORDER BY date DESC LIMIT 200`, folder, like)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var emails []*models.EmailData
	for rows.Next() {
		var msgID, sndr, subj, fldr string
		var uid uint32
		var date time.Time
		var size, hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(&msgID, &uid, &sndr, &subj, &date, &size, &hasAtt, &isRead, &fldr, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			MessageID:      msgID,
			UID:            uid,
			Sender:         sndr,
			Subject:        subj,
			Date:           date,
			Size:           size,
			HasAttachments: hasAtt == 1,
			IsRead:         isRead == 1,
			IsStarred:      isStarred == 1,
			IsDraft:        isDraft == 1,
			Folder:         fldr,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

// UpdateUnsubscribeHeaders stores List-Unsubscribe headers for a message
func (c *Cache) UpdateUnsubscribeHeaders(messageID, listUnsub, listUnsubPost string) error {
	_, err := c.db.Exec(`UPDATE emails SET list_unsubscribe=?, list_unsubscribe_post=? WHERE `+preferredEmail,
		listUnsub, listUnsubPost, messageID)
	return err
}

// GetUnsubscribeHeaders returns the List-Unsubscribe headers for a message
func (c *Cache) GetUnsubscribeHeaders(messageID string) (listUnsub, listUnsubPost string, err error) {
	var u, p sql.NullString
	err = c.db.QueryRow(`SELECT list_unsubscribe, list_unsubscribe_post FROM emails WHERE `+preferredEmail, messageID).Scan(&u, &p)
	if err != nil {
		return "", "", err
	}
	if u.Valid {
		listUnsub = u.String
	}
	if p.Valid {
		listUnsubPost = p.String
	}
	return listUnsub, listUnsubPost, nil
}

// scanEmailRowsWithRead scans rows with is_read, is_starred, and is_draft columns (no folder column; folder passed separately)
func scanEmailRowsWithRead(rows *sql.Rows, folder string) ([]*models.EmailData, error) {
	var emails []*models.EmailData
	for rows.Next() {
		var msgID, sender, subject string
		var uid uint32
		var date time.Time
		var size, hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(&msgID, &uid, &sender, &subject, &date, &size, &hasAtt, &isRead, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			MessageID:      msgID,
			UID:            uid,
			Sender:         sender,
			Subject:        subject,
			Date:           date,
			Size:           size,
			HasAttachments: hasAtt == 1,
			IsRead:         isRead == 1,
			IsStarred:      isStarred == 1,
			IsDraft:        isDraft == 1,
			Folder:         folder,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

// GetAllEmails retrieves all cached emails for a folder
func (c *Cache) GetAllEmails(folder string, groupByDomain bool) (map[string][]*models.EmailData, error) {
	emails, err := c.GetEmailsSortedByDate(folder)
	if err != nil {
		return nil, err
	}
	grouped := make(map[string][]*models.EmailData)
	for _, email := range emails {
		key := email.Sender
		if groupByDomain {
			key = extractDomain(key)
		}
		grouped[key] = append(grouped[key], email)
	}
	return grouped, nil
}

// DeleteSenderEmails removes all emails from a specific sender
func (c *Cache) DeleteSenderEmails(sender, folder string) error {
	const base = `DELETE FROM emails WHERE sender = ? AND folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	_, err := c.db.Exec(query, append([]any{sender}, args...)...)
	return err
}

// DeleteEmail removes a specific email by message ID
func (c *Cache) DeleteEmail(messageID string) error {
	query := "DELETE FROM emails WHERE " + preferredEmail
	_, err := c.db.Exec(query, messageID)
	return err
}

// DeleteDomainEmails removes all emails from a specific domain (including subdomains).
// e.g. domain "example.com" deletes sender "user@example.com" and "user@mail.example.com".
func (c *Cache) DeleteDomainEmails(domain, folder string) error {
	const base = `DELETE FROM emails WHERE (sender LIKE ? OR sender LIKE ?) AND folder = ?`
	query, args := c.mailbox(folder, base, base+accountFilter)
	exact := "%@" + domain
	subdomain := "%@%." + domain
	_, err := c.db.Exec(query, append([]any{exact, subdomain}, args...)...)
	return err
}

// extractDomain extracts the second-level domain from an email address
func extractDomain(emailAddress string) string {
	// Simple domain extraction - can be enhanced with more sophisticated logic
	if emailAddress == "" {
		return emailAddress
	}

	// Find the @ symbol
	atIndex := -1
	for i, char := range emailAddress {
		if char == '@' {
			atIndex = i
			break
		}
	}

	if atIndex == -1 {
		return emailAddress
	}

	// Extract domain part
	domain := emailAddress[atIndex+1:]

	// Split domain into parts
	parts := []string{}
	current := ""
	for _, char := range domain {
		if char == '.' {
			if current != "" {
				parts = append(parts, current)
				current = ""
			}
		} else {
			current += string(char)
		}
	}
	if current != "" {
		parts = append(parts, current)
	}

	// Handle special cases like co.uk, com.au, etc.
	if len(parts) > 2 {
		secondLevel := parts[len(parts)-2]
		if secondLevel == "co" || secondLevel == "com" || secondLevel == "org" ||
			secondLevel == "gov" || secondLevel == "edu" || secondLevel == "net" {
			if len(parts) >= 3 {
				return parts[len(parts)-3] + "." + parts[len(parts)-2] + "." + parts[len(parts)-1]
			}
		}
	}

	if len(parts) >= 2 {
		return parts[len(parts)-2] + "." + parts[len(parts)-1]
	}

	return domain
}

// GetNewestCachedDate returns the date of the newest cached email in a folder
func (c *Cache) GetNewestCachedDate(folder string) (time.Time, error) {
	query := `SELECT MAX(date) FROM emails WHERE folder = ?`

	// MAX() always returns a single row; use NullString to handle the NULL case
	// when the folder has no emails.
	var dateStr sql.NullString
	if err := c.db.QueryRow(query, folder).Scan(&dateStr); err != nil {
		return time.Time{}, err
	}

	if !dateStr.Valid || dateStr.String == "" {
		return time.Time{}, nil
	}

	date, err := time.Parse(time.RFC3339, dateStr.String)
	if err != nil {
		return time.Time{}, fmt.Errorf("failed to parse cached date: %w", err)
	}

	return date, nil
}

// escapeLike escapes LIKE special characters (%, _, \) so they are treated literally.
func escapeLike(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `%`, `\%`)
	s = strings.ReplaceAll(s, `_`, `\_`)
	return s
}

// SearchEmails returns emails in a folder where sender or subject contains the query (case-insensitive)
func (c *Cache) SearchEmails(folder, query string) ([]*models.EmailData, error) {
	termGroups := searchquery.TermVariantGroups(query)
	if len(termGroups) == 0 {
		return nil, nil
	}
	where := []string{"folder = ?"}
	args := []any{folder}
	for _, group := range termGroups {
		groupWhere := make([]string, 0, len(group))
		for _, term := range group {
			like := "%" + escapeLike(term) + "%"
			groupWhere = append(groupWhere, "(sender LIKE ? ESCAPE '\\' OR subject LIKE ? ESCAPE '\\')")
			args = append(args, like, like)
		}
		where = append(where, "("+strings.Join(groupWhere, " OR ")+")")
	}
	sql := `
		SELECT COALESCE(source_id, 'default-mail'), COALESCE(account_id, 'default'), COALESCE(local_id, ''), COALESCE(uid_validity, 0),
		       message_id, COALESCE(uid, 0), sender, subject, date, size, has_attachments, COALESCE(is_read, 0), COALESCE(is_starred, 0), COALESCE(is_draft, 0)
		FROM emails
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY date DESC LIMIT 100`
	rows, err := c.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var emails []*models.EmailData
	for rows.Next() {
		var msgID, sender, subject string
		var sourceID, accountID, localID string
		var uid uint32
		var uidValidity uint32
		var date time.Time
		var size, hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(&sourceID, &accountID, &localID, &uidValidity, &msgID, &uid, &sender, &subject, &date, &size, &hasAtt, &isRead, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			SourceID:       models.SourceID(sourceID),
			AccountID:      models.AccountID(accountID),
			LocalID:        localID,
			UIDValidity:    uidValidity,
			MessageID:      msgID,
			UID:            uid,
			Sender:         sender,
			Subject:        subject,
			Date:           date,
			Size:           size,
			HasAttachments: hasAtt == 1,
			IsRead:         isRead == 1,
			IsStarred:      isStarred == 1,
			IsDraft:        isDraft == 1,
			Folder:         folder,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

func (c *Cache) legacyMessageRef(id string) models.MessageRef {
	if e, err := c.GetEmailByID(id); err == nil {
		return e.MessageRef()
	}
	return models.MessageRef{MessageID: id}.WithDefaults()
}

// GetEmailByID prefers the INBOX copy for legacy message-only reads.
func (c *Cache) GetEmailByID(messageID string) (*models.EmailData, error) {
	return c.GetEmailByRef(models.MessageRef{MessageID: messageID})
}

func (c *Cache) GetEmailByRef(ref models.MessageRef) (*models.EmailData, error) {
	return c.lookupEmail(ref, false)
}

// ResolveUniqueRef never breaks ties for operations on a particular membership.
func (c *Cache) ResolveUniqueRef(ref models.MessageRef) (*models.EmailData, error) {
	return c.lookupEmail(ref, true)
}
func (c *Cache) lookupEmail(ref models.MessageRef, unique bool) (*models.EmailData, error) {
	if ref.MessageID == "" && ref.LocalID == "" && (ref.Folder == "" || ref.UID == 0) {
		return nil, sql.ErrNoRows
	}
	// Keep the lookup indexed and require every supplied identifier to match.
	const lookup = `SELECT COALESCE(source_id, 'default-mail'), COALESCE(account_id, 'default'), COALESCE(local_id, ''), COALESCE(uid_validity, 0), message_id, COALESCE(uid, 0), sender, subject, COALESCE(in_reply_to, ''), COALESCE(references_header, ''), COALESCE(provider_thread_id, ''), date, size, has_attachments, folder, COALESCE(is_read, 0), COALESCE(is_starred, 0), COALESCE(is_draft, 0)
	                       FROM emails WHERE `
	const constraints = `
        AND (?1 = '' OR local_id = ?1)
        AND (?2 = '' OR message_id = ?2)
        AND (?3 = '' OR folder = ?3)
        AND (?4 = '' OR source_id = ?4)
        AND (?5 = '' OR account_id = ?5)
        AND (?6 = 0 OR uid = ?6)
        AND (?7 = 0 OR uid_validity = ?7)
        ORDER BY folder='INBOX' DESC, local_id LIMIT 2`
	query := lookup + "folder = ?3 AND uid = ?6" + constraints
	if ref.LocalID != "" {
		query = lookup + "local_id = ?1" + constraints
	} else if ref.MessageID != "" {
		query = lookup + "message_id = ?2" + constraints
	}
	row, err := c.db.Query(query, ref.LocalID, ref.MessageID, ref.Folder, ref.SourceID, ref.AccountID, ref.UID, ref.UIDValidity)
	if err != nil {
		return nil, err
	}
	defer row.Close()
	if !row.Next() {
		if row.Err() != nil {
			return nil, row.Err()
		}
		return nil, sql.ErrNoRows
	}
	var msgID, sender, subject, inReplyTo, references, providerThreadID, folder string
	var sourceID, accountID, localID string
	var uid uint32
	var uidValidity uint32
	var date time.Time
	var size, hasAtt, isRead, isStarred, isDraft int
	if err := row.Scan(&sourceID, &accountID, &localID, &uidValidity, &msgID, &uid, &sender, &subject, &inReplyTo, &references, &providerThreadID, &date, &size, &hasAtt, &folder, &isRead, &isStarred, &isDraft); err != nil {
		return nil, err
	}
	if unique && row.Next() {
		return nil, fmt.Errorf("ambiguous message reference")
	}
	if err := row.Err(); err != nil {
		return nil, err
	}
	return normalizeEmailScope(&models.EmailData{
		SourceID:         models.SourceID(sourceID),
		AccountID:        models.AccountID(accountID),
		LocalID:          localID,
		UIDValidity:      uidValidity,
		MessageID:        msgID,
		UID:              uid,
		Sender:           sender,
		Subject:          subject,
		InReplyTo:        inReplyTo,
		References:       references,
		ProviderThreadID: providerThreadID,
		Date:             date,
		Size:             size,
		HasAttachments:   hasAtt == 1,
		IsRead:           isRead == 1,
		IsStarred:        isStarred == 1,
		IsDraft:          isDraft == 1,
		Folder:           folder,
	}), nil
}

func (c *Cache) GetEmailByFolderUID(folder string, uid uint32) (*models.EmailData, error) {
	return c.GetEmailByRef(models.MessageRef{Folder: folder, UID: uid})
}

// GetEmailsSortedByDate returns all emails for a folder sorted by date descending
func (c *Cache) GetEmailsSortedByDate(folder string) ([]*models.EmailData, error) {
	const base = `SELECT COALESCE(source_id, 'default-mail'), COALESCE(account_id, 'default'), COALESCE(local_id, ''), COALESCE(uid_validity, 0),
	                 message_id, COALESCE(uid, 0), sender, subject, COALESCE(in_reply_to, ''), COALESCE(references_header, ''), COALESCE(provider_thread_id, ''), date, size, has_attachments, COALESCE(is_read, 0), COALESCE(is_starred, 0), COALESCE(is_draft, 0)
	          FROM emails WHERE folder = ?`
	query, args := c.mailbox(folder, base+` ORDER BY date DESC`, base+accountFilter+` ORDER BY date DESC`)
	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var emails []*models.EmailData
	for rows.Next() {
		var messageID, sender, subject, inReplyTo, references, providerThreadID string
		var sourceID, accountID, localID string
		var uid uint32
		var uidValidity uint32
		var date time.Time
		var size, hasAttachments, isRead, isStarred, isDraft int
		if err := rows.Scan(&sourceID, &accountID, &localID, &uidValidity, &messageID, &uid, &sender, &subject, &inReplyTo, &references, &providerThreadID, &date, &size, &hasAttachments, &isRead, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			SourceID:         models.SourceID(sourceID),
			AccountID:        models.AccountID(accountID),
			LocalID:          localID,
			UIDValidity:      uidValidity,
			MessageID:        messageID,
			UID:              uid,
			Sender:           sender,
			Subject:          subject,
			InReplyTo:        inReplyTo,
			References:       references,
			ProviderThreadID: providerThreadID,
			Date:             date,
			Size:             size,
			HasAttachments:   hasAttachments == 1,
			IsRead:           isRead == 1,
			IsStarred:        isStarred == 1,
			IsDraft:          isDraft == 1,
			Folder:           folder,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

// GetTimelineEmailsWithThreadContext returns active-folder emails plus messages
// from context folders that are explicitly linked by provider or RFC threading
// metadata. It intentionally does not match by subject alone.
func (c *Cache) GetTimelineEmailsWithThreadContext(folder string, contextFolders []string) ([]*models.EmailData, error) {
	base, err := c.GetEmailsSortedByDate(folder)
	if err != nil {
		return nil, err
	}
	cleanContextFolders := cleanThreadContextFolders(folder, contextFolders)
	if len(base) == 0 || len(cleanContextFolders) == 0 {
		return base, nil
	}

	anchors := buildThreadContextAnchors(base)
	if len(anchors.messageIDs) == 0 && len(anchors.providerThreadIDs) == 0 {
		return base, nil
	}

	out := append([]*models.EmailData(nil), base...)
	seen := make(map[string]bool, len(out))
	for _, email := range out {
		seen[emailThreadDedupeKey(email)] = true
	}

	for _, contextFolder := range cleanContextFolders {
		candidates, err := c.GetEmailsSortedByDate(contextFolder)
		if err != nil {
			return nil, err
		}
		for _, candidate := range candidates {
			key := emailThreadDedupeKey(candidate)
			if seen[key] || !emailMatchesThreadContext(candidate, anchors) {
				continue
			}
			out = append(out, candidate)
			seen[key] = true
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		left := out[i]
		right := out[j]
		if left == nil || right == nil {
			return right != nil
		}
		if !left.Date.Equal(right.Date) {
			return left.Date.After(right.Date)
		}
		return left.MessageID < right.MessageID
	})
	return out, nil
}

type threadContextAnchors struct {
	messageIDs        map[string]bool
	providerThreadIDs map[string]bool
}

func buildThreadContextAnchors(emails []*models.EmailData) threadContextAnchors {
	anchors := threadContextAnchors{
		messageIDs:        make(map[string]bool),
		providerThreadIDs: make(map[string]bool),
	}
	for _, email := range emails {
		if email == nil {
			continue
		}
		if id := normalizeThreadMessageID(email.MessageID); id != "" {
			anchors.messageIDs[id] = true
		}
		if threadID := strings.TrimSpace(email.ProviderThreadID); threadID != "" {
			anchors.providerThreadIDs[threadID] = true
		}
	}
	return anchors
}

func cleanThreadContextFolders(activeFolder string, contextFolders []string) []string {
	activeFolder = strings.TrimSpace(activeFolder)
	seen := make(map[string]bool, len(contextFolders))
	out := make([]string, 0, len(contextFolders))
	for _, folder := range contextFolders {
		folder = strings.TrimSpace(folder)
		if folder == "" || folder == activeFolder || seen[folder] {
			continue
		}
		seen[folder] = true
		out = append(out, folder)
	}
	return out
}

func emailMatchesThreadContext(email *models.EmailData, anchors threadContextAnchors) bool {
	if email == nil {
		return false
	}
	if threadID := strings.TrimSpace(email.ProviderThreadID); threadID != "" && anchors.providerThreadIDs[threadID] {
		return true
	}
	if id := normalizeThreadMessageID(email.InReplyTo); id != "" && anchors.messageIDs[id] {
		return true
	}
	for _, id := range extractThreadMessageIDs(email.References) {
		if anchors.messageIDs[id] {
			return true
		}
	}
	return false
}

func extractThreadMessageIDs(header string) []string {
	header = strings.NewReplacer(",", " ", "\r", " ", "\n", " ", "\t", " ").Replace(header)
	fields := strings.Fields(header)
	ids := make([]string, 0, len(fields))
	for _, field := range fields {
		if id := normalizeThreadMessageID(field); id != "" {
			ids = append(ids, id)
		}
	}
	return ids
}

func normalizeThreadMessageID(id string) string {
	id = strings.TrimSpace(id)
	id = strings.Trim(id, ",;")
	if id == "" {
		return ""
	}
	return strings.ToLower(id)
}

func emailThreadDedupeKey(email *models.EmailData) string {
	if email == nil {
		return ""
	}
	ref := email.MessageRef()

	if email.MessageID != "" {
		return "message:" + string(ref.SourceID) + ":" + string(ref.AccountID) + ":" + email.MessageID
	}
	return "uid:" + string(ref.SourceID) + ":" + string(ref.AccountID) + ":" + email.Folder + ":" + fmt.Sprint(email.UID)
}

// GetCachedUIDs returns all cached UIDs for a folder
func (c *Cache) GetCachedUIDs(folder string) (map[uint32]bool, error) {
	const base = `SELECT uid FROM emails WHERE folder = ?`
	query, args := c.mailbox(folder, base+` AND uid IS NOT NULL`, base+accountFilter+` AND uid IS NOT NULL`)

	rows, err := c.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("failed to query cached UIDs: %w", err)
	}
	defer rows.Close()

	uids := make(map[uint32]bool)
	for rows.Next() {
		var uid uint32
		if err := rows.Scan(&uid); err != nil {
			continue // Skip invalid entries
		}
		uids[uid] = true
	}

	return uids, rows.Err()
}

// CacheBodyText stores the plain-text body of an email for FTS indexing
func (c *Cache) CacheBodyText(messageID, bodyText string) error {
	_, err := c.db.Exec(`UPDATE emails SET body_text = ? WHERE `+preferredEmail, bodyText, messageID)
	return err
}

// CacheBodyTextByRef stores plain-text body content for the scoped message row.
func (c *Cache) CacheBodyTextByRef(ref models.MessageRef, bodyText string) error {
	if ref.LocalID == "" {
		email, err := c.GetEmailByRef(ref)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		ref = email.MessageRef()
	}
	_, err := c.db.Exec("UPDATE emails SET body_text=? WHERE local_id=? AND (?=0 OR uid_validity=?) AND (?=0 OR uid=?)", bodyText, ref.LocalID, ref.UIDValidity, ref.UIDValidity, ref.UID, ref.UID)
	return err
}

// SearchEmailsFTS uses the FTS5 index to search sender, subject, and body
func (c *Cache) SearchEmailsFTS(folder, query string) ([]*models.EmailData, error) {
	var rows *sql.Rows
	var err error
	if folder == "" {
		rows, err = c.db.Query(`
			SELECT COALESCE(e.source_id, 'default-mail'), COALESCE(e.account_id, 'default'), COALESCE(e.local_id, ''), COALESCE(e.uid_validity, 0),
			       e.message_id, COALESCE(e.uid,0), e.sender, e.subject, e.date, e.size, e.has_attachments, e.folder,
			       COALESCE(e.is_read,0), COALESCE(e.is_starred,0), COALESCE(e.is_draft,0)
			FROM emails_fts f
			JOIN emails e ON e.rowid = f.rowid
			WHERE emails_fts MATCH ?
			ORDER BY e.date DESC LIMIT 100`, query)
	} else {
		rows, err = c.db.Query(`
			SELECT COALESCE(e.source_id, 'default-mail'), COALESCE(e.account_id, 'default'), COALESCE(e.local_id, ''), COALESCE(e.uid_validity, 0),
			       e.message_id, COALESCE(e.uid,0), e.sender, e.subject, e.date, e.size, e.has_attachments, e.folder,
			       COALESCE(e.is_read,0), COALESCE(e.is_starred,0), COALESCE(e.is_draft,0)
			FROM emails_fts f
			JOIN emails e ON e.rowid = f.rowid
			WHERE emails_fts MATCH ? AND e.folder = ?
			ORDER BY e.date DESC LIMIT 100`, query, folder)
	}
	if err != nil {
		// FTS5 might not be available; fall back gracefully
		return nil, fmt.Errorf("FTS search failed: %w", err)
	}
	defer rows.Close()
	return scanScopedEmailRows(rows)
}

// SearchEmailsCrossFolder searches across all folders via FTS or LIKE fallback
func (c *Cache) SearchEmailsCrossFolder(query string) ([]*models.EmailData, error) {
	// Try FTS5 first
	emails, err := c.SearchEmailsFTS("", query)
	if err == nil {
		return emails, nil
	}
	// Fallback to LIKE across all folders
	termGroups := searchquery.TermVariantGroups(query)
	if len(termGroups) == 0 {
		return nil, nil
	}
	where := make([]string, 0, len(termGroups))
	args := make([]any, 0, len(termGroups)*2)
	for _, group := range termGroups {
		groupWhere := make([]string, 0, len(group))
		for _, term := range group {
			like := "%" + escapeLike(term) + "%"
			groupWhere = append(groupWhere, "(sender LIKE ? ESCAPE '\\' OR subject LIKE ? ESCAPE '\\')")
			args = append(args, like, like)
		}
		where = append(where, "("+strings.Join(groupWhere, " OR ")+")")
	}
	sql := `
		SELECT COALESCE(source_id, 'default-mail'), COALESCE(account_id, 'default'), COALESCE(local_id, ''), COALESCE(uid_validity, 0),
		       message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, folder,
		       COALESCE(is_read,0), COALESCE(is_starred,0), COALESCE(is_draft,0)
		FROM emails
		WHERE ` + strings.Join(where, " AND ") + `
		ORDER BY date DESC LIMIT 100`
	rows, err := c.db.Query(sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanScopedEmailRows(rows)
}

// GetCachedFolders returns the distinct set of folder names present in the emails cache.
func (c *Cache) GetCachedFolders() ([]string, error) {
	rows, err := c.db.Query(`SELECT DISTINCT folder FROM emails WHERE folder != '' ORDER BY folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var folders []string
	for rows.Next() {
		var f string
		if err := rows.Scan(&f); err != nil {
			return nil, err
		}
		folders = append(folders, f)
	}
	return folders, rows.Err()
}

func (c *Cache) StoreFolderList(folders []string) error {
	seen := make(map[string]bool, len(folders))
	cleaned := make([]string, 0, len(folders))
	for _, folder := range folders {
		folder = strings.TrimSpace(folder)
		if folder == "" || seen[folder] {
			continue
		}
		seen[folder] = true
		cleaned = append(cleaned, folder)
	}
	sort.Strings(cleaned)

	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`DELETE FROM folder_list_cache`); err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, folder := range cleaned {
		if _, err := tx.Exec(
			`INSERT INTO folder_list_cache (folder, updated_at) VALUES (?, ?)`,
			folder,
			now,
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (c *Cache) GetCachedFolderList() ([]string, error) {
	rows, err := c.db.Query(`SELECT folder FROM folder_list_cache WHERE folder != '' ORDER BY folder`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var folders []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, err
		}
		folders = append(folders, folder)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(folders) > 0 {
		return folders, nil
	}
	return c.GetCachedFolders()
}

// normalizeSubjectSQL is a SQL expression that strips Re:, Fwd:, Fw:, AW: prefixes
// from a subject column for thread grouping. Applied inline in queries.
// Uses a chain of REPLACE + TRIM to handle the most common prefixes.
// Note: This is case-sensitive in SQLite by default; LOWER() is applied to match.
const normalizeSubjectSQL = `TRIM(
    REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(REPLACE(
        LOWER(subject),
        're: ', ''), 'fwd: ', ''), 'fw: ', ''), 'aw: ', ''),
        're:', ''), 'fwd:', ''), 'fw:', ''), 'aw:', '')
)`

// normalizeSubjectGo mirrors normalizeSubjectSQL in Go for use in tests and
// code that cannot run SQL. It does NOT import from package app (avoids circular import).
func normalizeSubjectGo(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	prefixes := []string{"re: ", "fwd: ", "fw: ", "aw: ", "re:", "fwd:", "fw:", "aw:"}
	for _, p := range prefixes {
		s = strings.TrimPrefix(s, p)
	}
	return strings.TrimSpace(s)
}

// GetEmailsByThread returns all emails in folder whose normalized subject matches
// the normalized form of subject. Results are sorted newest first.
func (c *Cache) GetEmailsByThread(folder, subject string) ([]*models.EmailData, error) {
	normalizedSubject := normalizeSubjectGo(subject)
	query := `
		SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, folder, COALESCE(is_read,0), COALESCE(is_starred,0), COALESCE(is_draft,0)
		FROM emails
		WHERE folder = ?
		  AND ` + normalizeSubjectSQL + ` = ?
		ORDER BY date DESC`
	rows, err := c.db.Query(query, folder, normalizedSubject)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanEmailRows(rows)
}

// scanEmailRows is a helper to scan email result rows that include folder, is_read, is_starred, and is_draft columns.
func scanEmailRows(rows *sql.Rows) ([]*models.EmailData, error) {
	var emails []*models.EmailData
	for rows.Next() {
		var msgID, sender, subject, folder string
		var uid uint32
		var date time.Time
		var size, hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(&msgID, &uid, &sender, &subject, &date, &size, &hasAtt, &folder, &isRead, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			MessageID:      msgID,
			UID:            uid,
			Sender:         sender,
			Subject:        subject,
			Date:           date,
			Size:           size,
			HasAttachments: hasAtt == 1,
			IsRead:         isRead == 1,
			IsStarred:      isStarred == 1,
			IsDraft:        isDraft == 1,
			Folder:         folder,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

func scanScopedEmailRows(rows *sql.Rows) ([]*models.EmailData, error) {
	var emails []*models.EmailData
	for rows.Next() {
		var sourceID, accountID, localID string
		var msgID, sender, subject, folder string
		var uid uint32
		var uidValidity uint32
		var date time.Time
		var size, hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(&sourceID, &accountID, &localID, &uidValidity, &msgID, &uid, &sender, &subject, &date, &size, &hasAtt, &folder, &isRead, &isStarred, &isDraft); err != nil {
			return nil, err
		}
		email := normalizeEmailScope(&models.EmailData{
			SourceID:       models.SourceID(sourceID),
			AccountID:      models.AccountID(accountID),
			LocalID:        localID,
			UIDValidity:    uidValidity,
			MessageID:      msgID,
			UID:            uid,
			Sender:         sender,
			Subject:        subject,
			Date:           date,
			Size:           size,
			HasAttachments: hasAtt == 1,
			IsRead:         isRead == 1,
			IsStarred:      isStarred == 1,
			IsDraft:        isDraft == 1,
			Folder:         folder,
		})
		emails = append(emails, email)
	}
	return emails, rows.Err()
}

// StoreEmbedding saves a float32 embedding vector for a message
func (c *Cache) StoreEmbedding(messageID string, embedding []float32, hash string) error {
	ref := c.legacyMessageRef(messageID)
	return c.StoreEmbeddingByRef(ref, embedding, hash)
}

// StoreEmbeddingByRef saves a float32 embedding vector for a scoped message.
func (c *Cache) StoreEmbeddingByRef(ref models.MessageRef, embedding []float32, hash string) error {
	ref = ref.WithDefaults()
	if strings.TrimSpace(ref.MessageID) == "" && strings.TrimSpace(ref.LocalID) != "" {
		if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
			ref = parsed
		}
	}
	buf := make([]byte, len(embedding)*4)
	for i, v := range embedding {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	_, err := c.db.Exec(
		`INSERT OR REPLACE INTO email_embeddings (message_id, source_id, account_id, local_id, embedding, hash, embedded_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		ref.MessageID, string(ref.SourceID), string(ref.AccountID), ref.LocalID, buf, hash, time.Now().Format(time.RFC3339),
	)
	return err
}

// HasEmbeddingByRef reports whether a message already has whole-message or chunk
// embeddings cached. It is metadata-only so memory extraction can reuse semantic
// cache state without loading vector payloads.
func (c *Cache) HasEmbeddingByRef(ref models.MessageRef) (bool, error) {
	ref = ref.WithDefaults()
	localID := strings.TrimSpace(ref.LocalID)
	messageID := strings.TrimSpace(ref.MessageID)
	var exists bool
	err := c.db.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM email_embedding_chunks
			WHERE local_id = ? OR (message_id = ? AND source_id=? AND account_id=? AND (local_id IS NULL OR local_id='mail:'||source_id||':'||account_id||'::'||message_id))
			LIMIT 1
		)`, localID, messageID, ref.SourceID, ref.AccountID).Scan(&exists)
	if err != nil {
		return false, err
	}
	if exists {
		return true, nil
	}
	err = c.db.QueryRow(`
		SELECT EXISTS(
			SELECT 1 FROM email_embeddings
			WHERE local_id = ? OR (message_id = ? AND source_id=? AND account_id=? AND (local_id IS NULL OR local_id='mail:'||source_id||':'||account_id||'::'||message_id))
			LIMIT 1
		)`, localID, messageID, ref.SourceID, ref.AccountID).Scan(&exists)
	if err != nil {
		return false, err
	}
	return exists, nil
}

// GetAllEmbeddings returns all embeddings for emails in a folder as local_id → vector
func (c *Cache) GetAllEmbeddings(folder string) (map[string][]float32, error) {
	rows, err := c.db.Query(`
		SELECT e.local_id, ee.embedding
		FROM email_embeddings ee
		JOIN emails e ON ee.source_id=e.source_id AND ee.account_id=e.account_id AND ee.message_id=e.message_id
		 AND (ee.local_id=e.local_id OR ((ee.local_id IS NULL OR ee.local_id='mail:'||e.source_id||':'||e.account_id||'::'||e.message_id)
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)
 AND NOT EXISTS (SELECT 1 FROM email_embeddings exact WHERE exact.local_id=e.local_id)))
		WHERE e.folder = ?`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[string][]float32)
	for rows.Next() {
		var msgID string
		var buf []byte
		if err := rows.Scan(&msgID, &buf); err != nil {
			return nil, err
		}
		vec := make([]float32, len(buf)/4)
		for i := range vec {
			vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
		}
		result[msgID] = vec
	}
	return result, rows.Err()
}

// GetUnembeddedIDs returns message IDs in a folder that have body_text but no embedding
func (c *Cache) GetUnembeddedIDs(folder string) ([]string, error) {
	rows, err := c.db.Query(`
		SELECT e.message_id
		FROM emails e
		LEFT JOIN email_embeddings ee ON ee.source_id=e.source_id AND ee.account_id=e.account_id AND ee.message_id=e.message_id
		 AND (ee.local_id=e.local_id OR ((ee.local_id IS NULL OR ee.local_id='mail:'||e.source_id||':'||e.account_id||'::'||e.message_id)
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)
 AND NOT EXISTS (SELECT 1 FROM email_embeddings exact WHERE exact.local_id=e.local_id)))
		WHERE e.folder = ? AND ee.message_id IS NULL
		ORDER BY e.date DESC`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// Legacy chunks lack a local ID or use the folderless ID. Scope the
// compatibility match to the same source and account.
const chunkMembership = `
 eec.source_id=e.source_id AND eec.account_id=e.account_id AND eec.message_id=e.message_id
 AND (eec.local_id=COALESCE(e.local_id,'mail:'||e.source_id||':'||e.account_id||':'||e.folder||':'||e.message_id)
      OR ((eec.local_id IS NULL OR eec.local_id='mail:'||e.source_id||':'||e.account_id||'::'||e.message_id)
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)
 AND NOT EXISTS (SELECT 1 FROM email_embedding_chunks exact WHERE exact.local_id=e.local_id)))`

// GetUnembeddedRefsWithBody returns scoped message refs in a folder that have
// body_text cached but no embedding chunks. Ordered newest-first.
func (c *Cache) GetUnembeddedRefsWithBody(folder string) ([]models.MessageRef, error) {
	rows, err := c.db.Query(`
		SELECT e.source_id, e.account_id, e.folder, COALESCE(e.uid, 0), COALESCE(e.uid_validity, 0), e.message_id, COALESCE(e.local_id, '')
		FROM emails e
		WHERE e.folder = ?
		  AND e.body_text IS NOT NULL
		  AND e.body_text != ''
		  AND NOT EXISTS (
			SELECT 1
			FROM email_embedding_chunks eec
			WHERE `+chunkMembership+`
		  )
		ORDER BY e.date DESC`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMessageRefs(rows)
}

// GetUncachedBodyRefs returns scoped message refs in a folder that have neither
// body_text nor embedding chunks. Ordered newest-first.
func (c *Cache) GetUncachedBodyRefs(folder string, limit int) ([]models.MessageRef, error) {
	rows, err := c.db.Query(`
		SELECT e.source_id, e.account_id, e.folder, COALESCE(e.uid, 0), COALESCE(e.uid_validity, 0), e.message_id, COALESCE(e.local_id, '')
		FROM emails e
		WHERE e.folder = ?
		  AND (e.body_text IS NULL OR e.body_text = '')
		  AND NOT EXISTS (
			SELECT 1
			FROM email_embedding_chunks eec
			WHERE `+chunkMembership+`
		  )
		ORDER BY e.date DESC
		LIMIT ?`, folder, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanMessageRefs(rows)
}

func scanMessageRefs(rows *sql.Rows) ([]models.MessageRef, error) {
	var refs []models.MessageRef
	for rows.Next() {
		var sourceID, accountID, folder, messageID, localID string
		var uid, uidValidity uint32
		if err := rows.Scan(&sourceID, &accountID, &folder, &uid, &uidValidity, &messageID, &localID); err != nil {
			return nil, err
		}
		refs = append(refs, models.MessageRef{
			SourceID:    models.SourceID(sourceID),
			AccountID:   models.AccountID(accountID),
			Folder:      folder,
			UID:         uid,
			UIDValidity: uidValidity,
			MessageID:   messageID,
			LocalID:     localID,
		}.WithDefaults())
	}
	return refs, rows.Err()
}

// SearchSemantic finds emails in a folder using cosine similarity against queryVec
func (c *Cache) SearchSemantic(folder string, queryVec []float32, limit int, minScore float64) ([]*models.EmailData, error) {
	embeddings, err := c.GetAllEmbeddings(folder)
	if err != nil {
		return nil, err
	}
	type scored struct {
		localID string
		score   float64
	}
	var results []scored
	for localID, vec := range embeddings {
		score := cosineSimilarity(queryVec, vec)
		if score >= minScore {
			results = append(results, scored{localID, score})
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].score > results[j].score })
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	var emails []*models.EmailData
	for _, r := range results {
		email, err := c.GetEmailByRef(models.MessageRef{LocalID: r.localID, Folder: folder})
		if err != nil {
			continue
		}
		emails = append(emails, email)
	}
	return emails, nil
}

// cosineSimilarity computes cosine similarity between two float32 vectors
func cosineSimilarity(a, b []float32) float64 {
	if len(a) != len(b) || len(a) == 0 {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return dot / (math.Sqrt(na) * math.Sqrt(nb))
}

// StoreEmbeddingChunks replaces all existing chunks for messageID with the provided chunks.
// Uses a transaction: deletes old chunks first, then inserts all new ones.
func (c *Cache) StoreEmbeddingChunks(messageID string, chunks []models.EmbeddingChunk) error {
	ref := c.legacyMessageRef(messageID)
	return c.StoreEmbeddingChunksByRef(ref, chunks)
}

// StoreEmbeddingChunksByRef replaces all existing chunks for the scoped message.
func (c *Cache) StoreEmbeddingChunksByRef(ref models.MessageRef, chunks []models.EmbeddingChunk) error {
	ref = ref.WithDefaults()
	if strings.TrimSpace(ref.MessageID) == "" && strings.TrimSpace(ref.LocalID) != "" {
		if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
			ref = parsed
		}
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck

	if strings.TrimSpace(ref.LocalID) != "" {
		if _, err := tx.Exec(`DELETE FROM email_embedding_chunks WHERE local_id = ?`, ref.LocalID); err != nil {
			return err
		}
	} else if _, err := tx.Exec(`DELETE FROM email_embedding_chunks WHERE message_id = ?`, ref.MessageID); err != nil {
		return err
	}
	for _, chunk := range chunks {
		buf := make([]byte, len(chunk.Embedding)*4)
		for i, v := range chunk.Embedding {
			binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
		}
		if _, err := tx.Exec(
			`INSERT INTO email_embedding_chunks (message_id, source_id, account_id, local_id, chunk_index, embedding, content_hash, embedded_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
			ref.MessageID, string(ref.SourceID), string(ref.AccountID), ref.LocalID, chunk.ChunkIndex, buf, chunk.ContentHash, time.Now().Format(time.RFC3339),
		); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// GetUnembeddedIDsWithBody returns message IDs in a folder that have body_text cached
// but have no rows in email_embedding_chunks. Ordered newest-first.
func (c *Cache) GetUnembeddedIDsWithBody(folder string) ([]string, error) {
	refs, err := c.GetUnembeddedRefsWithBody(folder)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.MessageID)
	}
	return ids, nil
}

// GetUncachedBodyIDs returns up to limit message IDs in a folder that have
// neither body_text nor any embedding chunks. Ordered newest-first.
func (c *Cache) GetUncachedBodyIDs(folder string, limit int) ([]string, error) {
	refs, err := c.GetUncachedBodyRefs(folder, limit)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(refs))
	for _, ref := range refs {
		ids = append(ids, ref.MessageID)
	}
	return ids, nil
}

// GetEmbeddingProgress returns the number of emails with at least one embedding chunk
// and the total number of emails in the folder.
func (c *Cache) GetEmbeddingProgress(folder string) (done, total int, err error) {
	if err = c.db.QueryRow(`
		SELECT COUNT(DISTINCT e.rowid)
		FROM email_embedding_chunks eec
		JOIN emails e ON `+chunkMembership+`
		WHERE e.folder = ?`, folder).Scan(&done); err != nil {
		return
	}
	err = c.db.QueryRow(`SELECT COUNT(*) FROM emails WHERE folder = ?`, folder).Scan(&total)
	return
}

// SearchSemanticChunked finds emails in a folder using cosine similarity against queryVec.
// It loads all chunk embeddings, computes similarity per chunk, de-duplicates by message_id
// keeping the maximum score per email, then returns the top limit results above minScore
// paired with their similarity scores.
func (c *Cache) SearchSemanticChunked(folder string, queryVec []float32, limit int, minScore float64) ([]*models.SemanticSearchResult, error) {
	rows, err := c.db.Query(`
		SELECT COALESCE(NULLIF(e.local_id, ''), eec.message_id),
		       eec.message_id,
		       eec.embedding
		FROM email_embedding_chunks eec
		JOIN emails e ON `+chunkMembership+`
		WHERE e.folder = ?`, folder)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	bestScore := make(map[string]float64)
	messageIDByKey := make(map[string]string)
	for rows.Next() {
		var key, msgID string
		var buf []byte
		if err := rows.Scan(&key, &msgID, &buf); err != nil {
			return nil, err
		}
		if len(buf)%4 != 0 {
			logger.Warn("corrupt embedding blob for message %s (len=%d), skipping", msgID, len(buf))
			continue
		}
		chunkVec := make([]float32, len(buf)/4)
		for i := range chunkVec {
			chunkVec[i] = math.Float32frombits(binary.LittleEndian.Uint32(buf[i*4:]))
		}
		score := cosineSimilarity(queryVec, chunkVec)
		if score > bestScore[key] {
			bestScore[key] = score
			messageIDByKey[key] = msgID
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	type scored struct {
		key       string
		messageID string
		score     float64
	}
	var candidates []scored
	for key, score := range bestScore {
		if score >= minScore {
			candidates = append(candidates, scored{key: key, messageID: messageIDByKey[key], score: score})
		}
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	if limit > 0 && len(candidates) > limit {
		candidates = candidates[:limit]
	}

	var results []*models.SemanticSearchResult
	for _, r := range candidates {
		ref := models.MessageRef{MessageID: r.messageID}
		if r.key != r.messageID {
			ref.LocalID = r.key
		}
		email, err := c.GetEmailByRef(ref)
		if err != nil {
			logger.Debug("SearchSemanticChunked: GetEmailByID %s: %v", r.messageID, err)
			continue
		}
		results = append(results, &models.SemanticSearchResult{Email: email, Score: r.score})
	}
	return results, nil
}

// GetSavedSearches returns all saved searches
func (c *Cache) GetSavedSearches() ([]*models.SavedSearch, error) {
	rows, err := c.db.Query(`SELECT id, name, query, folder, created_at FROM saved_searches ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var searches []*models.SavedSearch
	for rows.Next() {
		s := &models.SavedSearch{}
		var createdStr string
		if err := rows.Scan(&s.ID, &s.Name, &s.Query, &s.Folder, &createdStr); err != nil {
			return nil, err
		}
		s.CreatedAt, _ = time.Parse(time.RFC3339, createdStr)
		searches = append(searches, s)
	}
	return searches, rows.Err()
}

// SaveSearch persists a named search query
func (c *Cache) SaveSearch(name, query, folder string) error {
	_, err := c.db.Exec(
		`INSERT INTO saved_searches (name, query, folder, created_at) VALUES (?, ?, ?, ?)`,
		name, query, folder, time.Now().Format(time.RFC3339),
	)
	return err
}

// DeleteSavedSearch removes a saved search by ID
func (c *Cache) DeleteSavedSearch(id int) error {
	_, err := c.db.Exec(`DELETE FROM saved_searches WHERE id = ?`, id)
	return err
}

// UpsertContacts inserts or updates contacts from seen email addresses.
// direction is "from" (increments email_count) or "to" (increments sent_count).
func (c *Cache) UpsertContacts(addrs []models.ContactAddr, direction string) error {
	return c.upsertContacts("", "", addrs, direction, false)
}

func (c *Cache) UpsertSourceContacts(account models.AccountID, source models.SourceID, addrs []models.ContactAddr, direction string) error {
	return c.upsertContacts(models.NormalizeAccountID(account), models.NormalizeSourceID(source, models.DefaultMailSourceID), addrs, direction, true)
}

func (c *Cache) UpsertAddressBookContacts(addrs []models.ContactAddr, direction string) error {
	return c.upsertContacts("", "", addrs, direction, true)
}

func (c *Cache) upsertContacts(account models.AccountID, source models.SourceID, addrs []models.ContactAddr, direction string, track bool) error {
	if len(addrs) == 0 {
		return nil
	}

	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("UpsertContacts: begin tx: %w", err)
	}
	defer tx.Rollback() //nolint:errcheck

	now := time.Now().Format(time.RFC3339)
	var emailCount, sentCount int
	if direction == "from" {
		emailCount = 1
	} else {
		sentCount = 1
	}

	stmt, err := tx.Prepare(`
		INSERT INTO contacts (email, display_name, first_seen, last_seen, email_count, sent_count)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(email) DO UPDATE SET
			last_seen    = excluded.last_seen,
			display_name = CASE WHEN display_name = '' THEN excluded.display_name ELSE display_name END,
			email_count  = email_count + CASE WHEN ? = 'from' THEN 1 ELSE 0 END,
			sent_count   = sent_count  + CASE WHEN ? = 'to'   THEN 1 ELSE 0 END
	`)
	if err != nil {
		return fmt.Errorf("UpsertContacts: prepare: %w", err)
	}
	defer stmt.Close()

	var contributions *sql.Stmt
	if track {
		contributions, err = tx.Prepare(`
			INSERT INTO contact_sources (email, account_id, source_id, display_name, first_seen, last_seen, email_count, sent_count)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(email, account_id, source_id) DO UPDATE SET
				display_name = CASE WHEN display_name = '' THEN excluded.display_name ELSE display_name END,
				last_seen = excluded.last_seen,
				email_count = email_count + excluded.email_count,
				sent_count = sent_count + excluded.sent_count`)
		if err != nil {
			return err
		}
		defer contributions.Close()
	}

	for _, addr := range addrs {
		if addr.Email == "" {
			continue
		}
		// Normalize email to lowercase to prevent case-only duplicates
		// (e.g. "USER@example.com" vs "user@example.com").
		email := strings.ToLower(addr.Email)
		if _, err := stmt.Exec(email, addr.Name, now, now, emailCount, sentCount, direction, direction); err != nil {
			return fmt.Errorf("UpsertContacts: exec for %q: %w", addr.Email, err)
		}
		if track {
			if _, err := contributions.Exec(email, account, source, addr.Name, now, now, emailCount, sentCount); err != nil {
				return err
			}
		}
	}

	return tx.Commit()
}

// GetContactsToEnrich returns up to limit contacts with email_count >= minCount
// that have not been enriched yet (enriched_at IS NULL).
// Only id, email, and display_name are populated in the returned ContactData.
func (c *Cache) GetContactsToEnrich(minCount, limit int) ([]models.ContactData, error) {
	rows, err := c.db.Query(
		`SELECT id, email, display_name FROM contacts WHERE email_count >= ? AND enriched_at IS NULL LIMIT ?`,
		minCount, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []models.ContactData
	for rows.Next() {
		var cd models.ContactData
		if err := rows.Scan(&cd.ID, &cd.Email, &cd.DisplayName); err != nil {
			return nil, err
		}
		contacts = append(contacts, cd)
	}
	return contacts, rows.Err()
}

// GetRecentSubjectsByContact returns up to limit email subjects where the sender
// field contains the given email address, ordered by date descending.
func (c *Cache) GetRecentSubjectsByContact(email string, limit int) ([]string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" || limit == 0 {
		return nil, nil
	}
	// A substring search can match another mailbox or its display name.
	// Apply the limit only after checking the envelope address.
	rows, err := c.db.Query(
		`SELECT sender, subject FROM emails WHERE sender LIKE ? ESCAPE '\' ORDER BY date DESC`,
		"%"+escapeLike(email)+"%",
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subjects []string
	for rows.Next() {
		var sender, subject string
		if err := rows.Scan(&sender, &subject); err != nil {
			return nil, err
		}
		if extractEmailAddress(sender) != email {
			continue
		}
		subjects = append(subjects, subject)
		if len(subjects) == limit {
			break
		}
	}
	return subjects, rows.Err()
}

// UpdateContactEnrichment saves the LLM-extracted company and topics for a contact.
// Sets enriched_at to the current time. Topics are JSON-encoded for storage.
func (c *Cache) UpdateContactEnrichment(email, company string, topics []string) error {
	if topics == nil {
		topics = []string{}
	}
	topicsJSON, err := json.Marshal(topics)
	if err != nil {
		return fmt.Errorf("UpdateContactEnrichment: marshal topics: %w", err)
	}
	_, err = c.db.Exec(
		`UPDATE contacts SET company = ?, topics = ?, enriched_at = datetime('now') WHERE email = ?`,
		company, string(topicsJSON), email,
	)
	return err
}

// UpdateContactEmbedding saves the semantic embedding vector for a contact.
// The embedding is encoded as a little-endian float32 blob (same as email_embedding_chunks).
func (c *Cache) UpdateContactEmbedding(email string, embedding []float32) error {
	buf := make([]byte, len(embedding)*4)
	for i, v := range embedding {
		binary.LittleEndian.PutUint32(buf[i*4:], math.Float32bits(v))
	}
	_, err := c.db.Exec(`UPDATE contacts SET embedding = ? WHERE email = ?`, buf, email)
	return err
}

// SearchContactsSemantic finds contacts using cosine similarity against queryVec.
// Returns up to limit contacts with score >= minScore, ordered by score descending.
// Fields populated: id, email, display_name, company, topics, embedding.
func (c *Cache) SearchContactsSemantic(queryVec []float32, limit int, minScore float64) ([]*models.ContactSearchResult, error) {
	rows, err := c.db.Query(
		`SELECT id, email, display_name, company, topics, embedding FROM contacts WHERE embedding IS NOT NULL`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scored struct {
		cd    models.ContactData
		score float64
	}
	var candidates []scored

	for rows.Next() {
		var cd models.ContactData
		var topicsJSON string
		var embBlob []byte
		if err := rows.Scan(&cd.ID, &cd.Email, &cd.DisplayName, &cd.Company, &topicsJSON, &embBlob); err != nil {
			return nil, err
		}
		if len(embBlob)%4 != 0 || len(embBlob) == 0 {
			logger.Warn("SearchContactsSemantic: corrupt embedding for %s (len=%d), skipping", cd.Email, len(embBlob))
			continue
		}
		vec := make([]float32, len(embBlob)/4)
		for i := range vec {
			vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(embBlob[i*4:]))
		}
		score := cosineSimilarity(queryVec, vec)
		if score < minScore {
			continue
		}
		// Decode topics
		if jsonErr := json.Unmarshal([]byte(topicsJSON), &cd.Topics); jsonErr != nil {
			cd.Topics = nil
		}
		cd.Embedding = vec
		candidates = append(candidates, scored{cd, score})
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	sort.Slice(candidates, func(i, j int) bool { return candidates[i].score > candidates[j].score })
	if limit > 0 && len(candidates) > limit {
		candidates = candidates[:limit]
	}

	result := make([]*models.ContactSearchResult, len(candidates))
	for i, cand := range candidates {
		result[i] = &models.ContactSearchResult{Contact: cand.cd, Score: cand.score}
	}
	return result, nil
}

// ListContacts returns contacts sorted by the given criterion.
// sortBy accepts "last_seen" (default), "name", or "email_count".
// All ContactData fields are populated (topics decoded, embedding decoded).
func (c *Cache) ListContacts(limit int, sortBy string) ([]models.ContactData, error) {
	var orderBy string
	switch sortBy {
	case "name":
		orderBy = "display_name ASC, email ASC"
	case "email_count":
		orderBy = "email_count DESC"
	default:
		orderBy = "last_seen DESC"
	}
	query := fmt.Sprintf(
		`SELECT id, email, display_name, company, topics, notes, first_seen, last_seen, email_count, sent_count, COALESCE(carddav_uid,''), enriched_at, embedding
		 FROM contacts ORDER BY %s LIMIT ?`, orderBy,
	)
	rows, err := c.db.Query(query, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []models.ContactData
	for rows.Next() {
		var cd models.ContactData
		var topicsJSON string
		var embBlob []byte
		var enrichedAt sql.NullString
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&cd.ID, &cd.Email, &cd.DisplayName, &cd.Company,
			&topicsJSON, &cd.Notes, &firstSeen, &lastSeen,
			&cd.EmailCount, &cd.SentCount, &cd.CardDAVUID,
			&enrichedAt, &embBlob,
		); err != nil {
			return nil, err
		}
		// Parse timestamps
		if t, err := time.Parse(time.RFC3339, firstSeen); err == nil {
			cd.FirstSeen = t
		}
		if t, err := time.Parse(time.RFC3339, lastSeen); err == nil {
			cd.LastSeen = t
		}
		if enrichedAt.Valid {
			if t, err := time.Parse(time.RFC3339, enrichedAt.String); err == nil {
				cd.EnrichedAt = &t
			}
		}
		// Decode topics JSON
		if jsonErr := json.Unmarshal([]byte(topicsJSON), &cd.Topics); jsonErr != nil {
			cd.Topics = nil
		}
		// Decode embedding blob
		if len(embBlob)%4 == 0 && len(embBlob) > 0 {
			vec := make([]float32, len(embBlob)/4)
			for i := range vec {
				vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(embBlob[i*4:]))
			}
			cd.Embedding = vec
		}
		contacts = append(contacts, cd)
	}
	return contacts, rows.Err()
}

// SearchContacts performs a keyword search on display_name, email, company, and topics.
func (c *Cache) SearchContacts(query string) ([]models.ContactData, error) {
	like := "%" + escapeLike(query) + "%"
	rows, err := c.db.Query(
		`SELECT id, email, display_name, company, topics, notes, first_seen, last_seen, email_count, sent_count, COALESCE(carddav_uid,''), enriched_at, embedding
		 FROM contacts
		 WHERE display_name LIKE ? ESCAPE '\'
		    OR email        LIKE ? ESCAPE '\'
		    OR company      LIKE ? ESCAPE '\'
		    OR topics       LIKE ? ESCAPE '\'
		 ORDER BY last_seen DESC`,
		like, like, like, like,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var contacts []models.ContactData
	for rows.Next() {
		var cd models.ContactData
		var topicsJSON string
		var embBlob []byte
		var enrichedAt sql.NullString
		var firstSeen, lastSeen string
		if err := rows.Scan(
			&cd.ID, &cd.Email, &cd.DisplayName, &cd.Company,
			&topicsJSON, &cd.Notes, &firstSeen, &lastSeen,
			&cd.EmailCount, &cd.SentCount, &cd.CardDAVUID,
			&enrichedAt, &embBlob,
		); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, firstSeen); err == nil {
			cd.FirstSeen = t
		}
		if t, err := time.Parse(time.RFC3339, lastSeen); err == nil {
			cd.LastSeen = t
		}
		if enrichedAt.Valid {
			if t, err := time.Parse(time.RFC3339, enrichedAt.String); err == nil {
				cd.EnrichedAt = &t
			}
		}
		if jsonErr := json.Unmarshal([]byte(topicsJSON), &cd.Topics); jsonErr != nil {
			cd.Topics = nil
		}
		if len(embBlob)%4 == 0 && len(embBlob) > 0 {
			vec := make([]float32, len(embBlob)/4)
			for i := range vec {
				vec[i] = math.Float32frombits(binary.LittleEndian.Uint32(embBlob[i*4:]))
			}
			cd.Embedding = vec
		}
		contacts = append(contacts, cd)
	}
	return contacts, rows.Err()
}

// GetContactEmails returns recent emails where sender matches the given email address.
// GetContactByEmail returns the contact with the exact email address, or nil if not found.
func (c *Cache) GetContactByEmail(email string) (*models.ContactData, error) {
	row := c.db.QueryRow(
		`SELECT id, email, display_name, company, topics, notes, first_seen, last_seen, email_count, sent_count, COALESCE(carddav_uid,''), enriched_at
		 FROM contacts WHERE email = ?`, email,
	)
	var cd models.ContactData
	var topicsJSON string
	var enrichedAt sql.NullString
	var firstSeen, lastSeen string
	err := row.Scan(
		&cd.ID, &cd.Email, &cd.DisplayName, &cd.Company,
		&topicsJSON, &cd.Notes, &firstSeen, &lastSeen,
		&cd.EmailCount, &cd.SentCount, &cd.CardDAVUID,
		&enrichedAt,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if t, err := time.Parse(time.RFC3339, firstSeen); err == nil {
		cd.FirstSeen = t
	}
	if t, err := time.Parse(time.RFC3339, lastSeen); err == nil {
		cd.LastSeen = t
	}
	if enrichedAt.Valid {
		if t, err := time.Parse(time.RFC3339, enrichedAt.String); err == nil {
			cd.EnrichedAt = &t
		}
	}
	if jsonErr := json.Unmarshal([]byte(topicsJSON), &cd.Topics); jsonErr != nil {
		cd.Topics = nil
	}
	return &cd, nil
}

func (c *Cache) GetContactEmails(contactEmail string, limit int) ([]*models.EmailData, error) {
	like := "%" + escapeLike(contactEmail) + "%"
	rows, err := c.db.Query(
		`SELECT message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, folder, last_updated, COALESCE(is_read,0), COALESCE(is_starred,0), COALESCE(is_draft,0)
		 FROM emails WHERE sender LIKE ? ESCAPE '\' ORDER BY date DESC LIMIT ?`,
		like, limit,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var emails []*models.EmailData
	for rows.Next() {
		var e models.EmailData
		var dateStr, lastUpdStr string
		var hasAtt, isRead, isStarred, isDraft int
		if err := rows.Scan(
			&e.MessageID, &e.UID, &e.Sender, &e.Subject,
			&dateStr, &e.Size, &hasAtt, &e.Folder, &lastUpdStr, &isRead, &isStarred, &isDraft,
		); err != nil {
			return nil, err
		}
		if t, err := time.Parse(time.RFC3339, dateStr); err == nil {
			e.Date = t
		}
		if t, err := time.Parse(time.RFC3339, lastUpdStr); err == nil {
			e.LastUpdated = t
		}
		e.HasAttachments = hasAtt != 0
		e.IsRead = isRead != 0
		e.IsStarred = isStarred != 0
		e.IsDraft = isDraft != 0
		emails = append(emails, normalizeEmailScope(&e))
	}
	return emails, rows.Err()
}
