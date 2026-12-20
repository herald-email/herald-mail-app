package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/mark3labs/mcp-go/mcp"
)

// The locally configured reviewer receives the exact action via stdin. Never
// put message data on the process command line, delegate to a shell, forward
// the server's credentials, or accept an approval field from an MCP caller.
func reviewLocalAction(ctx context.Context, cfg *config.Config, req mcp.CallToolRequest) bool {
	if !filepath.IsAbs(cfg.MCPApprovalCommand) {
		return false
	}
	data, err := json.Marshal(struct {
		Accounts  string         `json:"accounts"`
		Tool      string         `json:"tool"`
		Arguments map[string]any `json:"arguments"`
	}{cfg.SharingAccounts(), req.Params.Name, req.GetArguments()})
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, cfg.MCPApprovalCommand)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stdin = bytes.NewReader(data)
	cmd.WaitDelay = time.Second
	return cmd.Run() == nil && ctx.Err() == nil
}
