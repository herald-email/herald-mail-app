package cache

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/models"
)

// The RFC Message-ID is searchable metadata. A local ID identifies one
// provider message in one account and mailbox.
const createEmails = `CREATE TABLE IF NOT EXISTS emails (
			message_id TEXT,
			uid INTEGER,
			sender TEXT,
			subject TEXT,
			date DATETIME,
			size INTEGER,
			has_attachments INTEGER,
			folder TEXT,
			last_updated DATETIME,
			source_id TEXT NOT NULL DEFAULT 'default-mail',
			account_id TEXT NOT NULL DEFAULT 'default',
			local_id TEXT PRIMARY KEY,
			uid_validity INTEGER NOT NULL DEFAULT 0,
			in_reply_to TEXT NOT NULL DEFAULT '',
			references_header TEXT NOT NULL DEFAULT '',
			provider_thread_id TEXT NOT NULL DEFAULT '',
			body_text TEXT,
			is_read INTEGER NOT NULL DEFAULT 0,
			is_starred INTEGER NOT NULL DEFAULT 0,
			is_draft INTEGER NOT NULL DEFAULT 0,
			list_unsubscribe TEXT,
			list_unsubscribe_post TEXT
		)`

const createEmailPreviewBodies = `CREATE TABLE IF NOT EXISTS email_preview_bodies (
			message_id TEXT,
			source_id TEXT NOT NULL DEFAULT 'default-mail',
			account_id TEXT NOT NULL DEFAULT 'default',
			local_id TEXT PRIMARY KEY,
			uid_validity INTEGER NOT NULL DEFAULT 0,
			from_addr TEXT,
			to_addr TEXT,
			cc TEXT,
			bcc TEXT,
			subject TEXT,
			text_plain TEXT,
			text_html TEXT,
			is_from_html INTEGER NOT NULL DEFAULT 0,
			list_id TEXT NOT NULL DEFAULT '',
			list_unsubscribe TEXT,
			list_unsubscribe_post TEXT,
			inline_images_json TEXT NOT NULL DEFAULT '[]',
			attachments_json TEXT NOT NULL DEFAULT '[]',
			calendar_invitations_json TEXT NOT NULL DEFAULT '[]',
			cached_at DATETIME NOT NULL,
			cache_policy TEXT NOT NULL DEFAULT 'no_attachments',
			invalidated_at DATETIME
		)`

const createEmailClassifications = `CREATE TABLE IF NOT EXISTS email_classifications (
			message_id   TEXT,
			category     TEXT NOT NULL DEFAULT '',
			classified_at DATETIME NOT NULL,
			source_id TEXT NOT NULL DEFAULT 'default-mail',
			account_id TEXT NOT NULL DEFAULT 'default',
			local_id TEXT PRIMARY KEY
		)`

const createEmailEmbeddings = `CREATE TABLE IF NOT EXISTS email_embeddings (
			message_id  TEXT,
			source_id   TEXT NOT NULL DEFAULT 'default-mail',
			account_id  TEXT NOT NULL DEFAULT 'default',
			local_id    TEXT PRIMARY KEY,
			embedding   BLOB NOT NULL,
			hash        TEXT NOT NULL,
			embedded_at DATETIME NOT NULL
		)`

const createEmailEmbeddingChunks = `CREATE TABLE IF NOT EXISTS email_embedding_chunks (
			id           INTEGER PRIMARY KEY AUTOINCREMENT,
			message_id   TEXT NOT NULL,
			source_id    TEXT NOT NULL DEFAULT 'default-mail',
			account_id   TEXT NOT NULL DEFAULT 'default',
			local_id     TEXT,
			chunk_index  INTEGER NOT NULL DEFAULT 0,
			embedding    BLOB NOT NULL,
			content_hash TEXT NOT NULL,
			embedded_at  DATETIME NOT NULL,
			UNIQUE(local_id, chunk_index)
		)`

const createFolderSyncState = `CREATE TABLE IF NOT EXISTS folder_sync_state (
			folder      TEXT,
			uidvalidity INTEGER NOT NULL DEFAULT 0,
			uidnext     INTEGER NOT NULL DEFAULT 0,
			updated_at  DATETIME NOT NULL,
			source_id TEXT NOT NULL DEFAULT 'default-mail',
			account_id TEXT NOT NULL DEFAULT 'default',
			PRIMARY KEY(source_id,account_id,folder)
		)`

// SQLite cannot drop a primary key in place. Copy named columns (legacy
// column order varies) and preserve rowids for the external-content FTS index.
func (c *Cache) migrateMemberships() error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, spec := range []struct{ name, ddl string }{
		{"emails", createEmails},
		{"email_preview_bodies", createEmailPreviewBodies},
		{"email_classifications", createEmailClassifications},
		{"email_embeddings", createEmailEmbeddings},
		{"email_embedding_chunks", createEmailEmbeddingChunks},
		{"folder_sync_state", createFolderSyncState},
	} {
		var migrated bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_table_info(?) WHERE pk=1 AND name IN ('local_id','source_id'))`, spec.name).Scan(&migrated); err != nil {
			return err
		}
		if spec.name == "email_embedding_chunks" {
			if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM pragma_index_list(?) i
 WHERE i."unique" AND (SELECT group_concat(name) FROM pragma_index_info(i.name))='local_id,chunk_index')`, spec.name).Scan(&migrated); err != nil {
				return err
			}
		}
		if migrated {
			continue
		}
		if err := rebuildMembershipTable(tx, spec.name, spec.ddl); err != nil {
			return fmt.Errorf("migrate %s: %w", spec.name, err)
		}
	}
	return tx.Commit()
}

func rebuildMembershipTable(tx *sql.Tx, name, ddl string) error {
	var cols string
	if err := tx.QueryRow(`SELECT group_concat('"' || replace(name,'"','""') || '"', ',') FROM pragma_table_info(?)`, name).Scan(&cols); err != nil {
		return err
	}
	rows, err := tx.Query(`SELECT sql FROM sqlite_master WHERE tbl_name=? AND type IN ('index','trigger') AND sql IS NOT NULL`, name)
	if err != nil {
		return err
	}
	var restore []string
	defer rows.Close()
	for rows.Next() {
		var stmt string
		if err := rows.Scan(&stmt); err != nil {
			return err
		}
		restore = append(restore, stmt)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	temp := name + "_membership"
	if name != "email_embedding_chunks" {
		cols = "rowid," + cols
	}
	steps := []string{strings.Replace(ddl, "IF NOT EXISTS "+name, temp, 1),
		"INSERT INTO " + temp + " (" + cols + ") SELECT " + cols + " FROM " + name}
	if name != "folder_sync_state" {
		folder := "''"
		if name == "emails" {
			folder = "COALESCE(folder,'')"
		}
		steps = append(steps, "UPDATE "+temp+" SET local_id='mail:'||source_id||':'||account_id||':'||"+folder+"||':'||message_id WHERE local_id IS NULL OR local_id=''")
	}
	steps = append(steps, "DROP TABLE "+name, "ALTER TABLE "+temp+" RENAME TO "+name)
	for _, stmt := range append(steps, restore...) {
		if _, err := tx.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

// ForMailSync returns a view of the same database for mailbox maintenance.
// The owning cache retains responsibility for closing the connection.
func (c *Cache) ForMailSync(source models.SourceID, account models.AccountID) *Cache {
	if c == nil {
		return nil
	}
	return &Cache{db: c.db, source: source, account: account}
}

const accountFilter = " AND source_id = ? AND account_id = ?"

// Select a fixed statement so SQLite can use the source/account indexes
// for sync while legacy callers can still read a folder across accounts.
func (c *Cache) mailbox(folder, all, scoped string) (string, []any) {
	if c.source == "" {
		return all, []any{folder}
	}
	return scoped, []any{folder, c.source, c.account}
}

func (c *Cache) UpdateReadByLocalID(id string, read bool) error {
	_, err := c.db.Exec("UPDATE emails SET is_read=? WHERE local_id=?", read, id)
	return err
}

func (c *Cache) UpdateStarredByLocalID(id string, starred bool) error {
	_, err := c.db.Exec("UPDATE emails SET is_starred=? WHERE local_id=?", starred, id)
	return err
}
