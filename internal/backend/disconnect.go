package backend

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/memory"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// PurgeDisconnectedCaches is called after closing the previous backend so no
// late provider result can refill the cache. Standalone calendars live in the
// first mail source's DB, and a previously single-source profile may also have
// an older base DB. Check each existing path without creating missing caches.
func PurgeDisconnectedCaches(profile *config.Config, configPath string, account models.AccountID, sourceIDs []models.SourceID) error {
	if profile == nil || (account == "" && len(sourceIDs) == 0) {
		return nil
	}
	paths := map[string]bool{}
	if base := strings.TrimSpace(profile.Cache.DatabasePath); base != "" {
		expanded, err := config.ExpandPath(base)
		if err != nil {
			return err
		}
		paths[expanded] = true
	}
	var mailSources []string
	for _, source := range profile.NormalizedSources() {
		if source.Kind == string(models.SourceKindMail) {
			mailSources = append(mailSources, source.ID)
		}
	}
	if len(mailSources) > 1 {
		for _, id := range mailSources {
			paths[derivedSourceCachePath(profile.Cache.DatabasePath, configPath, id)] = true
		}
	}
	var failures []error
	for path := range paths {
		if _, err := os.Stat(path); os.IsNotExist(err) {
			continue
		} else if err != nil {
			failures = append(failures, err)
			continue
		}
		db, err := cache.New(path)
		if err != nil {
			failures = append(failures, err)
			continue
		}
		if account != "" {
			failures = append(failures, db.PurgeAccountCache(account, sourceIDs))
		} else {
			for _, id := range sourceIDs {
				failures = append(failures, db.PurgeSourceCache(id))
			}
		}
		failures = append(failures, db.Close())
	}
	if profile.Memories.Directory != "" {
		store, err := memory.NewFileStore(profile.Memories.Directory)
		if err == nil {
			err = store.PurgeGenerated(context.Background(), account, sourceIDs)
		}
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}
