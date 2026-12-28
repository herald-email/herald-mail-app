package cache

import (
	"database/sql"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
)

// AIThread keeps every membership, including multiple UIDs with the same Message-ID.
func (c *Cache) AIThread(source, account, folder, subject string) ([]*models.EmailData, error) {
	rows, err := c.db.Query(`SELECT source_id, account_id, local_id, COALESCE(uid_validity,0), message_id, COALESCE(uid,0), sender,subject,date,size,has_attachments,folder,COALESCE(is_read,0),COALESCE(is_starred,0),COALESCE(is_draft,0)
 FROM emails WHERE source_id=? AND account_id=? AND folder=? AND `+normalizeSubjectSQL+`=? ORDER BY date DESC, local_id`, source, account, folder, normalizeSubjectGo(subject))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanScopedEmailRows(rows)
}

// CommitAIClassification checks identity and the inputs to inference in the
// same statement as the write. Custom results use the local key too.
func (c *Cache) CommitAIClassification(e *models.EmailData, promptID int64, result string) error {
	const match = ` FROM emails WHERE local_id=? AND message_id=? AND source_id=? AND account_id=? AND folder=? AND coalesce(uid,0)=? AND coalesce(uid_validity,0)=? AND sender=? AND subject=?`
	stamp := time.Now().Format(time.RFC3339)
	var res sql.Result
	var err error
	if promptID == 0 {
		res, err = c.db.Exec(`INSERT OR REPLACE INTO email_classifications (message_id,source_id,account_id,local_id,category,classified_at) SELECT message_id,source_id,account_id,local_id,?,?`+match, result, stamp, e.LocalID, e.MessageID, e.SourceID, e.AccountID, e.Folder, e.UID, e.UIDValidity, e.Sender, e.Subject)
	} else {
		res, err = c.db.Exec(`INSERT OR REPLACE INTO custom_categories(message_id,prompt_id,result,classified_at) SELECT local_id,?,?,?`+match, promptID, result, stamp, e.LocalID, e.MessageID, e.SourceID, e.AccountID, e.Folder, e.UID, e.UIDValidity, e.Sender, e.Subject)
	}
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return sql.ErrNoRows
	}
	return nil
}
