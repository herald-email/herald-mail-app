package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/models"
)

// PurgeGenerated removes unmodified generated records whose entire evidence
// belongs to the disconnected scope. Retain user corrections, pins, external
// notes, and mixed or unverified records for manual review.
func (s *FileStore) PurgeGenerated(ctx context.Context, account models.AccountID, sourceIDs []models.SourceID) error {
	root, err := os.OpenRoot(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	events, err := s.ReadControlEvents(ctx)
	if err != nil {
		return err
	}
	controlled := map[string]bool{}
	for _, event := range events {
		controlled[event.MemoryID] = true
	}
	sources := map[string]bool{}
	for _, id := range sourceIDs {
		if id != "" {
			sources[string(id)] = true
		}
	}
	return fs.WalkDir(root.FS(), "records", func(path string, d fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, os.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), "mem_") || filepath.Ext(path) != ".json" {
			return nil
		}
		data, err := root.ReadFile(filepath.FromSlash(path))
		if err != nil {
			return err
		}
		data, err = s.openStoreFile(filepath.ToSlash(path), data)
		if err != nil {
			return err
		}
		var item Memory
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		if controlled[item.ID] || !item.generatedForScope(account, sources) {
			return nil
		}
		// Keep imports and edited JSON, including unknown user fields. Only
		// unlink the exact canonical path and format produced by Append.
		if filepath.Join(s.root, filepath.FromSlash(path)) != s.pathFor(item) {
			return nil
		}
		canonical, err := json.MarshalIndent(item, "", "  ")
		if err != nil || !bytes.Equal(data, append(canonical, '\n')) {
			return err
		}
		return root.Remove(filepath.FromSlash(path))
	})
}

func (m Memory) generatedForScope(account models.AccountID, sources map[string]bool) bool {
	if len(m.Evidence) == 0 || m.PromptVersion != PromptVersionHeuristicV1 || m.Details.ExtractionPrompt != PromptVersionHeuristicV1 || m.Details.GeneratedSummary == "" || m.ID != DeterministicID(m) || !m.CreatedAt.Equal(m.UpdatedAt) {
		return false
	}
	for _, e := range m.Evidence {
		if e.SourceType != SourceEmail && e.SourceType != SourceSentEmail && e.SourceType != SourceCalendar {
			return false
		}
		if account != "" && e.AccountID != string(account) {
			return false
		}
		if !sources[e.SourceID] {
			return false
		}
	}
	return true
}
