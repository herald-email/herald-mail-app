package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type draftCreate struct {
	To      string `json:"to"`
	CC      string `json:"cc,omitempty"`
	Subject string `json:"subject"`
	Body    string `json:"body"`
}

type draftTarget struct {
	UID    uint32 `json:"uid"`
	Folder string `json:"folder"`
}

type draftUpdate struct {
	draftTarget
	backend.DraftPatch
}

type draftService interface {
	save(draftCreate) (backend.DraftLocation, error)
	list() ([]*models.Draft, error)
	get(draftTarget) (*models.Draft, error)
	update(draftUpdate) (backend.DraftLocation, error)
}

type daemonDraftService struct{ daemon *daemonConnection }

func decodeDraftResponse(data []byte, status int, err error, result any) error {
	if err != nil {
		return err
	}
	if status != http.StatusOK {
		return fmt.Errorf("daemon returned %d: %s", status, data)
	}
	return json.Unmarshal(data, result)
}

func (d daemonDraftService) save(draft draftCreate) (backend.DraftLocation, error) {
	var result backend.DraftLocation
	data, status, err := d.daemon.post("/v1/drafts", draft)
	err = decodeDraftResponse(data, status, err, &result)
	return result, err
}

func (d daemonDraftService) list() ([]*models.Draft, error) {
	var drafts []*models.Draft
	data, status, err := d.daemon.get("/v1/drafts")
	err = decodeDraftResponse(data, status, err, &drafts)
	return drafts, err
}

func draftPath(target draftTarget) string {
	return fmt.Sprintf("/v1/drafts/%d?folder=%s", target.UID, url.QueryEscape(target.Folder))
}

func (d daemonDraftService) get(target draftTarget) (*models.Draft, error) {
	var draft models.Draft
	data, status, err := d.daemon.get(draftPath(target))
	return &draft, decodeDraftResponse(data, status, err, &draft)
}

func (d daemonDraftService) update(update draftUpdate) (backend.DraftLocation, error) {
	var result backend.DraftLocation
	data, status, err := d.daemon.request(http.MethodPatch, draftPath(update.draftTarget), update.DraftPatch)
	err = decodeDraftResponse(data, status, err, &result)
	return result, err
}

// Demo drafts live exclusively in the synthetic backend for this process.
type demoDraftService struct {
	mu      sync.Mutex
	backend *backend.DemoBackend
}

func (d *demoDraftService) save(draft draftCreate) (backend.DraftLocation, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	uid, folder, err := d.backend.SaveDraft(draft.To, draft.CC, "", draft.Subject, draft.Body)
	return backend.DraftLocation{UID: uid, Folder: folder}, err
}

func (d *demoDraftService) list() ([]*models.Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.backend.ListDrafts()
}

func (d *demoDraftService) get(target draftTarget) (*models.Draft, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return backend.ReadDraft(d.backend, target.UID, target.Folder)
}

func (d *demoDraftService) update(update draftUpdate) (backend.DraftLocation, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	return backend.ReplaceTextDraft(d.backend, update.UID, update.Folder, update.DraftPatch)
}

func registerDraftTools(s *server.MCPServer, service draftService) {
	s.AddTool(mcp.NewTool("save_draft",
		mcp.WithDescription("Create an unsent email draft in the Drafts folder."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithString("to", mcp.Required(), mcp.Description("Recipient email address")),
		mcp.WithString("cc", mcp.Description("CC recipients")),
		mcp.WithString("subject", mcp.Required(), mcp.Description("Email subject")),
		mcp.WithString("body", mcp.Required(), mcp.Description("Markdown draft body")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var draft draftCreate
		if err := req.BindArguments(&draft); err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		for _, field := range []string{"to", "subject", "body"} {
			if _, err := req.RequireString(field); err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
		}
		location, err := service.save(draft)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if location.UID == 0 {
			return mcp.NewToolResultText(fmt.Sprintf("Draft saved in folder=%q; UID could not be confirmed. Use list_drafts before editing or retrying.", location.Folder)), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Draft saved (UID: %d) folder=%q", location.UID, location.Folder)), nil
	})

	s.AddTool(mcp.NewTool("list_drafts",
		mcp.WithDescription("List unsent drafts with their canonical folders and identifiers."),
		mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		drafts, err := service.list()
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		if len(drafts) == 0 {
			return mcp.NewToolResultText("No drafts found"), nil
		}
		var sb strings.Builder
		fmt.Fprintf(&sb, "%d drafts:\n", len(drafts))
		for i, d := range drafts {
			fmt.Fprintf(&sb, "%d. [%s] → %s (%s) UID=%d folder=%q\n", i+1, d.Subject, d.To, d.Date.Format("2006-01-02 15:04"), d.UID, d.Folder)
		}
		return mcp.NewToolResultText(sb.String()), nil
	})

	s.AddTool(mcp.NewTool("get_draft",
		mcp.WithDescription("Read an unsent draft including its body and recipient fields."),
		mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false),
		mcp.WithNumber("uid", mcp.Required(), mcp.Description("Draft UID from list_drafts")),
		mcp.WithString("folder", mcp.Required(), mcp.Description("Exact draft folder from list_drafts")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		var target draftTarget
		if err := req.BindArguments(&target); err != nil || target.UID == 0 || strings.TrimSpace(target.Folder) == "" {
			return mcp.NewToolResultError("A nonzero draft UID and canonical folder are required"), nil
		}
		draft, err := service.get(target)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		raw, err := json.Marshal(draft)
		if err != nil {
			return nil, err
		}
		return mcp.NewToolResultText(string(raw)), nil
	})

	s.AddTool(mcp.NewTool("update_draft",
		mcp.WithDescription("Edit an existing standalone plain-text draft. Supplied fields replace their old values. Returns the new draft UID; rich, attached and threaded drafts must be edited in Herald."),
		mcp.WithReadOnlyHintAnnotation(false), mcp.WithDestructiveHintAnnotation(true),
		mcp.WithNumber("uid", mcp.Required(), mcp.Description("Draft UID from list_drafts")),
		mcp.WithString("folder", mcp.Required(), mcp.Description("Exact draft folder from list_drafts")),
		mcp.WithString("to", mcp.Description("Replace recipients, if supplied")),
		mcp.WithString("cc", mcp.Description("Replace CC recipients, if supplied")),
		mcp.WithString("subject", mcp.Description("Replace subject, if supplied")),
		mcp.WithString("body", mcp.Description("Replace markdown body, if supplied")),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		for field := range req.GetArguments() {
			switch field {
			case "uid", "folder", "to", "cc", "subject", "body":
			default:
				return mcp.NewToolResultError("Unsupported draft field"), nil
			}
		}
		var update draftUpdate
		if err := req.BindArguments(&update); err != nil || update.UID == 0 || strings.TrimSpace(update.Folder) == "" {
			return mcp.NewToolResultError("A nonzero draft UID and canonical folder are required"), nil
		}
		if update.To == nil && update.CC == nil && update.Subject == nil && update.Body == nil {
			return mcp.NewToolResultError("Provide at least one editable field"), nil
		}
		location, err := service.update(update)
		if err != nil {
			return mcp.NewToolResultError(err.Error()), nil
		}
		return mcp.NewToolResultText(fmt.Sprintf("Draft updated (UID: %d) folder=%q", location.UID, location.Folder)), nil
	})
}
