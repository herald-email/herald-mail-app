package daemon

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/herald-email/herald-mail-app/internal/ai"
	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/cleanup"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/logger"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/retrieval"
	rulesengine "github.com/herald-email/herald-mail-app/internal/rules"
)

// Server is the HTTP daemon that exposes the email backend over a REST+SSE API.
type Server struct {
	cfg           *config.Config
	configPath    string
	backend       backend.Backend
	cache         *cache.Cache
	classifier    ai.AIClient
	broadcaster   *Broadcaster
	httpSrv       *http.Server
	endpoint      daemonapi.Endpoint
	access        daemonapi.Access
	profile       *profileScope
	lifetime      context.Context
	cancelStreams context.CancelFunc
	startTime     time.Time
	log           *logger.Logger
	draftMu       sync.Mutex
}

func decodeDryRunRequest(r *http.Request) (models.RuleDryRunRequest, error) {
	var req models.RuleDryRunRequest
	if r.Body == nil {
		return req, nil
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		return req, err
	}
	return req, nil
}

func (s *Server) dryRunEmailsAndClassifications(req models.RuleDryRunRequest) ([]*models.EmailData, map[string]string, error) {
	folders := []string{req.Folder}
	if req.AllFolders {
		cachedFolders, err := s.cache.GetCachedFolders()
		if err != nil {
			return nil, nil, err
		}
		folders = cachedFolders
	}
	if len(folders) == 0 || folders[0] == "" {
		folders = []string{"INBOX"}
	}

	var emails []*models.EmailData
	classifications := make(map[string]string)
	for _, folder := range folders {
		folderEmails, err := s.cache.GetEmailsSortedByDate(folder)
		if err != nil {
			return nil, nil, err
		}
		emails = append(emails, folderEmails...)
		folderClassifications, err := s.cache.GetClassifications(folder)
		if err != nil {
			return nil, nil, err
		}
		for id, category := range folderClassifications {
			classifications[id] = category
		}
	}
	return emails, classifications, nil
}

// New creates a Server from the given config. It initialises the LocalBackend
// (IMAP + SQLite) and wires up the SSE broadcaster.
func New(cfg *config.Config, configPath string) (*Server, error) {
	endpoint, err := daemonapi.Resolve(cfg, configPath)
	if err != nil {
		return nil, err
	}
	profile := newProfileScope(cfg)
	classifier, err := ai.NewFromConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("daemon: init ai: %w", err)
	}

	var b backend.Backend
	lb, err := backend.NewLocal(cfg, configPath, classifier)
	if err != nil {
		return nil, fmt.Errorf("daemon: init backend: %w", err)
	}
	b = lb

	ctx, cancel := context.WithCancel(context.Background())
	s := &Server{
		endpoint:      endpoint,
		profile:       profile,
		lifetime:      ctx,
		cancelStreams: cancel,
		httpSrv: &http.Server{
			BaseContext:  func(net.Listener) context.Context { return ctx },
			ReadTimeout:  30 * time.Second,
			WriteTimeout: 0, // SSE connections are long-lived
			IdleTimeout:  120 * time.Second,
		},
		cfg:         cfg,
		configPath:  configPath,
		backend:     b,
		classifier:  classifier,
		broadcaster: NewBroadcaster(),
		startTime:   time.Now(),
		log:         logger.New(),
	}
	// Expose the underlying cache for components like the cleanup engine.
	s.cache = lb.Cache()
	return s, nil
}

// Start registers all routes, begins background event pumps, and serves HTTP.
// It blocks until the server is shut down.
func (s *Server) Start() error {
	ln, access, err := s.endpoint.Listen()
	if err != nil {
		return err
	}
	s.access = access
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	s.httpSrv.Handler = mux
	s.startPumps()

	logger.Info("daemon: listening on %s", s.endpoint.Address())
	return s.httpSrv.Serve(ln)
}

// Shutdown gracefully stops the HTTP server and closes the backend.
func (s *Server) Shutdown(ctx context.Context) error {
	var errs []error
	if s.cancelStreams != nil {
		s.cancelStreams()
	}
	if s.httpSrv != nil {
		if err := s.httpSrv.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}
	if s.backend != nil {
		if err := s.backend.Close(); err != nil {
			errs = append(errs, err)
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("shutdown errors: %v", errs)
	}
	return nil
}

// startPumps fans backend channels into SSE events.
func (s *Server) startPumps() {
	pump(s.lifetime, s.backend.Progress(), s.broadcastProgress)
	pump(s.lifetime, s.backend.NewEmailsCh(), s.broadcastNewEmails)
	pump(s.lifetime, s.backend.SyncEvents(), s.broadcastSyncEvent)
	if provider, ok := s.backend.(scopedValidIDsProvider); ok {
		if ch := provider.ScopedValidIDsCh(); ch != nil {
			pump(s.lifetime, ch, s.broadcastValidIDsNotification)
			return
		}
	}
	pump(s.lifetime, s.backend.ValidIDsCh(), s.broadcastValidIDs)
}

// Not every backend channel is closed on shutdown.
func pump[T any](ctx context.Context, ch <-chan T, emit func(T)) {
	if ch == nil {
		return
	}
	go func() {
		for {
			select {
			case <-ctx.Done():
				return
			case v, ok := <-ch:
				if !ok {
					return
				}
				emit(v)
			}
		}
	}()
}

type scopedItemsEvent struct {
	SourceID     models.SourceID  `json:"source_id,omitempty"`
	AccountID    models.AccountID `json:"account_id,omitempty"`
	CollectionID string           `json:"collection_id,omitempty"`
	ItemID       string           `json:"item_id,omitempty"`
	ItemIDs      []string         `json:"item_ids,omitempty"`
}

type mutationEvent struct {
	Operation      string           `json:"operation"`
	SourceID       models.SourceID  `json:"source_id,omitempty"`
	AccountID      models.AccountID `json:"account_id,omitempty"`
	CollectionID   string           `json:"collection_id,omitempty"`
	ToCollectionID string           `json:"to_collection_id,omitempty"`
	ItemID         string           `json:"item_id,omitempty"`
	MessageID      string           `json:"message_id,omitempty"`
	LocalID        string           `json:"local_id,omitempty"`
}

func scopedSourceID(sourceID models.SourceID) models.SourceID {
	return models.NormalizeSourceID(sourceID, models.DefaultMailSourceID)
}

func scopedAccountID(accountID models.AccountID) models.AccountID {
	return models.NormalizeAccountID(accountID)
}

func (s *Server) broadcastProgress(p models.ProgressInfo) {
	p.SourceID = scopedSourceID(p.SourceID)
	p.AccountID = scopedAccountID(p.AccountID)
	if s.profile != nil && !s.profile.allowsMail(p.SourceID, p.AccountID) {
		return
	}
	s.broadcastJSON("progress", p)
}

func (s *Server) broadcastNewEmails(n models.NewEmailsNotification) {
	n.SourceID = scopedSourceID(n.SourceID)
	n.AccountID = scopedAccountID(n.AccountID)
	if n.CollectionID == "" {
		n.CollectionID = n.Folder
	}
	if s.profile != nil && !s.profile.allowsMail(n.SourceID, n.AccountID) {
		return
	}
	itemIDs := make([]string, 0, len(n.Emails))
	visible := make([]*models.EmailData, 0, len(n.Emails))
	for _, original := range n.Emails {
		if original == nil {
			continue
		}
		copy := *original
		email := &copy
		if email.SourceID == "" {
			email.SourceID = n.SourceID
		}
		if email.AccountID == "" {
			email.AccountID = n.AccountID
		}
		if email.Folder == "" {
			email.Folder = n.Folder
		}
		ref := email.MessageRef()
		email.SourceID = ref.SourceID
		email.AccountID = ref.AccountID
		email.LocalID = ref.LocalID
		if s.visibleEmail(email) {
			visible = append(visible, email)
			itemIDs = append(itemIDs, ref.LocalID)
		}
	}
	if len(n.Emails) > 0 && len(visible) == 0 {
		return
	}
	n.Emails = visible
	s.broadcastJSON("new_emails", n)
	s.broadcastJSON("new_emails_scoped", scopedItemsEvent{
		SourceID:     n.SourceID,
		AccountID:    n.AccountID,
		CollectionID: n.CollectionID,
		ItemIDs:      itemIDs,
	})
}

func (s *Server) broadcastSyncEvent(event models.FolderSyncEvent) {
	event.SourceID = scopedSourceID(event.SourceID)
	event.AccountID = scopedAccountID(event.AccountID)
	if event.CollectionID == "" {
		event.CollectionID = event.Folder
	}
	if s.profile != nil && !s.profile.allowsMail(event.SourceID, event.AccountID) {
		return
	}
	s.broadcastJSON("sync", event)
}

func (s *Server) broadcastValidIDs(ids map[string]bool) {
	s.broadcastValidIDsNotification(models.ValidIDsNotification{
		SourceID:  models.DefaultMailSourceID,
		AccountID: models.DefaultAccountID,
		IDs:       ids,
	})
}

func (s *Server) broadcastValidIDsNotification(notification models.ValidIDsNotification) {
	notification.SourceID = scopedSourceID(notification.SourceID)
	notification.AccountID = scopedAccountID(notification.AccountID)
	if s.profile != nil && !s.profile.allowsMail(notification.SourceID, notification.AccountID) {
		return
	}
	s.broadcastJSON("valid_ids", notification.IDs)
	itemIDs := make([]string, 0, len(notification.IDs))
	for id, valid := range notification.IDs {
		if valid {
			itemIDs = append(itemIDs, id)
		}
	}
	sort.Strings(itemIDs)
	s.broadcastJSON("valid_ids_scoped", scopedItemsEvent{
		SourceID:     notification.SourceID,
		AccountID:    notification.AccountID,
		CollectionID: notification.CollectionID,
		ItemIDs:      itemIDs,
	})
}

// broadcastJSON marshals v and sends it as an SSE event.
func (s *Server) broadcastJSON(event string, v any) {
	if s.broadcaster == nil {
		return
	}
	data, err := json.Marshal(v)
	if err != nil {
		logger.Error("daemon: broadcast marshal: %v", err)
		return
	}
	s.broadcaster.Send(event, string(data))
}

// writeJSON writes v as JSON with the given HTTP status code.
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// Headers are committed. Do not retry a mutation or log payload data.
		logger.Warn("daemon could not write the JSON response")
	}
}

// writeError writes a JSON error object.
func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

type scopedEmailGetter interface {
	GetEmailByRef(models.MessageRef) (*models.EmailData, error)
}

type scopedValidIDsProvider interface {
	ScopedValidIDsCh() <-chan models.ValidIDsNotification
}

type scopedMutationBackend interface {
	ArchiveEmailByRef(models.MessageRef) error
	DeleteEmailByRef(models.MessageRef) error
	ForwardEmailByRef(models.MessageRef, models.ForwardEmailOptions) error
	MarkReadByRef(models.MessageRef) error
	MarkUnreadByRef(models.MessageRef) error
	MarkStarredByRef(models.MessageRef) error
	MoveEmailByRef(models.MessageRef, string) error
	ReplyToEmailByRef(models.MessageRef, models.ReplyEmailOptions) error
	UnsubscribeSenderByRef(models.MessageRef) error
	UnmarkStarredByRef(models.MessageRef) error
}

type scopedCollectionMutationBackend interface {
	ArchiveSenderEmailsForSource(models.SourceID, string, string) error
	ArchiveThreadForSource(models.SourceID, string, string) error
	DeleteSenderEmailsForSource(models.SourceID, string, string) error
	DeleteThreadForSource(models.SourceID, string, string) error
	SoftUnsubscribeSenderForSource(models.SourceID, string, string) error
}

type readScope struct {
	sourceID  models.SourceID
	accountID models.AccountID
	localID   string
	folder    string
}

func readScopeFromRequest(r *http.Request) readScope {
	query := r.URL.Query()
	return readScope{
		sourceID:  models.SourceID(strings.TrimSpace(query.Get("source_id"))),
		accountID: models.AccountID(strings.TrimSpace(query.Get("account_id"))),
		localID:   strings.TrimSpace(query.Get("local_id")),
		folder:    strings.TrimSpace(query.Get("folder")),
	}
}

func (s readScope) hasScope() bool {
	return s.sourceID != "" || s.accountID != "" || s.localID != "" || s.folder != ""
}

func (s readScope) hasIdentityScope() bool {
	return s.sourceID != "" || s.accountID != "" || s.localID != ""
}

func (s readScope) hasMutationIdentityScope() bool {
	if s.localID != "" {
		return true
	}
	return s.sourceID != "" && s.accountID != ""
}

func (s readScope) messageRef(messageID string) models.MessageRef {
	ref := models.MessageRef{
		SourceID:  s.sourceID,
		AccountID: s.accountID,
		LocalID:   s.localID,
		Folder:    s.folder,
		MessageID: messageID,
	}
	if parsed, ok := models.MessageRefFromLocalID(s.localID); ok {
		if ref.SourceID == "" {
			ref.SourceID = parsed.SourceID
		}
		if ref.AccountID == "" {
			ref.AccountID = parsed.AccountID
		}
		if ref.Folder == "" {
			ref.Folder = parsed.Folder
		}
		if ref.MessageID == "" {
			ref.MessageID = parsed.MessageID
		}
	}
	ref.SourceID = models.NormalizeSourceID(ref.SourceID, models.DefaultMailSourceID)
	ref.AccountID = models.NormalizeAccountID(ref.AccountID)
	if ref.LocalID == "" && ref.Folder != "" && ref.MessageID != "" {
		ref = ref.WithDefaults()
	}
	return ref
}

func emailMatchesReadScope(email *models.EmailData, scope readScope) bool {
	if email == nil {
		return false
	}
	ref := email.MessageRef()
	if scope.sourceID != "" && ref.SourceID != scope.sourceID {
		return false
	}
	if scope.accountID != "" && ref.AccountID != scope.accountID {
		return false
	}
	if scope.localID != "" && ref.LocalID != scope.localID {
		return false
	}
	if scope.folder != "" && ref.Folder != scope.folder {
		return false
	}
	return true
}

func filterEmailsByReadScope(emails []*models.EmailData, scope readScope) []*models.EmailData {
	if !scope.hasScope() {
		return emails
	}
	out := emails[:0]
	for _, email := range emails {
		if emailMatchesReadScope(email, scope) {
			out = append(out, email)
		}
	}
	return out
}

func (s *Server) scopedMutationRequired() bool {
	aware, ok := s.backend.(backend.AccountAwareBackend)
	return ok && aware.HasMultipleAccounts()
}

func (s *Server) mutationRefForRequest(r *http.Request, messageID, folder string) (models.MessageRef, error) {
	scope := readScopeFromRequest(r)
	if scope.folder == "" {
		scope.folder = folder
	}
	if s.scopedMutationRequired() && !scope.hasMutationIdentityScope() {
		return scope.messageRef(messageID), fmt.Errorf("scoped mutation ref required for multi-account writes: pass local_id or source_id plus account_id")
	}
	if getter, ok := s.backend.(scopedEmailGetter); ok && (scope.hasIdentityScope() || messageID != "") {
		if email, err := getter.GetEmailByRef(scope.messageRef(messageID)); err == nil && email != nil {
			if !s.visibleEmail(email) {
				return models.MessageRef{}, errors.New("email is outside the authorized account")
			}
			return email.MessageRef(), nil
		}
	}
	if email, err := s.backend.GetEmailByID(messageID); err == nil && email != nil {
		if !s.visibleEmail(email) {
			return models.MessageRef{}, errors.New("email is outside the authorized account")
		}
		if emailMatchesReadScope(email, scope) {
			return email.MessageRef(), nil
		}
	}
	return scope.messageRef(messageID), nil
}

func (s *Server) shouldUseScopedMutation(r *http.Request) bool {
	return s.scopedMutationRequired() || readScopeFromRequest(r).hasIdentityScope()
}

func (s *Server) requireSourceForCollectionMutation(sourceID models.SourceID) error {
	if s.scopedMutationRequired() && strings.TrimSpace(string(sourceID)) == "" {
		return fmt.Errorf("source_id required for multi-account mutation")
	}
	return nil
}

func messageRefsFromBulkArgs(messageIDs, localIDs []string, sourceID models.SourceID, accountID models.AccountID, folder string) ([]models.MessageRef, error) {
	if len(localIDs) > 0 && len(localIDs) != len(messageIDs) {
		return nil, fmt.Errorf("local_ids must match message_ids length")
	}
	if len(localIDs) == 0 && strings.TrimSpace(string(sourceID)) == "" {
		return nil, fmt.Errorf("scoped bulk mutation refs required: pass local_ids or source_id")
	}
	refs := make([]models.MessageRef, 0, len(messageIDs))
	for i, messageID := range messageIDs {
		ref := models.MessageRef{
			SourceID:  sourceID,
			AccountID: accountID,
			Folder:    folder,
			MessageID: messageID,
		}
		if len(localIDs) > 0 {
			ref.LocalID = localIDs[i]
			if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
				if ref.SourceID == "" {
					ref.SourceID = parsed.SourceID
				}
				if ref.AccountID == "" {
					ref.AccountID = parsed.AccountID
				}
				if ref.Folder == "" {
					ref.Folder = parsed.Folder
				}
				if ref.MessageID == "" {
					ref.MessageID = parsed.MessageID
				}
			}
		}
		refs = append(refs, ref.WithDefaults())
	}
	return refs, nil
}

func (s *Server) broadcastMutation(operation string, ref models.MessageRef, toCollectionID string) {
	ref = ref.WithDefaults()
	s.broadcastJSON("mutation", mutationEvent{
		Operation:      operation,
		SourceID:       ref.SourceID,
		AccountID:      ref.AccountID,
		CollectionID:   ref.Folder,
		ToCollectionID: toCollectionID,
		ItemID:         ref.LocalID,
		MessageID:      ref.MessageID,
		LocalID:        ref.LocalID,
	})
}

// statusResponse is the body of GET /v1/status.
type statusResponse struct {
	PID     int    `json:"pid"`
	Uptime  string `json:"uptime"`
	Version string `json:"version"`
}

// handleStatus returns basic daemon health information.
func (s *Server) handleStatus(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, statusResponse{
		PID:     os.Getpid(),
		Uptime:  time.Since(s.startTime).Truncate(time.Second).String(),
		Version: "phase2",
	})
}

// handleEvents streams SSE to the caller.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) {
	s.broadcaster.ServeHTTP(w, r)
}

// syncRequest is the optional body for POST /v1/sync.
type syncRequest struct {
	Folder string `json:"folder"`
}

// handleSync triggers background email synchronisation.
func (s *Server) handleSync(w http.ResponseWriter, r *http.Request) {
	var req syncRequest
	_ = json.NewDecoder(r.Body).Decode(&req)
	if req.Folder == "" {
		req.Folder = r.URL.Query().Get("folder")
	}
	if req.Folder == "" {
		req.Folder = "INBOX"
	}
	s.backend.Load(req.Folder)
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "syncing", "folder": req.Folder})
}

// handleListFolders returns all IMAP folders.
func (s *Server) handleListFolders(w http.ResponseWriter, _ *http.Request) {
	folders, err := s.backend.ListFolders()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, folders)
}

// handleGetEmails returns timeline emails for a folder.
func (s *Server) handleGetEmails(w http.ResponseWriter, r *http.Request) {
	scope := readScopeFromRequest(r)
	folder := scope.folder
	if folder == "" {
		folder = "INBOX"
	}
	emails, err := s.backend.GetTimelineEmails(folder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	emails = filterEmailsByReadScope(emails, scope)
	writeJSON(w, http.StatusOK, s.visibleEmails(emails))
}

func (s *Server) emailForRead(w http.ResponseWriter, r *http.Request) *models.EmailData {
	id := r.PathValue("id")
	scope := readScopeFromRequest(r)
	var email *models.EmailData
	var err error
	if getter, ok := s.backend.(scopedEmailGetter); ok && scope.hasIdentityScope() {
		email, err = getter.GetEmailByRef(scope.messageRef(id))
	} else {
		email, err = s.backend.GetEmailByID(id)
	}
	if err != nil || !s.visibleEmail(email) || !emailMatchesReadScope(email, scope) {
		writeError(w, http.StatusNotFound, "email not found")
		return nil
	}
	return email
}

// handleGetEmail returns a single email by message ID.
func (s *Server) handleGetEmail(w http.ResponseWriter, r *http.Request) {
	if email := s.emailForRead(w, r); email != nil {
		writeJSON(w, http.StatusOK, email)
	}
}

// handleGetEmailBody fetches a cached message's body after checking its identity.
func (s *Server) handleGetEmailBody(w http.ResponseWriter, r *http.Request) {
	email := s.emailForRead(w, r)
	if email == nil {
		return
	}
	ref := email.MessageRef()
	if ref.MessageID != r.PathValue("id") || constrainUID(r, &ref) != nil || ref != email.MessageRef() {
		writeError(w, http.StatusNotFound, "invalid message identity")
		return
	}
	var body *models.EmailBody
	var err error
	if reader, ok := s.backend.(interface {
		GetMessage(context.Context, models.MessageRef) (backend.MessageReadResult, error)
	}); ok {
		var result backend.MessageReadResult
		result, err = reader.GetMessage(r.Context(), ref)
		body = result.Body
	} else if !s.scopedMutationRequired() {
		body, err = s.backend.FetchEmailBody(email.Folder, email.UID)
	}
	if body == nil || body.MessageID != "" && strings.Trim(body.MessageID, "<>") != strings.Trim(ref.MessageID, "<>") {
		writeError(w, http.StatusNotFound, "message unavailable")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, body)
}

// handleDeleteEmail deletes a single email by message ID.
func (s *Server) handleDeleteEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.mutationRefForRequest(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		err = mutator.DeleteEmailByRef(ref)
	} else {
		err = s.backend.DeleteEmail(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("delete", ref, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleArchiveEmail archives a single email.
func (s *Server) handleArchiveEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.mutationRefForRequest(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		err = mutator.ArchiveEmailByRef(ref)
	} else {
		err = s.backend.ArchiveEmail(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("archive", ref, "Archive")
	w.WriteHeader(http.StatusNoContent)
}

// moveRequest is the body for POST /v1/emails/{id}/move.
type moveRequest struct {
	FromFolder string `json:"fromFolder"`
	ToFolder   string `json:"toFolder"`
}

// handleMoveEmail moves an email between folders.
func (s *Server) handleMoveEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req moveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.FromFolder == "" || req.ToFolder == "" {
		writeError(w, http.StatusBadRequest, "fromFolder and toFolder are required")
		return
	}
	ref, err := s.mutationRefForRequest(r, id, req.FromFolder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		err = mutator.MoveEmailByRef(ref, req.ToFolder)
	} else {
		err = s.backend.MoveEmail(id, req.FromFolder, req.ToFolder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("move", ref, req.ToFolder)
	w.WriteHeader(http.StatusNoContent)
}

// classifyRequest is the body for POST /v1/emails/{id}/classify.
type classifyRequest struct {
	Category string `json:"category"`
}

// handleClassifyEmail sets the classification for an email.
func (s *Server) handleClassifyEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req classifyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Category == "" {
		writeError(w, http.StatusBadRequest, "category is required")
		return
	}
	if err := s.backend.SetClassification(id, req.Category); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleMarkRead marks an email as read.
func (s *Server) handleMarkRead(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.flagRef(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(interface{ MarkReadByRef(models.MessageRef) error }); ok && (s.shouldUseScopedMutation(r) || ref.UID != 0) {
		err = mutator.MarkReadByRef(ref)
	} else {
		err = s.backend.MarkRead(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("mark_read", ref, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleDeleteSender deletes all emails from a sender.
func (s *Server) handleDeleteSender(w http.ResponseWriter, r *http.Request) {
	sender := r.PathValue("sender")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	sourceID := models.SourceID(strings.TrimSpace(r.URL.Query().Get("source_id")))
	if err := s.requireSourceForCollectionMutation(sourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var err error
	if mutator, ok := s.backend.(scopedCollectionMutationBackend); ok && s.scopedMutationRequired() {
		err = mutator.DeleteSenderEmailsForSource(sourceID, sender, folder)
	} else {
		err = s.backend.DeleteSenderEmails(sender, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGetStats returns per-sender statistics.
func (s *Server) handleGetStats(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	stats, err := s.backend.GetSenderStatistics(folder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handleSearch searches emails in a single folder.
func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	bodySearch := r.URL.Query().Get("body") == "true"
	mode := retrieval.ModeKeyword
	if bodySearch {
		mode = retrieval.ModeBody
	}
	result, err := retrieval.Search(r.Context(), s.backend, nil, retrieval.Request{
		Folder: folder,
		Query:  q,
		Mode:   mode,
		Limit:  100,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.visibleEmails(result.Emails))
}

// handleSearchAll searches emails across all folders.
func (s *Server) handleSearchAll(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	result, err := retrieval.Search(r.Context(), s.backend, nil, retrieval.Request{
		Query: q,
		Mode:  retrieval.ModeCross,
		Limit: 100,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.visibleEmails(result.Emails))
}

// handleSearchSemantic searches emails using semantic similarity.
func (s *Server) handleSearchSemantic(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query().Get("q")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	limit := 20
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil && n > 0 {
			limit = n
		}
	}
	minScore := s.cfg.Semantic.MinScore
	if ms := r.URL.Query().Get("min_score"); ms != "" {
		if f, err := strconv.ParseFloat(ms, 64); err == nil {
			minScore = f
		}
	}
	result, err := retrieval.Search(r.Context(), s.backend, nil, retrieval.Request{
		Folder:   folder,
		Query:    q,
		Mode:     retrieval.ModeSemantic,
		Limit:    limit,
		MinScore: minScore,
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.visibleEmails(result.Emails))
}

// handleGetClassifications returns AI classifications for a folder.
func (s *Server) handleGetClassifications(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	classifications, err := s.backend.GetClassifications(folder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, classifications)
}

// handleGetRules returns all enabled rules.
func (s *Server) handleGetRules(w http.ResponseWriter, _ *http.Request) {
	rules, err := s.backend.GetEnabledRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

// handleGetAllRules returns all automation rules, including disabled ones.
func (s *Server) handleGetAllRules(w http.ResponseWriter, _ *http.Request) {
	rules, err := s.backend.GetAllRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

func (s *Server) handleDryRunRules(w http.ResponseWriter, r *http.Request) {
	req, err := decodeDryRunRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Kind = models.RuleDryRunKindAutomation
	rules := []*models.Rule{}
	if req.Rule != nil {
		rules = []*models.Rule{req.Rule}
		req.IncludeDisabled = true
	} else {
		rules, err = s.backend.GetAllRules()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.RuleID != 0 {
			req.IncludeDisabled = true
		}
	}

	emails, classifications, err := s.dryRunEmailsAndClassifications(req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	report, err := rulesengine.PlanDryRun(req, rules, emails, classifications)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// Activating a rule authorizes future operations without another user gesture.
func allowRuleActivation(w http.ResponseWriter) bool {
	if os.Getenv("HERALD_DAEMON_ALLOW_RULE_ENABLE") == "1" {
		return true
	}
	writeError(w, http.StatusForbidden, "rule activation requires local confirmation or explicit daemon rule authorization")
	return false
}

// handleSaveRule creates or updates a rule.
func (s *Server) handleSaveRule(w http.ResponseWriter, r *http.Request) {
	var rule models.Rule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if rule.Enabled && !allowRuleActivation(w) {
		return
	}
	if err := s.backend.SaveRule(&rule); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// handleDeleteRule removes a rule by ID.
func (s *Server) handleDeleteRule(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	if err := s.backend.DeleteRule(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleGetPrompts returns all custom prompts.
func (s *Server) handleGetPrompts(w http.ResponseWriter, _ *http.Request) {
	prompts, err := s.backend.GetAllCustomPrompts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prompts)
}

// handleMarkUnread marks an email as unread.
func (s *Server) handleMarkUnread(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.flagRef(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(interface{ MarkUnreadByRef(models.MessageRef) error }); ok && (s.shouldUseScopedMutation(r) || ref.UID != 0) {
		err = mutator.MarkUnreadByRef(ref)
	} else {
		err = s.backend.MarkUnread(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("mark_unread", ref, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleMarkStarred sets the \Flagged flag on an email.
func (s *Server) handleMarkStarred(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.flagRef(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(interface{ MarkStarredByRef(models.MessageRef) error }); ok && (s.shouldUseScopedMutation(r) || ref.UID != 0) {
		err = mutator.MarkStarredByRef(ref)
	} else {
		err = s.backend.MarkStarred(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("mark_starred", ref, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleUnmarkStarred removes the \Flagged flag from an email.
func (s *Server) handleUnmarkStarred(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	ref, err := s.flagRef(r, id, folder)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(interface{ UnmarkStarredByRef(models.MessageRef) error }); ok && (s.shouldUseScopedMutation(r) || ref.UID != 0) {
		err = mutator.UnmarkStarredByRef(ref)
	} else {
		err = s.backend.UnmarkStarred(id, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	s.broadcastMutation("unmark_starred", ref, "")
	w.WriteHeader(http.StatusNoContent)
}

// handleGetThread returns all emails in the same thread as the given subject.
func (s *Server) handleGetThread(w http.ResponseWriter, r *http.Request) {
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "INBOX"
	}
	subject := r.URL.Query().Get("subject")
	if subject == "" {
		writeError(w, http.StatusBadRequest, "subject is required")
		return
	}
	emails, err := s.backend.GetEmailsByThread(folder, subject)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, s.visibleEmails(emails))
}

// sendEmailRequest is the body for POST /v1/emails/send.
type sendEmailRequest struct {
	To      string `json:"to"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
	From    string `json:"from"`
}

// handleSendEmail sends an email via SMTP.
// Note: this route MUST be registered BEFORE POST /v1/emails/{id}/... to avoid
// the literal "send" segment being captured as a path variable.
// Go 1.22 ServeMux resolves literal segments before wildcards, so route order
// within the same pattern group is fine, but we add this comment for clarity.
func (s *Server) handleSendEmail(w http.ResponseWriter, r *http.Request) {
	var req sendEmailRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.To == "" || req.Subject == "" {
		writeError(w, http.StatusBadRequest, "to and subject are required")
		return
	}
	if err := s.backend.SendEmail(req.To, req.Subject, req.Body, req.From); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
}

// handleSavePrompt creates or updates a custom prompt.
func (s *Server) handleSavePrompt(w http.ResponseWriter, r *http.Request) {
	var prompt models.CustomPrompt
	if err := json.NewDecoder(r.Body).Decode(&prompt); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if err := s.backend.SaveCustomPrompt(&prompt); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, prompt)
}

// handleListCleanupRules returns all cleanup rules.
func (s *Server) handleListCleanupRules(w http.ResponseWriter, _ *http.Request) {
	rules, err := s.backend.GetAllCleanupRules()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules)
}

// handleCreateCleanupRule creates or updates a cleanup rule.
func (s *Server) handleCreateCleanupRule(w http.ResponseWriter, r *http.Request) {
	var rule models.CleanupRule
	if err := json.NewDecoder(r.Body).Decode(&rule); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if rule.Name == "" || rule.MatchValue == "" {
		writeError(w, http.StatusBadRequest, "name and match_value are required")
		return
	}
	if rule.MatchType != "sender" && rule.MatchType != "domain" {
		http.Error(w, "match_type must be 'sender' or 'domain'", http.StatusBadRequest)
		return
	}
	if rule.Action != "delete" && rule.Action != "archive" {
		http.Error(w, "action must be 'delete' or 'archive'", http.StatusBadRequest)
		return
	}
	if rule.CreatedAt.IsZero() {
		rule.CreatedAt = time.Now()
	}
	if rule.Enabled && !allowRuleActivation(w) {
		return
	}
	if err := s.backend.SaveCleanupRule(&rule); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// handleDeleteCleanupRule removes a cleanup rule by ID.
func (s *Server) handleDeleteCleanupRule(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid rule id")
		return
	}
	if err := s.backend.DeleteCleanupRule(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleDryRunCleanupRules(w http.ResponseWriter, r *http.Request) {
	req, err := decodeDryRunRequest(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	req.Kind = models.RuleDryRunKindCleanup
	rules := []*models.CleanupRule{}
	if req.CleanupRule != nil {
		rules = []*models.CleanupRule{req.CleanupRule}
		req.IncludeDisabled = true
	} else {
		rules, err = s.backend.GetAllCleanupRules()
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if req.RuleID != 0 {
			req.IncludeDisabled = true
		}
	}
	report, err := cleanup.PlanDryRun(s.cache, req, rules)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// handleClassifyFolder classifies all unclassified emails in a folder.
func (s *Server) handleClassifyFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Folder string `json:"folder"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Folder == "" {
		writeError(w, http.StatusBadRequest, "folder is required")
		return
	}
	if s.classifier == nil {
		writeError(w, http.StatusServiceUnavailable, "no AI classifier configured")
		return
	}

	// Get unclassified message IDs for the folder
	ids, err := s.cache.GetUnclassifiedIDs(req.Folder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Count folder emails directly. GetClassifications may include both legacy
	// message IDs and scoped local IDs for the same row.
	allEmails, err := s.cache.GetEmailsSortedByDate(req.Folder)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	total := len(allEmails)
	skipped := total - len(ids)

	classified := 0
	for _, msgID := range ids {
		email, err := s.cache.GetEmailByID(msgID)
		if err != nil || email == nil {
			continue
		}
		cat, err := s.classifier.Classify(email.Sender, email.Subject)
		if err != nil {
			continue
		}
		if err := s.cache.SetClassification(msgID, string(cat)); err == nil {
			classified++
		}
	}

	writeJSON(w, http.StatusOK, map[string]int{
		"classified": classified,
		"skipped":    skipped,
		"total":      total,
	})
}

// saveDraftRequest is the body for POST /v1/drafts.
type saveDraftRequest struct {
	To      string `json:"to"`
	CC      string `json:"cc"`
	BCC     string `json:"bcc"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

// handleSaveDraft saves a draft email to the IMAP Drafts folder.
func (s *Server) handleSaveDraft(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	var req saveDraftRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	uid, folder, err := s.backend.SaveDraft(req.To, req.CC, req.BCC, req.Subject, req.Body)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "folder": folder})
}

func (s *Server) handleSaveRawDraft(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	var req struct {
		Raw string `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	raw, err := base64.StdEncoding.DecodeString(req.Raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "raw must be base64 encoded")
		return
	}
	uid, folder, err := s.backend.SaveRawDraft(raw)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"uid": uid, "folder": folder})
}

// handleListDrafts returns all draft emails from the IMAP Drafts folder.
func (s *Server) handleListDrafts(w http.ResponseWriter, _ *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	drafts, err := s.backend.ListDrafts()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if drafts == nil {
		drafts = []*models.Draft{}
	}
	writeJSON(w, http.StatusOK, drafts)
}

// handleDeleteDraft removes a draft by UID from the given folder.
func (s *Server) handleDeleteDraft(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	uidStr := r.PathValue("uid")
	uid64, err := strconv.ParseUint(uidStr, 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid uid")
		return
	}
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "Drafts"
	}
	sourceID := models.SourceID(strings.TrimSpace(r.URL.Query().Get("source_id")))
	if err := s.requireSourceForCollectionMutation(sourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if compose, ok := s.backend.(backend.AccountComposeBackend); ok && (s.scopedMutationRequired() || sourceID != "") {
		err = compose.DeleteDraftForAccount(sourceID, uint32(uid64), folder)
	} else {
		err = s.backend.DeleteDraft(uint32(uid64), folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSendDraft fetches a draft, sends it via SMTP, then deletes it.
func (s *Server) handleSendDraft(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	uidStr := r.PathValue("uid")
	uid64, err := strconv.ParseUint(uidStr, 10, 32)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid uid")
		return
	}
	uid := uint32(uid64)
	folder := r.URL.Query().Get("folder")
	if folder == "" {
		folder = "Drafts"
	}

	sourceID := models.SourceID(strings.TrimSpace(r.URL.Query().Get("source_id")))
	if err := s.requireSourceForCollectionMutation(sourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if compose, ok := s.backend.(backend.AccountComposeBackend); ok && (s.scopedMutationRequired() || sourceID != "") {
		err = compose.SendDraftForAccount(sourceID, uid, folder)
	} else {
		err = s.backend.SendDraft(uid, folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"message": "Draft sent and deleted"})
}

// handleReplyEmail sends a reply to an existing email.
func (s *Server) handleReplyEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		Body             string                  `json:"body"`
		PreservationMode models.PreservationMode `json:"preservation_mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	opts := models.ReplyEmailOptions{
		Body:             req.Body,
		PreservationMode: models.NormalizePreservationMode(req.PreservationMode),
	}
	ref, err := s.mutationRefForRequest(r, id, "")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		err = mutator.ReplyToEmailByRef(ref, opts)
	} else {
		err = s.backend.ReplyToEmailWithOptions(id, opts)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Reply sent"})
}

// handleForwardEmail forwards an email to a new recipient.
func (s *Server) handleForwardEmail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req struct {
		To                             string                  `json:"to"`
		Body                           string                  `json:"body"`
		PreservationMode               models.PreservationMode `json:"preservation_mode"`
		OmitOriginalAttachments        bool                    `json:"omit_original_attachments"`
		OmittedOriginalAttachmentNames []string                `json:"omitted_original_attachment_names"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.To == "" {
		writeError(w, http.StatusBadRequest, "to is required")
		return
	}
	opts := models.ForwardEmailOptions{
		To:                             req.To,
		Body:                           req.Body,
		PreservationMode:               models.NormalizePreservationMode(req.PreservationMode),
		OmitOriginalAttachments:        req.OmitOriginalAttachments,
		OmittedOriginalAttachmentNames: req.OmittedOriginalAttachmentNames,
	}
	ref, err := s.mutationRefForRequest(r, id, "")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		err = mutator.ForwardEmailByRef(ref, opts)
	} else {
		err = s.backend.ForwardEmailWithOptions(id, opts)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Forwarded"})
}

// attachmentMeta is the JSON-safe view of an attachment (no binary data).
type attachmentMeta struct {
	Filename string `json:"filename"`
	MIMEType string `json:"mimeType"`
	Size     int    `json:"size"`
}

// handleListAttachments returns attachment metadata for an email.
func (s *Server) handleListAttachments(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	attachments, err := s.backend.ListAttachments(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	meta := make([]attachmentMeta, 0, len(attachments))
	for _, a := range attachments {
		meta = append(meta, attachmentMeta{
			Filename: a.Filename,
			MIMEType: a.MIMEType,
			Size:     a.Size,
		})
	}
	writeJSON(w, http.StatusOK, meta)
}

// handleGetAttachment returns a single attachment, optionally writing it to disk.
func (s *Server) handleGetAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	filename := r.PathValue("filename")
	destPath := r.URL.Query().Get("dest_path")

	attachment, err := s.backend.GetAttachment(id, filename)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}

	if destPath != "" {
		if err := filesafe.WriteFileExclusive(destPath, attachment.Data, 0644); err != nil {
			if existingErr, ok := filesafe.AsExistingFileError(err); ok {
				writeJSON(w, http.StatusConflict, map[string]string{
					"error":          "file already exists",
					"path":           existingErr.Path,
					"suggested_path": existingErr.SuggestedPath,
				})
				return
			}
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"path": destPath})
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"filename": attachment.Filename,
		"mimeType": attachment.MIMEType,
		"size":     attachment.Size,
		"data":     base64.StdEncoding.EncodeToString(attachment.Data),
	})
}

// --- Bulk operation handlers ---

type threadRequest struct {
	SourceID  models.SourceID  `json:"source_id"`
	AccountID models.AccountID `json:"account_id"`
	Folder    string           `json:"folder"`
	Subject   string           `json:"subject"`
}

// handleDeleteThread deletes all emails in a thread (by subject in folder).
func (s *Server) handleDeleteThread(w http.ResponseWriter, r *http.Request) {
	var req threadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Folder == "" || req.Subject == "" {
		writeError(w, http.StatusBadRequest, "folder and subject are required")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID) {
		forbidScope(w)
		return
	}
	if err := s.requireSourceForCollectionMutation(req.SourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var err error
	if mutator, ok := s.backend.(scopedCollectionMutationBackend); ok && s.scopedMutationRequired() {
		err = mutator.DeleteThreadForSource(req.SourceID, req.Folder, req.Subject)
	} else {
		err = s.backend.DeleteThread(req.Folder, req.Subject)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Thread deleted"})
}

// handleArchiveThread archives all emails in a thread (by subject in folder).
func (s *Server) handleArchiveThread(w http.ResponseWriter, r *http.Request) {
	var req threadRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Folder == "" || req.Subject == "" {
		writeError(w, http.StatusBadRequest, "folder and subject are required")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID) {
		forbidScope(w)
		return
	}
	if err := s.requireSourceForCollectionMutation(req.SourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var err error
	if mutator, ok := s.backend.(scopedCollectionMutationBackend); ok && s.scopedMutationRequired() {
		err = mutator.ArchiveThreadForSource(req.SourceID, req.Folder, req.Subject)
	} else {
		err = s.backend.ArchiveThread(req.Folder, req.Subject)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Thread archived"})
}

type bulkDeleteRequest struct {
	SourceID   models.SourceID  `json:"source_id"`
	AccountID  models.AccountID `json:"account_id"`
	Folder     string           `json:"folder"`
	MessageIDs []string         `json:"message_ids"`
	LocalIDs   []string         `json:"local_ids"`
}

func (r bulkDeleteRequest) messageRefs() ([]models.MessageRef, error) {
	return messageRefsFromBulkArgs(r.MessageIDs, r.LocalIDs, r.SourceID, r.AccountID, r.Folder)
}

// handleBulkDelete deletes multiple emails by message ID.
func (s *Server) handleBulkDelete(w http.ResponseWriter, r *http.Request) {
	var req bulkDeleteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.MessageIDs) == 0 {
		writeError(w, http.StatusBadRequest, "message_ids is required and must not be empty")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID, req.LocalIDs...) {
		forbidScope(w)
		return
	}
	var err error
	if s.scopedMutationRequired() {
		refs, refErr := req.messageRefs()
		if refErr != nil {
			writeError(w, http.StatusBadRequest, refErr.Error())
			return
		}
		mutator, ok := s.backend.(scopedMutationBackend)
		if !ok {
			writeError(w, http.StatusInternalServerError, "backend does not support scoped bulk delete")
			return
		}
		if bulk, ok := s.backend.(backend.BulkMutationBackend); ok {
			err = bulk.DeleteEmailsByRef(refs)
		} else {
			for _, ref := range refs {
				if err = mutator.DeleteEmailByRef(ref); err != nil {
					break
				}
			}
		}
	} else {
		err = s.backend.BulkDelete(req.MessageIDs)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"message": fmt.Sprintf("Deleted %d emails", len(req.MessageIDs)),
	})
}

type bulkMoveRequest struct {
	SourceID   models.SourceID  `json:"source_id"`
	AccountID  models.AccountID `json:"account_id"`
	Folder     string           `json:"folder"`
	MessageIDs []string         `json:"message_ids"`
	LocalIDs   []string         `json:"local_ids"`
	ToFolder   string           `json:"to_folder"`
}

func (r bulkMoveRequest) messageRefs() ([]models.MessageRef, error) {
	return messageRefsFromBulkArgs(r.MessageIDs, r.LocalIDs, r.SourceID, r.AccountID, r.Folder)
}

// handleBulkMove moves multiple emails to a target folder.
func (s *Server) handleBulkMove(w http.ResponseWriter, r *http.Request) {
	var req bulkMoveRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if len(req.MessageIDs) == 0 || req.ToFolder == "" {
		writeError(w, http.StatusBadRequest, "message_ids and to_folder are required")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID, req.LocalIDs...) {
		forbidScope(w)
		return
	}
	var err error
	if s.scopedMutationRequired() {
		refs, refErr := req.messageRefs()
		if refErr != nil {
			writeError(w, http.StatusBadRequest, refErr.Error())
			return
		}
		mutator, ok := s.backend.(scopedMutationBackend)
		if !ok {
			writeError(w, http.StatusInternalServerError, "backend does not support scoped bulk move")
			return
		}
		for _, ref := range refs {
			if err = mutator.MoveEmailByRef(ref, req.ToFolder); err != nil {
				break
			}
		}
	} else {
		err = s.backend.BulkMove(req.MessageIDs, req.ToFolder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"message": fmt.Sprintf("Moved %d emails to %s", len(req.MessageIDs), req.ToFolder),
	})
}

// handleUnsubscribeSender fires the unsubscribe action for a message's sender.
func (s *Server) handleUnsubscribeSender(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	ref, err := s.mutationRefForRequest(r, id, "")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.Context().Err() != nil {
		writeError(w, http.StatusRequestTimeout, "request cancelled")
		return
	}
	if mutator, ok := s.backend.(scopedMutationBackend); ok && s.shouldUseScopedMutation(r) {
		if b, ok := mutator.(interface {
			UnsubscribeSenderByRefContext(context.Context, models.MessageRef) error
		}); ok {
			err = b.UnsubscribeSenderByRefContext(r.Context(), ref)
		} else {
			err = mutator.UnsubscribeSenderByRef(ref)
		}
	} else if b, ok := s.backend.(interface {
		UnsubscribeSenderContext(context.Context, string) error
	}); ok {
		err = b.UnsubscribeSenderContext(r.Context(), id)
	} else {
		err = s.backend.UnsubscribeSender(id)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Unsubscribed"})
}

type archiveSenderRequest struct {
	SourceID  models.SourceID  `json:"source_id"`
	AccountID models.AccountID `json:"account_id"`
	Folder    string           `json:"folder"`
}

// handleArchiveSender archives all emails from a sender.
func (s *Server) handleArchiveSender(w http.ResponseWriter, r *http.Request) {
	sender := r.PathValue("sender")
	var req archiveSenderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if req.Folder == "" {
		req.Folder = "INBOX"
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID) {
		forbidScope(w)
		return
	}
	if err := s.requireSourceForCollectionMutation(req.SourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var err error
	if mutator, ok := s.backend.(scopedCollectionMutationBackend); ok && s.scopedMutationRequired() {
		err = mutator.ArchiveSenderEmailsForSource(req.SourceID, sender, req.Folder)
	} else {
		err = s.backend.ArchiveSenderEmails(sender, req.Folder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Archived"})
}

type softUnsubscribeRequest struct {
	SourceID  models.SourceID  `json:"source_id"`
	AccountID models.AccountID `json:"account_id"`
	ToFolder  string           `json:"to_folder"`
}

// handleSoftUnsubscribeSender creates an auto-move rule for a sender.
func (s *Server) handleSoftUnsubscribeSender(w http.ResponseWriter, r *http.Request) {
	sender := r.PathValue("sender")
	var req softUnsubscribeRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && err != io.EOF {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID) {
		forbidScope(w)
		return
	}
	if err := s.requireSourceForCollectionMutation(req.SourceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !allowRuleActivation(w) {
		return
	}
	var err error
	if mutator, ok := s.backend.(scopedCollectionMutationBackend); ok && s.scopedMutationRequired() {
		err = mutator.SoftUnsubscribeSenderForSource(req.SourceID, sender, req.ToFolder)
	} else {
		err = s.backend.SoftUnsubscribeSender(sender, req.ToFolder)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Rule created"})
}

// handleCreateFolder creates a new IMAP mailbox.
func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Name string `json:"name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Name == "" {
		writeError(w, http.StatusBadRequest, "missing required field: name")
		return
	}
	if err := s.backend.CreateFolder(req.Name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"message": "Folder created"})
}

// handleRenameFolder renames an existing IMAP mailbox.
func (s *Server) handleRenameFolder(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	var req struct {
		NewName string `json:"new_name"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.NewName == "" {
		writeError(w, http.StatusBadRequest, "missing required field: new_name")
		return
	}
	if err := s.backend.RenameFolder(name, req.NewName); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Folder renamed"})
}

// handleDeleteFolder deletes an IMAP mailbox permanently.
func (s *Server) handleDeleteFolder(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if err := s.backend.DeleteFolder(name); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"message": "Folder deleted"})
}

// handleSyncAllFolders triggers background sync for all known IMAP folders.
func (s *Server) handleSyncAllFolders(w http.ResponseWriter, _ *http.Request) {
	n, err := s.backend.SyncAllFolders()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"message": "Sync started", "new_emails": n})
}

// handleGetSyncStatus returns per-folder message and unseen counts.
func (s *Server) handleGetSyncStatus(w http.ResponseWriter, _ *http.Request) {
	status, err := s.backend.GetSyncStatus()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, status)
}

// handleRunCleanupRules triggers immediate execution of all enabled cleanup rules.
// The cleanup engine runs in-process using the server's backend and cache.
func (s *Server) handleRunCleanupRules(w http.ResponseWriter, r *http.Request) {
	engine := cleanup.NewEngine(s.cache, s.backend, s.log)
	results, err := engine.RunAll(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	total := 0
	for _, n := range results {
		total += n
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "total": total})
}

// handleUpdateRawDraft exposes the optional provider update capability without
// turning provider errors into append requests.
func (s *Server) handleUpdateRawDraft(w http.ResponseWriter, r *http.Request) {
	s.draftMu.Lock()
	defer s.draftMu.Unlock()
	var req struct {
		SourceID  models.SourceID  `json:"source_id"`
		AccountID models.AccountID `json:"account_id"`
		UID       uint32           `json:"uid"`
		Folder    string           `json:"folder"`
		Raw       string           `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.UID == 0 || req.Folder == "" {
		writeError(w, http.StatusBadRequest, "invalid draft update")
		return
	}
	if s.profile != nil && !s.profile.allowsMail(req.SourceID, req.AccountID) {
		forbidScope(w)
		return
	}
	raw, err := base64.StdEncoding.DecodeString(req.Raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "raw must be base64 encoded")
		return
	}
	updater, ok := s.backend.(backend.AccountDraftUpdater)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"supported": false})
		return
	}
	uid, folder, err := updater.UpdateRawDraftForAccount(req.SourceID, req.UID, req.Folder, raw)
	if errors.Is(err, backend.ErrDraftUpdateUnsupported) {
		writeJSON(w, http.StatusOK, map[string]any{"supported": false})
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"supported": true, "uid": uid, "folder": folder})
}

func constrainUID(r *http.Request, ref *models.MessageRef) error {
	for key, dest := range map[string]*uint32{"uid": &ref.UID, "uid_validity": &ref.UIDValidity} {
		if v := r.URL.Query().Get(key); v != "" {
			n, err := strconv.ParseUint(v, 10, 32)
			if err != nil || (*dest != 0 && n != 0 && *dest != uint32(n)) {
				return fmt.Errorf("invalid %s", key)
			}
			if n != 0 {
				*dest = uint32(n)
			}
		}
	}
	return nil
}
func (s *Server) flagRef(r *http.Request, id, folder string) (models.MessageRef, error) {
	checked, err := s.mutationRefForRequest(r, id, folder)
	if err != nil {
		return checked, err
	}
	scope := readScopeFromRequest(r)
	if scope.localID != "" && scope.localID != checked.LocalID || scope.sourceID != "" && scope.sourceID != checked.SourceID || scope.accountID != "" && scope.accountID != checked.AccountID || checked.Folder != folder || checked.MessageID != id {
		return checked, fmt.Errorf("inconsistent message identity")
	}
	if scope.localID == "" {
		checked = models.MessageRef{SourceID: scope.sourceID, AccountID: scope.accountID, MessageID: id, Folder: folder}
	}
	err = constrainUID(r, &checked)
	return checked, err
}

// handleParts is a private, versioned transport. Legacy full-body endpoints
// cannot provide these bounds and are never a fallback for an inspection.
func (s *Server) handleParts(w http.ResponseWriter, r *http.Request) {
	reader, ok := s.backend.(models.PartReader)
	if !ok || readScopeFromRequest(r).localID == "" {
		writeError(w, 400, "part unavailable")
		return
	}
	e := s.emailForRead(w, r)
	if e == nil {
		return
	}
	ref := e.MessageRef()
	if ref.MessageID != r.PathValue("id") || constrainUID(r, &ref) != nil || ref != e.MessageRef() {
		writeError(w, 404, "part unavailable")
		return
	}
	q := r.URL.Query()
	var selectors []models.PartSelector
	if q.Get("mode") == "read" {
		selectors = []models.PartSelector{{ID: q.Get("part_id"), Filename: q.Get("filename")}}
	} else if q.Get("mode") != "list" {
		writeError(w, 400, "invalid operation")
		return
	}
	parts, err := reader.ReadParts(r.Context(), ref, selectors)
	if err != nil || !s.visibleEmail(e) || r.Context().Err() != nil {
		writeError(w, 422, "part unavailable")
		return
	}
	if len(selectors) == 0 {
		for i := range parts {
			parts[i].Data = nil
		}
	}
	writeJSON(w, 200, models.PartResponse{Ref: ref, Parts: parts})
}
