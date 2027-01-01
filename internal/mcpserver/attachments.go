package mcpserver

import (
	"context"
	"fmt"
	"mime"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/inspection"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func attachmentRead(req mcp.CallToolRequest) bool {
	switch req.Params.Name {
	case "list_attachments", "read_attachment_text":
		return true
	case "get_attachment":
		return readOnlyMCPRequest(req)
	}
	return false
}

func attachmentState(result *mcp.CallToolResult, state string) *mcp.CallToolResult {
	result.Meta = &mcp.Meta{AdditionalFields: map[string]any{"herald/untrustedContent": true, "herald/contentScreening": state}}
	result.StructuredContent = map[string]any{"state": state, "untrusted": true}
	return result
}

func partError(state string) *mcp.CallToolResult {
	result := mcp.NewToolResultError("Attachment " + state + ". No content returned.")
	return attachmentState(result, state)
}

func registerAttachmentTools(s *server.MCPServer, c *cache.Cache, cfg *config.Config, path string, d *daemonConnection) {
	for _, name := range []string{"list_attachments", "get_attachment", "read_attachment_text"} {
		inspect := name == "read_attachment_text"
		list := name == "list_attachments"
		opts := []mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(list || inspect), mcp.WithDestructiveHintAnnotation(false), mcp.WithString("message_id", mcp.Required()), membershipOptions, mcp.WithString("folder")}
		if list {
			opts = append(opts, mcp.WithDescription("List MIME part metadata. structuredContent.state is the authoritative outcome. Only screened returns untrusted metadata. denied, withheld, incomplete, unsupported and unavailable return no original bytes. HTTP authentication, JSON-RPC validation and older daemons can fail before this contract."))
		} else if inspect {
			opts = append(opts, mcp.WithDescription("Inspect one image, PDF or DOCX locally. structuredContent.state is the authoritative outcome. Only screened returns untrusted visible text. denied, withheld, incomplete, unsupported and unavailable return no original bytes, actions or filesystem writes."), mcp.WithString("part_id"), mcp.WithString("filename"))
		} else {
			opts = append(opts, mcp.WithDescription("Read UTF-8 text by part_id or unique filename. structuredContent.state is the authoritative outcome. Only screened returns untrusted text, including ordinary charset=utf-8. Binary reads are refused. A separately approved local dest_path saves original bytes without overwriting and uses its own write receipt or conflict error."), mcp.WithString("part_id"), mcp.WithString("filename"), mcp.WithString("dest_path"))
		}
		s.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if ctx.Err() != nil {
				return partError("incomplete"), nil
			}
			if d == nil || !d.available.Load() && !d.probe() {
				return attachmentState(mcp.NewToolResultError("Attachment unavailable (daemon not running or access denied)."), "unavailable"), nil
			}
			id, err := req.RequireString("message_id")
			if err != nil || id == "" {
				return partError("unavailable"), nil
			}
			ref, err := membershipRequest(req, id)
			if err != nil {
				return partError("unavailable"), nil
			}
			db, e, closeDB, err := resolveMembership(c, cfg, path, ref)
			if err != nil {
				return partError("unavailable"), nil
			}
			defer closeDB()
			ref = e.MessageRef()
			sel := models.PartSelector{ID: req.GetString("part_id", ""), Filename: req.GetString("filename", "")}
			if !list && sel.ID == "" && sel.Filename == "" {
				return partError("unavailable"), nil
			}
			if _, supplied := req.GetArguments()["dest_path"]; supplied && (inspect || list || req.GetString("dest_path", "") == "") {
				return partError("unsupported"), nil
			}
			// A cancelled operation or a revoked grant overrides a worker result.
			readStatus := func() string {
				if cfg.CheckSharing("mcp") != nil {
					return "denied"
				}
				if ctx.Err() != nil {
					return "incomplete"
				}
				if _, err := db.ResolveUniqueRef(ref); err != nil {
					return "unavailable"
				}
				return ""
			}
			if inspect {
				result := inspection.Inspect(ctx, func(ctx context.Context) (models.Attachment, error) {
					parts, err := daemonapi.ReadParts(ctx, d.client, d.baseURL, ref, sel, false, len(cfg.NormalizedSources()) > 1, db != c)
					if err != nil {
						return models.Attachment{}, err
					}
					return parts[0], nil
				}, func() bool {
					return readStatus() == ""
				})
				if state := readStatus(); state != "" {
					return partError(state), nil
				}
				if result.State != inspection.Screened {
					return partError(string(result.State)), nil
				}
				return mcp.NewToolResultText(result.Text), nil
			}
			parts, err := daemonapi.ReadParts(ctx, d.client, d.baseURL, ref, sel, list, len(cfg.NormalizedSources()) > 1, db != c)
			if state := readStatus(); state != "" {
				return partError(state), nil
			}
			if err != nil {
				return partError("unavailable"), nil
			}
			if list {
				var out strings.Builder
				fmt.Fprintf(&out, "%d attachment(s)\n", len(parts))
				for _, a := range parts {
					if strings.IndexFunc(a.Filename+a.MIMEType+a.PartPath, unicode.IsControl) >= 0 || aipolicy.CheckRetrieved(a.Filename, a.MIMEType, a.PartPath) != nil {
						return partError("withheld"), nil
					}
					fmt.Fprintf(&out, "part_id=%s %s (%s, %d bytes)\n", a.PartPath, a.Filename, a.MIMEType, a.Size)
				}
				if out.Len() > aipolicy.MaxRetrievedBytes {
					return partError("incomplete"), nil
				}
				return mcp.NewToolResultText(out.String()), nil
			}
			a := parts[0]
			if dest := req.GetString("dest_path", ""); dest != "" {
				if cfg.CheckSharing("mcp_write") != nil || ctx.Err() != nil {
					return partError("unavailable"), nil
				}
				if err := filesafe.WriteFileExclusive(dest, a.Data, 0600); err != nil {
					if conflict, ok := filesafe.AsExistingFileError(err); ok {
						return mcp.NewToolResultError("file already exists (suggested: " + conflict.SuggestedPath + ")"), nil
					}
					return partError("unavailable"), nil
				}
				return mcp.NewToolResultText("Saved to " + dest), nil
			}
			return screenedPartText(a), nil
		})
	}
}

func screenedPartText(a models.Attachment) *mcp.CallToolResult {
	media, params, err := mime.ParseMediaType(a.MIMEType)
	if err != nil || !strings.HasPrefix(media, "text/") && media != "application/json" && media != "application/xml" || len(a.Data) > aipolicy.MaxRetrievedBytes || !utf8.Valid(a.Data) {
		return partError("unsupported")
	}
	switch strings.ToLower(params["charset"]) {
	case "", "utf-8", "us-ascii":
	default:
		return partError("unsupported")
	}
	text := string(a.Data)
	if strings.IndexFunc(text, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' && r != '\r' }) >= 0 {
		return partError("unsupported")
	}
	if aipolicy.CheckRetrieved(a.Filename, a.MIMEType, text) != nil {
		return partError("withheld")
	}
	return mcp.NewToolResultText(text)
}
