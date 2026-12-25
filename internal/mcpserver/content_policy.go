package mcpserver

import (
	"encoding/json"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/mark3labs/mcp-go/mcp"
)

// Screen plaintext and available original HTML before truncating or returning
// it to a model/client. Never modify the underlying cached message.
func screenedEmailBody(c *cache.Cache, id string) (string, error) {
	email, err := c.GetEmailByID(id)
	if err != nil {
		return "", err
	}
	return c.GetAIContextBodyByRef(email.MessageRef())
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
// Read tools and model text results are untrusted; opaque attachment bytes
// retain their existing response shape and carry explicit screening metadata.
func screenMCPResponse(req mcp.CallToolRequest, result *mcp.CallToolResult) *mcp.CallToolResult {
	if result.IsError {
		return screenMCPResult(result)
	}
	if !readOnlyMCPRequest(req) {
		switch req.Params.Name {
		case "summarise_email", "summarise_thread", "extract_action_items", "draft_reply", "semantic_search_emails", "semantic_search_contacts":
		default:
			return result
		}
	}
	status := "text_screened"
	if req.Params.Name == "get_attachment" {
		status = "attachment_mime_dependent"
	} else {
		result = screenMCPResult(result)
	}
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
