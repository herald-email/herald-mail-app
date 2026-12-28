package mcpserver

import (
	"context"
	"fmt"
	"github.com/herald-email/herald-mail-app/internal/daemonapi"
	"mime"

	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/herald-email/herald-mail-app/internal/aipolicy"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/filesafe"
	"github.com/herald-email/herald-mail-app/internal/inspection"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func partError(state string) *mcp.CallToolResult {
	result := mcp.NewToolResultError("Attachment " + state + ". No content returned.")
	result.StructuredContent = map[string]any{"state": state, "untrusted": true}
	return result
}

func registerAttachmentTools(s *server.MCPServer, c *cache.Cache, cfg *config.Config, path string, d *daemonConnection) {
	for _, name := range []string{"list_attachments", "get_attachment", "read_attachment_text"} {
		inspect := name == "read_attachment_text"
		list := name == "list_attachments"
		opts := []mcp.ToolOption{mcp.WithReadOnlyHintAnnotation(list || inspect), mcp.WithDestructiveHintAnnotation(false), mcp.WithString("message_id", mcp.Required()), mcp.WithString("local_id"), mcp.WithString("source_id"), mcp.WithString("account_id"), mcp.WithString("folder"), mcp.WithNumber("uid"), mcp.WithNumber("uid_validity")}
		if list {
			opts = append(opts, mcp.WithDescription("List screened untrusted MIME part metadata only. Original bytes are unavailable in read responses."))
		} else if inspect {
			opts = append(opts, mcp.WithDescription("Explicit local inspection of one supported image, PDF or DOCX. Returns only screened untrusted text after complete inspection. No original bytes, actions or filesystem writes."), mcp.WithString("part_id"), mcp.WithString("filename"))
		} else {
			opts = append(opts, mcp.WithDescription("Read fully screened untrusted UTF-8 text by part_id or unique filename. Binary and uncertain reads are refused. Local dest_path saves the original exclusively with separate write approval."), mcp.WithString("part_id"), mcp.WithString("filename"), mcp.WithString("dest_path"))
		}
		s.AddTool(mcp.NewTool(name, opts...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			defer cancel()
			if d == nil || !d.available.Load() && !d.probe() {
				return mcp.NewToolResultError("daemon not running or access denied"), nil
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
			if inspect {
				if _, supplied := req.GetArguments()["dest_path"]; supplied {
					return partError("unsupported"), nil
				}
				result := inspection.Inspect(ctx, func(ctx context.Context) (models.Attachment, error) {
					parts, err := daemonapi.ReadParts(ctx, d.client, d.baseURL, ref, sel, false, len(cfg.NormalizedSources()) > 1, db != c)
					if err != nil {
						return models.Attachment{}, err
					}
					return parts[0], nil
				}, func() bool {
					_, err := db.ResolveUniqueRef(ref)
					return err == nil && cfg.CheckSharing("mcp") == nil
				})
				if result.State != inspection.Screened {
					return partError(string(result.State)), nil
				}
				return mcp.NewToolResultText(result.Text), nil
			}
			parts, err := daemonapi.ReadParts(ctx, d.client, d.baseURL, ref, sel, list, len(cfg.NormalizedSources()) > 1, db != c)
			if err != nil {
				return partError("unavailable"), nil
			}
			if _, err = db.ResolveUniqueRef(ref); err != nil || ctx.Err() != nil || cfg.CheckSharing("mcp") != nil {
				return partError("unavailable"), nil
			}
			if list {
				var out strings.Builder
				fmt.Fprintf(&out, "%d attachment(s)\n", len(parts))
				for _, a := range parts {
					if aipolicy.CheckRetrieved(a.Filename, a.MIMEType, a.PartPath) != nil {
						return partError("withheld"), nil
					}
					fmt.Fprintf(&out, "part_id=%s %s (%s, %d bytes)\n", a.PartPath, a.Filename, a.MIMEType, a.Size)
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
