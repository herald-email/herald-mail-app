package cache

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/herald-email/herald-mail-app/internal/models"
)

// EnsureGeneration runs after SELECT, before any UID is trusted. A zero
// UIDNEXT is a fence, never a successful incremental cursor.
func (c *Cache) EnsureGeneration(folder string, validity uint32) (uint32, error) {
	if validity == 0 {
		return 0, fmt.Errorf("mailbox has no UIDVALIDITY")
	}
	v, n, err := c.GetFolderSyncState(folder)
	if err != nil {
		return 0, err
	}
	var inconsistent bool
	if err = c.db.QueryRow(`SELECT EXISTS(SELECT 1 FROM emails WHERE folder=? AND source_id=? AND account_id=? AND uid_validity<>?)`, folder, c.source, c.account, validity).Scan(&inconsistent); err != nil {
		return 0, err
	}
	if v != validity || inconsistent {
		if err := c.clearGeneration(folder, validity); err != nil {
			return 0, err
		}
		return 0, nil
	}
	return n, nil
}

func (c *Cache) clearGeneration(folder string, validity uint32) error {
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	const members = `SELECT local_id FROM emails WHERE folder=? AND (?='' OR (source_id=? AND account_id=?))`
	args := []any{folder, c.source, c.source, c.account}
	// Match orphaned canonical keys by equality, including folder names
	// containing colons. Folderless rows lose provenance on a reset.
	const derived = ` WHERE ((?='' OR (source_id=? AND account_id=?))
 AND local_id='mail:'||source_id||':'||account_id||':'||?||':'||message_id)
 OR local_id IN (` + members + `) OR
 ((local_id IS NULL OR local_id='mail:'||source_id||':'||account_id||'::'||message_id)
 AND (source_id,account_id,message_id) IN (SELECT source_id,account_id,message_id FROM emails WHERE local_id IN (` + members + `)))`
	bindings := append([]any{c.source, c.source, c.account, folder}, args...)
	bindings = append(bindings, args...)
	for _, query := range []string{
		"DELETE FROM email_preview_bodies" + derived,
		"DELETE FROM email_classifications" + derived,
		"DELETE FROM email_embeddings" + derived,
		"DELETE FROM email_embedding_chunks" + derived,
	} {
		if _, err = tx.Exec(query, bindings...); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(`DELETE FROM custom_categories WHERE message_id IN (`+members+`)`, args...); err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM emails WHERE folder=? AND (?='' OR (source_id=? AND account_id=?))`, args...); err != nil {
		return err
	}
	if validity != 0 {
		if _, err = tx.Exec(`INSERT OR REPLACE INTO folder_sync_state(source_id,account_id,folder,uidvalidity,uidnext,updated_at) VALUES(?,?,?,?,0,CURRENT_TIMESTAMP)`, c.source, c.account, folder, validity); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// A replay may arrive without the local ID after the first copy was
// expunged. The copy key still owns this UID and its derived data.
func preserveCopy(tx *sql.Tx, ref models.MessageRef) (models.MessageRef, error) {
	if ref.UID == 0 || ref.UIDValidity == 0 {
		return ref, nil
	}
	canonical := ref
	canonical.LocalID = ""
	canonical = canonical.WithDefaults()
	copyID := ref.IMAPCopyID()
	if ref.LocalID != canonical.LocalID && ref.LocalID != copyID {
		return ref, nil
	}
	var exists bool
	err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM emails WHERE local_id=? AND uid=? AND uid_validity=? AND folder=? AND account_id=? AND source_id=? AND message_id=?)`, copyID, ref.UID, ref.UIDValidity, ref.Folder, ref.AccountID, ref.SourceID, ref.MessageID).Scan(&exists)
	if err != nil || !exists {
		return ref, err
	}
	ref.LocalID = copyID
	_, err = tx.Exec(`DELETE FROM emails WHERE local_id=? AND uid=? AND uid_validity=? AND folder=? AND account_id=? AND source_id=? AND message_id=?`, canonical.LocalID, ref.UID, ref.UIDValidity, ref.Folder, ref.AccountID, ref.SourceID, ref.MessageID)
	return ref, err
}

func (c *Cache) verifyFTS(rebuild bool) error {
	const check = `INSERT INTO emails_fts(emails_fts,rank) VALUES('integrity-check',1)`
	if !rebuild {
		if _, err := c.db.Exec(check); err == nil {
			return nil
		}
	}
	tx, err := c.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.Exec(`INSERT INTO emails_fts(emails_fts) VALUES('rebuild')`); err != nil {
		return fmt.Errorf("rebuild FTS: %w", err)
	}
	if _, err = tx.Exec(check); err != nil {
		return fmt.Errorf("verify rebuilt FTS: %w", err)
	}
	return tx.Commit()
}

func (c *Cache) UpdateMembershipFlag(ref models.MessageRef, star, add bool) error {
	column := "is_read"
	if star {
		column = "is_starred"
	}
	res, err := c.db.Exec("UPDATE emails SET "+column+"=? WHERE local_id=? AND source_id=? AND account_id=? AND folder=? AND uid=? AND uid_validity=? AND message_id=?", add, ref.LocalID, ref.SourceID, ref.AccountID, ref.Folder, ref.UID, ref.UIDValidity, ref.MessageID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("message changed during flag update")
	}
	return nil
}

// DeleteReconciled applies a snapshot only to the generation that produced it.
func (c *Cache) DeleteReconciled(folder string, validity uint32, uids []uint32, legacy []string) error {
	ids, err := json.Marshal(uids)
	if err != nil {
		return err
	}
	names, err := json.Marshal(legacy)
	if err != nil {
		return err
	}
	_, err = c.db.Exec(`DELETE FROM emails WHERE folder=? AND source_id=? AND account_id=? AND uid_validity=?
 AND (uid IN (SELECT value FROM json_each(?)) OR (COALESCE(uid,0)=0 AND message_id IN (SELECT value FROM json_each(?))))`, folder, c.source, c.account, validity, string(ids), string(names))
	return err
}
