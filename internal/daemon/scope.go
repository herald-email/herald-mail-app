package daemon

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
)

// The daemon opens one LocalBackend (the first configured mail source) and
// that profile's calendar providers. A caller-supplied scope can narrow these
// grants, never expand them or silently fall back to the primary mailbox.
type accountScope struct {
	source  models.SourceID
	account models.AccountID
}

type profileScope struct {
	mail      accountScope
	calendars map[accountScope]bool
}

func newProfileScope(cfg *config.Config) *profileScope {
	p := &profileScope{calendars: make(map[accountScope]bool)}
	for _, src := range cfg.NormalizedSources() {
		id := accountScope{models.SourceID(src.ID), models.AccountID(src.AccountID)}
		switch src.Kind {
		case string(models.SourceKindMail):
			if p.mail.source == "" {
				p.mail = id
			}
		case string(models.SourceKindCalendar):
			p.calendars[id] = true
		}
	}
	return p
}

func (p *profileScope) allowsMail(source models.SourceID, account models.AccountID, localIDs ...string) bool {
	if (source != "" && source != p.mail.source) || (account != "" && account != p.mail.account) {
		return false
	}
	for _, id := range localIDs {
		ref, ok := models.MessageRefFromLocalID(id)
		if !ok || ref.SourceID != p.mail.source || ref.AccountID != p.mail.account {
			return false
		}
	}
	return true
}

func (p *profileScope) allowsCalendar(ref models.EventRef) bool {
	id := accountScope{ref.SourceID, ref.AccountID}
	if !p.calendars[id] {
		return false
	}
	parsed, ok := models.EventRefFromLocalID(ref.LocalID)
	return ok && parsed.SourceID == ref.SourceID && parsed.AccountID == ref.AccountID
}

func forbidScope(w http.ResponseWriter) {
	writeError(w, http.StatusForbidden, "account scope is not available")
}

func (p *profileScope) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(q["source_id"]) > 1 || len(q["account_id"]) > 1 || len(q["local_id"]) > 1 {
			forbidScope(w)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/v1/calendar/") &&
			!p.allowsMail(models.SourceID(q.Get("source_id")), models.AccountID(q.Get("account_id")), q["local_id"]...) {
			forbidScope(w)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Legacy cache lookups can return a row without consulting request filters.
// Check the actual identity as well, including for unscoped requests.
func (s *Server) visibleEmail(email *models.EmailData) bool {
	if email == nil {
		return false
	}
	if s.profile == nil {
		return true
	}
	ref := email.MessageRef()
	return s.profile.allowsMail(ref.SourceID, ref.AccountID, ref.LocalID)
}

func (s *Server) visibleEmails(emails []*models.EmailData) []*models.EmailData {
	if s.profile == nil {
		return emails
	}
	out := make([]*models.EmailData, 0, len(emails))
	for _, email := range emails {
		if s.visibleEmail(email) {
			out = append(out, email)
		}
	}
	return out
}
