package mcpserver

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	"github.com/herald-email/herald-mail-app/internal/models"
	buildversion "github.com/herald-email/herald-mail-app/internal/version"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

const mailCacheStaleAfter = 15 * time.Minute

type mailScope struct {
	source  config.SourceConfig
	path    string
	primary bool
}

type folderCoverage struct {
	cache.CachedMailFolder
	cache.MailSyncObservation
	Freshness string `json:"freshness"`
	Coverage  string `json:"coverage"`
}

type sourceCoverage struct {
	SourceID            string           `json:"source_id"`
	AccountID           string           `json:"account_id"`
	DisplayName         string           `json:"display_name"`
	Provider            string           `json:"provider"`
	Cache               string           `json:"cache"`
	State               string           `json:"state"`
	LastSuccess         *time.Time       `json:"last_successful_sync"`
	InventoryObservedAt *time.Time       `json:"inventory_observed_at"`
	Folders             []folderCoverage `json:"folders"`
}

type scopedMailResult struct {
	Version         string           `json:"version,omitempty"`
	AIProvider      string           `json:"ai_provider,omitempty"`
	DaemonReachable *bool            `json:"daemon_reachable_at_startup,omitempty"`
	Mode            string           `json:"mode"`
	Folder          string           `json:"requested_folder"`
	Sources         []sourceCoverage `json:"sources"`
	CountsLimited   bool             `json:"results_may_be_truncated"`
	ResultCount     int              `json:"result_count"`
	Results         []string         `json:"results"`
	Note            string           `json:"note"`
}

func configuredMailScopes(cfg *config.Config, configPath string, primary *cache.Cache) []mailScope {
	var scopes []mailScope
	for _, source := range cfg.NormalizedSources() {
		if source.Kind == string(models.SourceKindMail) {
			scopes = append(scopes, mailScope{source: source})
		}
	}
	if len(scopes) == 1 {
		scopes[0].primary = true
		return scopes
	}
	if len(scopes) == 0 {
		return scopes
	}
	for i := range scopes {
		scopes[i].path = backend.SourceCachePath(cfg.Cache.DatabasePath, configPath, scopes[i].source.ID)
	}
	// The daemon's primary cache belongs to the first mail source. Search its
	// scoped rows too when both the daemon and multi-account TUI have cached mail.
	first := scopes[0]
	if _, err := os.Stat(first.path); os.IsNotExist(err) {
		scopes[0].primary = true
		return scopes
	}
	if primary != nil {
		folders, err := primary.ScopedMailFolders(first.source.ID, first.source.AccountID)
		if err != nil || len(folders) > 0 {
			first.primary = true
			scopes = append(scopes, first)
		}
	}
	return scopes
}

func optionalMailSelector(req mcp.CallToolRequest, key string) (string, error) {
	value, provided := req.GetArguments()[key]
	if !provided {
		return "", nil
	}
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", fmt.Errorf("%s must be a non-empty string when supplied", key)
	}
	return text, nil
}

func selectMailScopes(scopes []mailScope, req mcp.CallToolRequest) ([]mailScope, error) {
	sourceID, err := optionalMailSelector(req, "source_id")
	if err != nil {
		return nil, err
	}
	accountID, err := optionalMailSelector(req, "account_id")
	if err != nil {
		return nil, err
	}
	var selected []mailScope
	for _, scope := range scopes {
		if sourceID != "" && scope.source.ID != sourceID {
			continue
		}
		if accountID != "" && scope.source.AccountID != accountID {
			continue
		}
		selected = append(selected, scope)
	}
	if len(selected) == 0 {
		return nil, fmt.Errorf("no configured mail source matches source_id/account_id; use get_server_info to discover authorized sources")
	}
	return selected, nil
}

func describeFolder(c *cache.Cache, scope mailScope, folder cache.CachedMailFolder, now time.Time) folderCoverage {
	result := folderCoverage{CachedMailFolder: folder, Freshness: "unknown", Coverage: "unknown"}
	observation, err := c.MailSyncObservation(scope.source.ID, scope.source.AccountID, folder.Folder)
	if err != nil {
		return result
	}
	result.MailSyncObservation = observation
	if result.MailSyncObservation.State == "" {
		result.MailSyncObservation.State = "unknown"
	}
	if observation.LastSuccess != nil {
		result.Freshness = "recent"
		if now.Sub(*observation.LastSuccess) > mailCacheStaleAfter {
			result.Freshness = "stale"
		}
	}
	if observation.State == "offline" {
		result.Freshness = "offline"
	}
	if observation.State == "error" {
		result.Freshness = "unknown"
		result.Coverage = "partial"
	}
	if observation.State == "partial" || observation.State == "syncing" {
		result.Coverage = "partial"
	}
	if observation.ServerCount != nil {
		result.Coverage = "partial"
		if folder.CachedCount == *observation.ServerCount && observation.State == "synced" {
			result.Coverage = "count_matched_at_last_sync"
		}
	}
	return result
}

func inspectMailScope(scope mailScope, primary *cache.Cache, folder, query string, senderOnly, search bool, limit int) (sourceCoverage, []*models.EmailData) {
	result := sourceCoverage{SourceID: scope.source.ID, AccountID: scope.source.AccountID, DisplayName: scope.source.DisplayName, Provider: scope.source.Provider, Cache: "source", State: "unknown", Folders: []folderCoverage{}}
	c := primary
	if scope.primary {
		result.Cache = "primary"
	} else {
		var err error
		c, err = cache.OpenReadOnly(scope.path)
		if err != nil {
			result.State = "cache_unavailable"
			return result, nil
		}
		defer c.Close()
	}
	if c == nil {
		result.State = "cache_unavailable"
		return result, nil
	}
	folders, err := c.ScopedMailFolders(scope.source.ID, scope.source.AccountID)
	if err != nil {
		result.State = "cache_unavailable"
		return result, nil
	}
	if inventory, err := c.ScopedMailFolderInventory(scope.source.ID, scope.source.AccountID); err == nil && !inventory.ObservedAt.IsZero() {
		result.InventoryObservedAt = &inventory.ObservedAt
	}
	for _, item := range folders {
		if folder == "" || folder == item.Folder {
			result.Folders = append(result.Folders, describeFolder(c, scope, item, time.Now()))
		}
	}
	if folder != "" && len(result.Folders) == 0 {
		result.Folders = append(result.Folders, describeFolder(c, scope, cache.CachedMailFolder{Folder: folder}, time.Now()))
	}
	result.State = "unknown"
	var offline, stale, partial, recent bool
	for _, coverage := range result.Folders {
		if coverage.LastSuccess != nil && (result.LastSuccess == nil || coverage.LastSuccess.After(*result.LastSuccess)) {
			result.LastSuccess = coverage.LastSuccess
		}
		offline = offline || coverage.Freshness == "offline"
		stale = stale || coverage.Freshness == "stale"
		recent = recent || coverage.Freshness == "recent"
		partial = partial || coverage.Coverage != "count_matched_at_last_sync" || coverage.Freshness == "unknown"
	}
	switch {
	case offline:
		result.State = "offline"
	case stale:
		result.State = "stale"
	case recent && partial:
		result.State = "partial"
	case recent:
		result.State = "recent"
	}

	if !search {
		return result, nil
	}
	emails, err := c.SearchScopedMail(scope.source.ID, scope.source.AccountID, folder, query, senderOnly, limit+1)
	if err != nil {
		result.State = "search_error"
		return result, nil
	}
	return result, emails
}

func registerScopedMailTools(s *server.MCPServer, c *cache.Cache, cfg *config.Config, configPath string, daemon *daemonConnection) {
	add := func(name, description string, search, senderOnly bool, options ...mcp.ToolOption) {
		options = append(options, mcp.WithDescription(description), mcp.WithReadOnlyHintAnnotation(true), mcp.WithDestructiveHintAnnotation(false), mcp.WithString("source_id", mcp.Description("Optional configured mail source ID; omit to include every matching configured source")), mcp.WithString("account_id", mcp.Description("Optional configured account ID; intersects source_id")))
		s.AddTool(mcp.NewTool(name, options...), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			selected, err := selectMailScopes(configuredMailScopes(cfg, configPath, c), req)
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			folder, err := optionalMailSelector(req, "folder")
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			query := ""
			limit := 100
			if search {
				key := "query"
				if senderOnly {
					key = "sender"
					limit = 200
				}
				query, err = req.RequireString(key)
				if err != nil {
					return mcp.NewToolResultError(err.Error()), nil
				}
				if strings.TrimSpace(query) == "" {
					return mcp.NewToolResultError("search query cannot be blank"), nil
				}
				if !senderOnly && strings.TrimSpace(folder) == "" {
					return mcp.NewToolResultError("folder is required"), nil
				}
			}
			result := scopedMailResult{Mode: "cache_only", Folder: folder, Sources: []sourceCoverage{}, Results: []string{}, Note: "Search covers only cached sender/subject metadata in the listed sources. No provider query or sync was performed. Folder inventories may be incomplete; count matching is historical and does not prove complete mailbox coverage. Stale threshold: 15 minutes. An unqualified folder name includes that name in every selected source. Separate primary and source caches may be reported for the same source; duplicate message refs are returned once."}
			if name == "get_server_info" {
				result.Version = buildversion.Version
				result.AIProvider = cfg.AI.Provider
				reachable := daemon != nil && daemon.available.Load()
				result.DaemonReachable = &reachable
			}
			var emails []*models.EmailData
			seen := make(map[string]bool)
			for _, scope := range selected {
				if err := ctx.Err(); err != nil {
					return nil, err
				}
				coverage, found := inspectMailScope(scope, c, folder, query, senderOnly, search, limit)
				result.Sources = append(result.Sources, coverage)
				if len(found) > limit {
					result.CountsLimited = true
				}
				for _, email := range found {
					ref := email.MessageRef()
					key := string(ref.SourceID) + "\x00" + string(ref.AccountID) + "\x00" + ref.Folder + "\x00" + ref.LocalID
					if !seen[key] {
						seen[key] = true
						emails = append(emails, email)
					}
				}
			}
			sort.SliceStable(emails, func(i, j int) bool { return emails[i].Date.After(emails[j].Date) })
			if len(emails) > limit {
				result.CountsLimited = true
				emails = emails[:limit]
			}
			result.ResultCount = len(emails)
			for _, email := range emails {
				result.Results = append(result.Results, fmt.Sprintf("[%s] %s From: %s Subject: %s %s", email.Folder, email.Date.Format("2006-01-02"), email.Sender, email.Subject, mcpMessageIDRef(email)))
			}
			raw, err := json.MarshalIndent(result, "", "  ")
			if err != nil {
				return nil, err
			}
			return mcp.NewToolResultText(string(raw)), nil
		})
	}
	add("search_emails", "Search cached sender or subject keywords (up to 100 results). Omitted selectors search the named folder across all configured mail sources.", true, false, mcp.WithString("folder", mcp.Required(), mcp.Description("Folder name")), mcp.WithString("query", mcp.Required(), mcp.Description("Sender or subject search terms")))
	add("search_by_sender", "Search cached sender addresses or domains (up to 200 results). Omitted selectors search all configured mail sources.", true, true, mcp.WithString("folder", mcp.Description("Folder name; omit for every cached folder")), mcp.WithString("sender", mcp.Required(), mcp.Description("Sender address or domain substring")))
	add("list_folders", "List last-known, cached and attempted folders by configured mail source, including known empty folders.", false, false)
	add("get_server_info", "Discover configured mail source and account IDs and cached coverage.", false, false)
	add("get_sync_status", "Inspect per-source cached folder freshness and historical sync observations; does not initiate sync.", false, false, mcp.WithString("folder", mcp.Description("Optional folder name")))
}
