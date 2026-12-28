package daemon

import (
	"net/http"
	"net/url"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// MCP can search several configured databases. This private, read-only route
// never changes the daemon's primary account or accepts a path from a client.
func (s *Server) handleMCPRead(w http.ResponseWriter, r *http.Request) {
	if s.cfg == nil || s.cache == nil || s.cfg.CheckSharing("mcp") != nil {
		forbidScope(w)
		return
	}
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		forbidScope(w)
		return
	}
	for _, v := range q {
		if len(v) != 1 {
			forbidScope(w)
			return
		}
	}
	scope := readScopeFromRequest(r)
	if scope.localID == "" || scope.sourceID == "" || scope.accountID == "" || scope.folder == "" {
		forbidScope(w)
		return
	}
	ref := scope.messageRef(r.PathValue("id"))
	if constrainUID(r, &ref) != nil || ref.UID == 0 || ref.UIDValidity == 0 {
		forbidScope(w)
		return
	}
	for _, src := range s.cfg.NormalizedSources() {
		if src.Kind != "mail" || src.ID != string(ref.SourceID) || src.AccountID != string(ref.AccountID) {
			continue
		}
		db := s.cache
		if q.Get("cache") == "source" {
			db, err = cache.OpenReadOnly(backend.SourceCachePath(s.cfg.Cache.DatabasePath, s.configPath, src.ID))
			if err != nil {
				forbidScope(w)
				return
			}
			defer db.Close()
		}
		e, err := db.ResolveUniqueRef(ref)
		if err != nil || e.MessageRef() != ref {
			forbidScope(w)
			return
		}
		provider, err := backend.DefaultSourceRegistry().Open(r.Context(), src, backend.SourceDeps{ProfileConfig: s.cfg, ConfigPath: s.configPath, Cache: db})
		if err != nil || provider.Mail == nil {
			forbidScope(w)
			return
		}
		defer provider.Mail.Close()
		var response any
		switch r.PathValue("operation") {
		case "body":
			body, err := provider.Mail.FetchMessageNoCache(r.Context(), ref)
			if err != nil || body == nil {
				forbidScope(w)
				return
			}
			response = &models.EmailBody{MessageID: ref.MessageID, TextPlain: body.TextPlain, TextHTML: body.TextHTML}
		case "parts":
			reader, ok := provider.Mail.(models.PartReader)
			if !ok {
				forbidScope(w)
				return
			}
			var selectors []models.PartSelector
			switch q.Get("mode") {
			case "read":
				selectors = []models.PartSelector{{ID: q.Get("part_id"), Filename: q.Get("filename")}}
			case "list":
			default:
				forbidScope(w)
				return
			}
			parts, err := reader.ReadParts(r.Context(), ref, selectors)
			if err != nil {
				forbidScope(w)
				return
			}
			response = models.PartResponse{Ref: ref, Parts: parts}
		default:
			forbidScope(w)
			return
		}
		if _, err = db.ResolveUniqueRef(ref); err != nil || s.cfg.CheckSharing("mcp") != nil || r.Context().Err() != nil {
			forbidScope(w)
			return
		}
		writeJSON(w, http.StatusOK, response)
		return
	}
	forbidScope(w)
}
