package cache

import (
	"database/sql"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// GetAIContextBodyByRef reads the full cached text and original HTML from the
// same scoped row before any model-specific truncation. Ordinary mail readers
// continue using the original cache APIs. Never fall back to a different
// account's identical Message-ID when a scoped row is missing.
func (c *Cache) GetAIContextBodyByRef(ref models.MessageRef) (string, error) {
	ref = ref.WithDefaults()
	var body, plain, html sql.NullString
	var sender, subject string
	err := c.db.QueryRow(`SELECT e.body_text,p.text_plain,p.text_html,e.sender,e.subject
 FROM emails e LEFT JOIN email_preview_bodies p
 ON p.message_id=e.message_id AND p.source_id=e.source_id AND p.account_id=e.account_id
 AND (p.local_id=e.local_id OR (p.local_id='mail:' || e.source_id || ':' || e.account_id || '::' || e.message_id
 AND NOT EXISTS (SELECT 1 FROM emails other WHERE other.message_id=e.message_id AND other.source_id=e.source_id AND other.account_id=e.account_id AND other.rowid<>e.rowid)))
 AND p.invalidated_at IS NULL AND p.uid_validity=e.uid_validity
 WHERE e.local_id=? AND e.message_id=? AND e.source_id=? AND e.account_id=? AND (?='' OR e.folder=?) AND (?=0 OR e.uid=?) AND (?=0 OR e.uid_validity=?) ORDER BY p.local_id=e.local_id DESC LIMIT 1`, ref.LocalID, ref.MessageID, ref.SourceID, ref.AccountID, ref.Folder, ref.Folder, ref.UID, ref.UID, ref.UIDValidity, ref.UIDValidity).Scan(&body, &plain, &html, &sender, &subject)
	if err != nil {
		return "", err
	}
	if err = aipolicy.CheckRetrieved(sender, subject, body.String, plain.String, html.String); err != nil {
		return "", err
	}
	if strings.TrimSpace(body.String) != "" {
		return body.String, nil
	}
	return plain.String, nil
}
