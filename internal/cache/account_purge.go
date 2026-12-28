package cache

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/models"
)

// PurgeAccountCache only affects this cache. It never calls a provider.
func (c *Cache) PurgeAccountCache(accountID models.AccountID, sourceIDs []models.SourceID) error {
	if c == nil || c.db == nil || accountID == "" {
		return nil
	}
	return c.purgeScope(models.NormalizeAccountID(accountID), sourceIDs)
}

// PurgeSourceCache handles unpairing one service from a retained account.
func (c *Cache) PurgeSourceCache(sourceID models.SourceID) error {
	if sourceID == "" {
		return nil
	}
	return c.purgeScope("", []models.SourceID{sourceID})
}

func (c *Cache) purgeScope(account models.AccountID, sourceIDs []models.SourceID) error {
	var args []any
	var scopes []string
	if account != "" {
		scopes = append(scopes, "account_id = ?")
		args = append(args, account)
	}
	for _, id := range sourceIDs {
		if id == "" {
			continue
		}
		if account != "" {
			// Legacy rows may only have source scope. A supplied source ID
			// must never override a different explicit owner.
			scopes = append(scopes, "(source_id = ? AND COALESCE(account_id,'') IN ('','default'))")
		} else {
			scopes = append(scopes, "source_id = ?")
		}
		args = append(args, id)
	}
	scope := strings.Join(scopes, " OR ")

	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck
	if _, err := tx.Exec("PRAGMA secure_delete=ON"); err != nil {
		return err
	}
	if err := purgeContactContributions(tx, scope, args); err != nil {
		return fmt.Errorf("purge contacts: %w", err)
	}
	// Older builds only cached folder names. Remove names associated
	// exclusively with the removed mail, preserving common names like INBOX.
	// Sync cursors already have owners, including the default account.
	sources, err := json.Marshal(sourceIDs)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM folder_list_cache WHERE folder IN (
 SELECT folder FROM emails GROUP BY folder HAVING MIN(
 (?1<>'' AND account_id=?1) OR
 ((?1='' OR account_id IN ('','default')) AND source_id<>'' AND source_id IN (SELECT value FROM json_each(?2)))
 )=1)`, account, string(sources)); err != nil {
		return fmt.Errorf("purge folder names: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM custom_categories WHERE message_id IN (
 SELECT local_id FROM emails WHERE (?1<>'' AND account_id=?1) OR
 ((?1='' OR account_id IN ('','default')) AND source_id<>'' AND source_id IN (SELECT value FROM json_each(?2))))`, account, string(sources)); err != nil {
		return err
	}
	for _, table := range []string{"custom_categories", "rule_action_log"} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE message_id IN (SELECT message_id FROM emails WHERE "+scope+")", args...); err != nil {
			return fmt.Errorf("purge %s: %w", table, err)
		}
	}
	for _, id := range sourceIDs {
		if id == "" {
			continue
		}
		prefix := "gmail_api_history:" + string(id) + ":"
		if account != "" {
			prefix += string(account) + ":"
		}
		if _, err := tx.Exec("DELETE FROM cache_metadata WHERE instr(key,?)=1", prefix); err != nil {
			return err
		}
	}
	for _, table := range []string{
		"emails", "email_classifications", "email_preview_bodies", "email_embeddings",
		"email_embedding_chunks", "folder_sync_state", "calendar_collections",
		"calendar_events", "cleanup_rules",
	} {
		if _, err := tx.Exec("DELETE FROM "+table+" WHERE "+scope, args...); err != nil {
			return fmt.Errorf("purge %s: %w", table, err)
		}
	}
	// Scoped observations follow the same account/source ownership policy as mail rows.
	rows, err := tx.Query(`SELECT key FROM cache_metadata WHERE key GLOB 'mail_folder_inventory:*' OR key GLOB 'mail_sync_observation:*'`)
	if err != nil {
		return err
	}
	var keys []string
	for rows.Next() {
		var key string
		if err := rows.Scan(&key); err != nil {
			return errors.Join(err, rows.Close())
		}
		_, payload, _ := strings.Cut(key, ":")
		var identity []string
		if json.Unmarshal([]byte(payload), &identity) != nil || len(identity) < 2 {
			continue
		}
		if account != "" && identity[1] == string(account) {
			keys = append(keys, key)
			continue
		}
		if account != "" && identity[1] != "" && identity[1] != "default" {
			continue
		}
		for _, source := range sourceIDs {
			if identity[0] == string(source) {
				keys = append(keys, key)
				break
			}
		}
	}
	if err := rows.Err(); err != nil {
		return errors.Join(err, rows.Close())
	}
	if err := rows.Close(); err != nil {
		return err
	}
	for _, key := range keys {
		if _, err := tx.Exec(`DELETE FROM cache_metadata WHERE key=?`, key); err != nil {
			return err
		}
	}
	var fts bool
	if err := tx.QueryRow("SELECT EXISTS (SELECT 1 FROM sqlite_master WHERE name='emails_fts')").Scan(&fts); err != nil {
		return err
	}
	if fts {
		if _, err := tx.Exec(`INSERT INTO emails_fts(emails_fts) VALUES('rebuild')`); err != nil {
			return fmt.Errorf("purge search index: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	var busy, log, checkpointed int
	if err := c.db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &log, &checkpointed); err != nil {
		return fmt.Errorf("checkpoint account purge: %w", err)
	}
	if busy != 0 {
		return fmt.Errorf("records removed, close other cache readers to finish WAL cleanup")
	}
	return nil
}

// Legacy contacts did not track origin. Recover sender contributions from
// retained envelopes before deleting them. Scoped IMAP counts take priority.
func recoverContactSources(tx *sql.Tx) error {
	rows, err := tx.Query(`SELECT account_id,source_id,sender,MIN(date),MAX(date),COUNT(*)
		FROM emails WHERE sender IS NOT NULL AND sender != '' GROUP BY account_id,source_id,sender`)
	if err != nil {
		return err
	}
	defer rows.Close()
	stmt, err := tx.Prepare(`INSERT OR IGNORE INTO contact_sources
		(email, account_id, source_id, display_name, first_seen, last_seen, email_count, sent_count)
		SELECT email, ?, ?, ?, COALESCE(?,first_seen), COALESCE(?,last_seen), ?, 0 FROM contacts WHERE email=?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for rows.Next() {
		var account, source, sender string
		var first, last sql.NullString
		var n int
		if err := rows.Scan(&account, &source, &sender, &first, &last, &n); err != nil {
			return err
		}
		email, name := extractEmailAddress(sender), ""
		if parsed, err := mail.ParseAddress(sender); err == nil {
			email, name = parsed.Address, parsed.Name
		}
		if _, err := stmt.Exec(account, source, name, first, last, n, strings.ToLower(email)); err != nil {
			return err
		}
	}
	return rows.Err()
}

func purgeContactContributions(tx *sql.Tx, scope string, args []any) error {
	if err := recoverContactSources(tx); err != nil {
		return err
	}
	// Keep user annotations, but invalidate all enrichment built from the
	// removed account, even when another source still owns this address.
	if _, err := tx.Exec(`UPDATE contacts SET
		company='',topics='[]',enriched_at=NULL,embedding=NULL,
		display_name='',email_count=0,sent_count=0,
		first_seen=CURRENT_TIMESTAMP,last_seen=CURRENT_TIMESTAMP
		WHERE email IN (SELECT email FROM contact_sources WHERE `+scope+")", args...); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM contacts WHERE notes='' AND COALESCE(carddav_uid,'')=''
		AND email IN (SELECT email FROM contact_sources WHERE `+scope+`)
		AND NOT EXISTS (SELECT 1 FROM contact_sources WHERE contact_sources.email=contacts.email AND NOT (`+scope+"))", append(args, args...)...); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE contacts SET (display_name,first_seen,last_seen,email_count,sent_count)=(
		SELECT MAX(display_name),MIN(first_seen),MAX(last_seen),SUM(email_count),SUM(sent_count)
		FROM contact_sources WHERE contact_sources.email=contacts.email AND NOT (`+scope+`))
		WHERE email IN (SELECT email FROM contact_sources WHERE `+scope+`)
		AND EXISTS (SELECT 1 FROM contact_sources WHERE contact_sources.email=contacts.email AND NOT (`+scope+"))", append(append(args, args...), args...)...); err != nil {
		return err
	}
	_, err := tx.Exec("DELETE FROM contact_sources WHERE "+scope, args...)
	return err
}
