package mcpserver

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
)

type aiSelection struct {
	db     *cache.Cache
	rows   []*models.EmailData
	bodies []string
	owned  bool
}

func (s *aiSelection) close() {
	if s.owned {
		_ = s.db.Close()
		s.owned = false
	}
}

func (s *aiSelection) current(ctx context.Context, cfg *config.Config, write bool) bool {
	if ctx.Err() != nil || cfg.CheckSharing("ai") != nil || cfg.CheckSharing("mcp") != nil || write && cfg.CheckSharing("mcp_write") != nil {
		return false
	}
	for i, e := range s.rows {
		row, err := s.db.ResolveUniqueRef(e.MessageRef())
		if err != nil || row.MessageRef() != e.MessageRef() || row.Sender != e.Sender || row.Subject != e.Subject {
			return false
		}
		if s.bodies != nil {
			body, err := s.db.GetAIContextBodyByRef(e.MessageRef())
			if err != nil || body != s.bodies[i] {
				return false
			}
		}
	}
	return ctx.Err() == nil
}

func (s *aiSelection) captureBodies() error {
	s.bodies = make([]string, len(s.rows))
	for i, e := range s.rows {
		body, err := s.db.GetAIContextBodyByRef(e.MessageRef())
		if err != nil {
			return err
		}
		s.bodies[i] = body
	}
	return nil
}

var errSelection = errors.New("message selection unavailable or ambiguous")

// Resolve legacy requests across configured stores. A thread must belong to
// one source and mailbox. An optional message reference anchors its selection.
func selectAI(c *cache.Cache, cfg *config.Config, path string, req mcp.CallToolRequest, id, subject string) (*aiSelection, error) {
	ref, err := membershipRequest(req, id)
	if err != nil {
		return nil, errSelection
	}
	thread := req.Params.Name == "summarise_thread"
	if thread {
		if strings.TrimSpace(subject) == "" {
			return nil, errSelection
		}
		if ref.Folder == "" {
			ref.Folder = "INBOX"
		}
	} else if strings.TrimSpace(id) == "" {
		return nil, errSelection
	}
	var selected *aiSelection
	success := false
	defer func() {
		if !success && selected != nil {
			selected.close()
		}
	}()

	for _, scope := range configuredMailScopes(cfg, path, c) {
		src := scope.source
		if ref.SourceID != "" && string(ref.SourceID) != src.ID || ref.AccountID != "" && string(ref.AccountID) != src.AccountID {
			continue
		}

		target := ref
		target.SourceID = models.SourceID(src.ID)
		target.AccountID = models.AccountID(src.AccountID)
		db := c
		if !scope.primary && scope.path != "" {
			open := cache.OpenReadOnly
			if req.Params.Name == "classify_email" || req.Params.Name == "classify_email_custom" {
				open = cache.OpenClassificationCache
			}
			other, openErr := open(scope.path)
			if openErr == nil {
				db = other
			} else if !errors.Is(openErr, os.ErrNotExist) {
				return nil, errSelection
			}
		}
		candidate := &aiSelection{db: db, owned: db != c}
		if thread {
			rows, e := db.AIThread(src.ID, src.AccountID, target.Folder, subject)
			if e != nil {
				candidate.close()
				return nil, errSelection
			}
			candidate.rows = rows
			if id != "" || target.LocalID != "" || target.UID != 0 || target.UIDValidity != 0 {
				anchor, e := db.ResolveUniqueRef(target)
				found := false
				if e == nil {
					for _, row := range rows {
						if row.MessageRef() == anchor.MessageRef() {
							found = true
							break
						}
					}
				}
				if !found {
					candidate.close()
					if e != nil && !errors.Is(e, sql.ErrNoRows) {
						return nil, errSelection
					}
					continue
				}
			}
		} else {
			row, e := db.ResolveUniqueRef(target)
			if e == nil {
				candidate.rows = []*models.EmailData{row}
			} else if !errors.Is(e, sql.ErrNoRows) {
				candidate.close()
				return nil, errSelection
			}
		}
		if len(candidate.rows) == 0 {
			candidate.close()
			continue
		}
		if selected != nil {
			candidate.close()
			return nil, errSelection
		}
		selected = candidate
	}
	if selected == nil {
		return nil, errSelection
	}
	success = true
	return selected, nil
}
