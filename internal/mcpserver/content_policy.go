package mcpserver

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
)

// resolveMembership returns an owned handle when a source has its own database.
func resolveMembership(c *cache.Cache, cfg *config.Config, path string, ref models.MessageRef) (*cache.Cache, *models.EmailData, func(), error) {
	noop := func() {}
	if parsed, ok := models.MessageRefFromLocalID(ref.LocalID); ok {
		if ref.SourceID == "" {
			ref.SourceID = parsed.SourceID
		}
		if ref.AccountID == "" {
			ref.AccountID = parsed.AccountID
		}
	}
	if cfg != nil && len(cfg.NormalizedSources()) > 1 && ref.SourceID != "" {
		found := false
		for _, scope := range configuredMailScopes(cfg, path, c) {
			if scope.source.ID != string(ref.SourceID) || ref.AccountID != "" && scope.source.AccountID != string(ref.AccountID) {
				continue
			}
			found = true
			ref.AccountID = models.AccountID(scope.source.AccountID)
			if scope.primary {
				continue
			}
			db, err := cache.OpenReadOnly(scope.path)
			if err != nil {
				continue
			}
			e, err := db.ResolveUniqueRef(ref)
			if err == nil {
				return db, e, func() { _ = db.Close() }, nil
			}
			_ = db.Close()
		}
		if !found {
			return nil, nil, noop, fmt.Errorf("source unavailable")
		}
	}
	e, err := c.ResolveUniqueRef(ref)
	return c, e, noop, err
}

// readMCPEmailBody falls back to the private daemon for an uncached message.
// The cache supplies the canonical identity; caller input cannot select a
// different account or folder. Both original HTML and plain text are screened.
func readMCPEmailBody(c *cache.Cache, cfg *config.Config, path string, daemon *daemonConnection, requested models.MessageRef) (string, error) {
	primary := c
	c, email, closeDB, err := resolveMembership(c, cfg, path, requested)
	defer closeDB()
	if err != nil {
		return "", err
	}
	ref := email.MessageRef()
	body, err := c.GetAIContextBodyByRef(ref)
	if err != nil || strings.TrimSpace(body) != "" || daemon == nil {
		return body, err
	}
	query := url.Values{
		"source_id": {string(ref.SourceID)}, "account_id": {string(ref.AccountID)},
		"folder": {ref.Folder}, "local_id": {ref.LocalID}, "uid": {fmt.Sprint(ref.UID)}, "uid_validity": {fmt.Sprint(ref.UIDValidity)},
	}
	prefix := "/v1/emails/"
	if len(cfg.NormalizedSources()) > 1 {
		prefix = "/v1/mcp-read/"
		if c != primary {
			query.Set("cache", "source")
		}
	}
	raw, status, err := daemon.get(prefix + url.PathEscape(ref.MessageID) + "/body?" + query.Encode())
	if err != nil {
		return "", err
	}
	if status != http.StatusOK {
		return "", fmt.Errorf("could not fetch message body (daemon HTTP %d)", status)
	}
	var fetched models.EmailBody
	if err := json.Unmarshal(raw, &fetched); err != nil {
		return "", fmt.Errorf("invalid daemon body response")
	}
	if fetched.MessageID != "" && strings.Trim(fetched.MessageID, "<>") != strings.Trim(ref.MessageID, "<>") {
		return "", fmt.Errorf("daemon returned a different message")
	}
	if err := aipolicy.CheckRetrieved(email.Sender, email.Subject, fetched.TextPlain, fetched.TextHTML); err != nil {
		return "", err
	}
	return fetched.TextPlain, nil
}

func screenMCPResult(result *mcp.CallToolResult) *mcp.CallToolResult {
	for _, part := range result.Content {
		if text, ok := part.(mcp.TextContent); ok {
			screened := aipolicy.ScreenRetrieved(text.Text)
			if len(screened.Reasons) > 0 {
				return mcp.NewToolResultError(screened.Text)
			}
			var decoded any
			if json.Unmarshal([]byte(text.Text), &decoded) == nil {
				if err := aipolicy.CheckStructuredRetrieved(decoded); err != nil {
					return mcp.NewToolResultError(err.Error())
				}
			}
		}
	}
	if result.StructuredContent != nil {
		if err := aipolicy.CheckStructuredRetrieved(result.StructuredContent); err != nil {
			return mcp.NewToolResultError(err.Error())
		}
	}
	return result
}

// Do not turn a completed mutation into a reported failure due to its receipt.
// Treat every read channel, including attachment errors, as untrusted.
func screenMCPResponse(req mcp.CallToolRequest, result *mcp.CallToolResult) *mcp.CallToolResult {
	// Local dest_path saves are write receipts or conflict errors, not screened reads.
	if req.Params.Name == "get_attachment" && !readOnlyMCPRequest(req) {
		return result
	}
	if !result.IsError && !readOnlyMCPRequest(req) {
		switch req.Params.Name {
		case "summarise_email", "summarise_thread", "extract_action_items", "draft_reply", "semantic_search_emails", "semantic_search_contacts":
		default:
			return result
		}
	}
	if attachmentRead(req) {
		if result.IsError {
			if meta, ok := result.StructuredContent.(map[string]any); ok {
				if state, ok := meta["state"].(string); ok {
					return attachmentState(result, state)
				}
			}
			return partError("unavailable")
		}
		if screenMCPResult(result).IsError {
			return partError("withheld")
		}
		return attachmentState(result, "screened")
	}
	status := "text_screened"
	result = screenMCPResult(result)
	if result.IsError {
		status = "withheld"
	}
	if result.Meta == nil {
		result.Meta = &mcp.Meta{}
	}
	if result.Meta.AdditionalFields == nil {
		result.Meta.AdditionalFields = map[string]any{}
	}
	result.Meta.AdditionalFields["herald/untrustedContent"] = true
	result.Meta.AdditionalFields["herald/contentScreening"] = status
	return result
}
