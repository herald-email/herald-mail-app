package daemon

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/backend"
)

func (s *Server) draftTarget(w http.ResponseWriter, r *http.Request) (uint32, string, bool) {
	mailSources := 0
	if s.cfg != nil {
		for _, source := range s.cfg.NormalizedSources() {
			if source.Kind == "mail" {
				mailSources++
			}
		}
	}
	if s.scopedMutationRequired() || mailSources > 1 {
		writeError(w, http.StatusBadRequest, "draft editing requires a single-account daemon profile")
		return 0, "", false
	}
	uid, err := strconv.ParseUint(r.PathValue("uid"), 10, 32)
	folders := r.URL.Query()["folder"]
	if len(folders) != 1 {
		writeError(w, http.StatusBadRequest, "one canonical draft folder is required")
		return 0, "", false
	}
	folder := folders[0]
	if err != nil || uid == 0 || strings.TrimSpace(folder) == "" {
		writeError(w, http.StatusBadRequest, "nonzero draft uid and canonical folder are required")
		return 0, "", false
	}
	return uint32(uid), folder, true
}

func (s *Server) handleReadDraft(w http.ResponseWriter, r *http.Request) {
	uid, folder, ok := s.draftTarget(w, r)
	if !ok {
		return
	}
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	draft, err := backend.ReadDraft(s.backend, uid, folder)
	if errors.Is(err, backend.ErrDraftNotFound) {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, draft)
}

func (s *Server) handleUpdateDraft(w http.ResponseWriter, r *http.Request) {
	uid, folder, ok := s.draftTarget(w, r)
	if !ok {
		return
	}
	var patch backend.DraftPatch
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&patch); err != nil || decoder.Decode(new(any)) != io.EOF ||
		(patch.To == nil && patch.CC == nil && patch.Subject == nil && patch.Body == nil) {
		writeError(w, http.StatusBadRequest, "at least one valid draft field is required")
		return
	}
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	replacement, err := backend.ReplaceTextDraft(s.backend, uid, folder, patch)
	switch {
	case errors.Is(err, backend.ErrDraftNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, backend.ErrDraftUneditable), errors.Is(err, backend.ErrDraftReplacement):
		writeError(w, http.StatusConflict, err.Error())
	case err != nil:
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeJSON(w, http.StatusOK, replacement)
	}
}
