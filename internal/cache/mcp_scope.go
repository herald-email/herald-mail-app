package cache

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/searchquery"
)

// OpenReadOnly opens an existing cache without migrations or creating a database.
func OpenReadOnly(path string) (*Cache, error) {
	return openExisting(path, "ro")
}

// OpenClassificationCache opens only an existing private database after write approval.
func OpenClassificationCache(path string) (*Cache, error) { return openExisting(path, "rw") }

func openExisting(path, mode string) (*Cache, error) {
	files, err := inspectCacheFiles(path)
	if err != nil {
		return nil, err
	}
	if len(files) == 0 || files[0].path != path {
		return nil, os.ErrNotExist
	}
	for _, file := range files {
		if file.info.Mode().Perm()&0o077 != 0 {
			return nil, fmt.Errorf("cache requires private file permissions")
		}
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	uri := url.URL{Scheme: "file", Path: absolute, RawQuery: "mode=" + mode + "&_busy_timeout=5000"}
	db, err := sql.Open(privateSQLiteDriver, uri.String())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &Cache{db: db}, nil
}

// SearchScopedMail restricts the query before ordering and limiting results.
func (c *Cache) SearchScopedMail(sourceID, accountID, folder, query string, senderOnly bool, limit int) ([]*models.EmailData, error) {
	// Use a bound JSON array of escaped LIKE alternatives. Every keyword
	// group must match at least one sender or subject variant. A sender-only
	// query uses a single escaped literal substring instead.
	var groups [][]string
	if !senderOnly {
		groups = searchquery.TermVariantGroups(query)
		if len(groups) == 0 {
			return nil, nil
		}
		for _, group := range groups {
			for i, term := range group {
				group[i] = "%" + escapeLike(term) + "%"
			}
		}
	}
	patterns, err := json.Marshal(groups)
	if err != nil {
		return nil, err
	}
	rows, err := c.db.Query(`SELECT source_id, account_id, COALESCE(local_id,''), COALESCE(uid_validity,0), message_id, COALESCE(uid,0), sender, subject, date, size, has_attachments, folder, COALESCE(is_read,0), COALESCE(is_starred,0), COALESCE(is_draft,0)
 FROM emails WHERE source_id=? AND account_id=? AND (?='' OR folder=?)
 AND CASE WHEN ? THEN sender LIKE ? ESCAPE '\'
 ELSE NOT EXISTS (
  SELECT 1 FROM json_each(?) AS term_group WHERE NOT EXISTS (
   SELECT 1 FROM json_each(term_group.value) AS pattern
   WHERE sender LIKE pattern.value ESCAPE '\' OR subject LIKE pattern.value ESCAPE '\'
  )
 ) END
 ORDER BY date DESC, local_id LIMIT ?`, sourceID, accountID, folder, folder, senderOnly, "%"+escapeLike(query)+"%", string(patterns), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanScopedEmailRows(rows)
}

type MailSyncObservation struct {
	LastSuccess *time.Time `json:"last_successful_sync"`
	LastAttempt time.Time  `json:"last_attempt,omitempty"`
	State       string     `json:"state"`
	ServerCount *int       `json:"server_count,omitempty"`
}

func syncObservationKey(sourceID, accountID, folder string) string {
	key, _ := json.Marshal([]string{sourceID, accountID, folder})
	return "mail_sync_observation:" + string(key)
}

// RecordMailSync stores observations only when normal sync work occurs.
func (c *Cache) RecordMailSync(sourceID, accountID, folder, state string, serverCount *int) error {
	key := syncObservationKey(sourceID, accountID, folder)
	now := time.Now().UTC()
	observation := MailSyncObservation{LastAttempt: now, State: state}
	if state == "synced" || state == "partial" {
		observation.LastSuccess = &now
		observation.ServerCount = serverCount
	}
	data, err := json.Marshal(observation)
	if err != nil {
		return err
	}
	if observation.LastSuccess != nil {
		return c.SetMetadata(key, string(data))
	}
	// A connection failure must retain the last successful observation. Update
	// only the attempt fields atomically, including when another process syncs.
	_, err = c.db.Exec(`INSERT INTO cache_metadata (key,value,updated_at) VALUES (?,?,?) ON CONFLICT(key) DO UPDATE SET value=json_set(cache_metadata.value,'$.state',?,'$.last_attempt',?),updated_at=excluded.updated_at`, key, string(data), now.Format(time.RFC3339Nano), state, now.Format(time.RFC3339Nano))
	return err
}

func (c *Cache) MailSyncObservation(sourceID, accountID, folder string) (MailSyncObservation, error) {
	var observation MailSyncObservation
	raw, found, err := c.GetMetadata(syncObservationKey(sourceID, accountID, folder))
	if err != nil || !found {
		return observation, err
	}
	err = json.Unmarshal([]byte(raw), &observation)
	return observation, err
}

type CachedMailFolder struct {
	Folder       string `json:"folder"`
	CachedCount  int    `json:"cached_count"`
	Listed       bool   `json:"listed"`
	SyncObserved bool   `json:"sync_observed"`
}

type MailFolderInventory struct {
	Folders    []string  `json:"folders"`
	ObservedAt time.Time `json:"observed_at"`
}

func mailInventoryKey(sourceID, accountID string) string {
	key, _ := json.Marshal([]string{sourceID, accountID})
	return "mail_folder_inventory:" + string(key)
}

// StoreScopedMailFolderList records provider-listed folders with their source identity.
func (c *Cache) StoreScopedMailFolderList(sourceID, accountID string, folders []string) error {
	raw, err := json.Marshal(MailFolderInventory{Folders: folders, ObservedAt: time.Now().UTC()})
	if err != nil {
		return err
	}
	return c.SetMetadata(mailInventoryKey(sourceID, accountID), string(raw))
}

func (c *Cache) ScopedMailFolderInventory(sourceID, accountID string) (MailFolderInventory, error) {
	var inventory MailFolderInventory
	raw, found, err := c.GetMetadata(mailInventoryKey(sourceID, accountID))
	if err != nil || !found {
		return inventory, err
	}
	err = json.Unmarshal([]byte(raw), &inventory)
	return inventory, err
}

// ScopedMailFolders combines source-bound provider inventory and cached rows.
// Legacy unscoped folder lists do not establish ownership of empty folders.
func (c *Cache) ScopedMailFolders(sourceID, accountID string) ([]CachedMailFolder, error) {
	inventory, err := c.ScopedMailFolderInventory(sourceID, accountID)
	if err != nil {
		return nil, err
	}
	known := make(map[string]CachedMailFolder)
	for _, name := range inventory.Folders {
		if name != "" {
			known[name] = CachedMailFolder{Folder: name, Listed: true}
		}
	}
	// Include attempted folders when the provider LIST failed too. The listed
	// and sync_observed flags distinguish confirmed inventory from attempts.
	identity, _ := json.Marshal([]string{sourceID, accountID})
	prefix := "mail_sync_observation:" + strings.TrimSuffix(string(identity), "]") + ","
	observations, err := c.db.Query(`SELECT key,value FROM cache_metadata WHERE key LIKE ? ESCAPE '\'`, escapeLike(prefix)+"%")
	if err != nil {
		return nil, err
	}
	for observations.Next() {
		var key, value string
		if err := observations.Scan(&key, &value); err != nil {
			return nil, errors.Join(err, observations.Close())
		}
		var scope []string
		var observation MailSyncObservation
		if json.Unmarshal([]byte(strings.TrimPrefix(key, "mail_sync_observation:")), &scope) == nil && len(scope) == 3 && scope[0] == sourceID && scope[1] == accountID && json.Unmarshal([]byte(value), &observation) == nil {
			folder := known[scope[2]]
			folder.Folder = scope[2]
			folder.SyncObserved = true
			known[scope[2]] = folder
		}
	}
	if err := observations.Err(); err != nil {
		return nil, errors.Join(err, observations.Close())
	}
	if err := observations.Close(); err != nil {
		return nil, err
	}
	rows, err := c.db.Query(`SELECT folder, COUNT(*) FROM emails WHERE source_id=? AND account_id=? AND folder!='' GROUP BY folder`, sourceID, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var count int
		if err := rows.Scan(&name, &count); err != nil {
			return nil, err
		}
		folder := known[name]
		folder.Folder = name
		folder.CachedCount = count
		known[name] = folder
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	folders := make([]CachedMailFolder, 0, len(known))
	for _, folder := range known {
		folders = append(folders, folder)
	}
	sort.Slice(folders, func(i, j int) bool { return folders[i].Folder < folders[j].Folder })
	return folders, nil
}
