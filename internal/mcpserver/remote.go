package mcpserver

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"maps"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/herald-email/herald-mail-app/internal/storageguard"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

// A remote grant is an intersection of the authorization server's token scopes
// and the operator's explicit allowlist for an individual (client, subject).
type remoteGrant struct {
	ClientID string   `json:"client_id"`
	Subject  string   `json:"subject"`
	Scopes   []string `json:"scopes"`
}

type remoteConfig struct {
	Resource                 string        `json:"resource"`
	Issuer                   string        `json:"issuer"`
	IntrospectionURL         string        `json:"introspection_url"`
	IntrospectionLoopbackURL string        `json:"introspection_loopback_url,omitempty"`
	IntrospectionID          string        `json:"introspection_client_id"`
	IntrospectionSecret      string        `json:"introspection_client_secret"`
	Grants                   []remoteGrant `json:"grants"`
}

// Only reviewed tools are eligible for remote access. Read annotations alone
// are insufficient: some existing tools invoke AI or write to local disk.
var remoteToolScopes = map[string]string{
	"get_server_info": "mail:read", "get_sync_status": "mail:read",
	"list_folders": "mail:read", "list_recent_emails": "mail:read",
	"list_unread_emails": "mail:read", "search_emails": "mail:read",
	"search_by_sender": "mail:read", "search_by_date": "mail:read",
	"get_sender_stats": "mail:read", "get_email_classifications": "mail:read",
	"get_email_body": "mail:read", "get_thread": "mail:read",
	"semantic_search_emails": "mail:read", "summarise_email": "mail:read",
	"summarise_thread": "mail:read", "extract_action_items": "mail:read",
	"draft_reply": "mail:read", "list_classification_prompts": "mail:read",
	"get_custom_category": "mail:read", "list_rules": "mail:read",
	"list_cleanup_rules": "mail:read", "dry_run_cleanup_rules": "mail:read",
	"list_drafts": "mail:read", "get_draft": "mail:read",
	"read_attachment_text": "mail:read", "list_attachments": "mail:read", "get_attachment": "mail:read",
	"list_contacts": "contacts:read", "search_contacts": "contacts:read",
	"semantic_search_contacts": "contacts:read",
	"get_contact":              "contacts:read",
	"list_calendar_events":     "calendar:read", "search_calendar_events": "calendar:read",
	"get_calendar_event": "calendar:read",
	"send_email":         "mail:send",
	"save_draft":         "mail:draft", "update_draft": "mail:draft",
	"mark_read": "mail:write", "mark_unread": "mail:write",
	"archive_email": "mail:write", "move_email": "mail:write",
}

var remoteScopes = []string{"mail:read", "contacts:read", "calendar:read", "mail:draft", "mail:send", "mail:write"}

func httpsURL(s string) (*url.URL, error) {
	u, err := url.Parse(s)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil ||
		u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" {
		return nil, fmt.Errorf("expected an absolute HTTPS URL without credentials, query or fragment")
	}
	return u, nil
}

func (c remoteConfig) validate() error {
	resource, err := httpsURL(c.Resource)
	if err != nil || resource.Path != "/mcp" {
		return fmt.Errorf("remote resource must be an HTTPS URL ending in /mcp")
	}
	issuer, err := httpsURL(c.Issuer)
	if err != nil {
		return fmt.Errorf("invalid OAuth issuer")
	}
	introspection, err := httpsURL(c.IntrospectionURL)
	if err != nil || introspection.Host != issuer.Host {
		return fmt.Errorf("introspection URL must use the configured issuer's HTTPS host")
	}
	if c.IntrospectionLoopbackURL != "" {
		local, err := url.Parse(c.IntrospectionLoopbackURL)
		if err != nil || local.Scheme != "http" || local.User != nil || local.RawQuery != "" ||
			local.ForceQuery || local.Fragment != "" || local.RawPath != "" || local.Path != introspection.Path ||
			validateRemoteListen(local.Host) != nil {
			return fmt.Errorf("loopback introspection must use HTTP, a literal loopback address and the configured introspection path")
		}
	}
	if c.IntrospectionID == "" || c.IntrospectionSecret == "" || len(c.Grants) == 0 {
		return fmt.Errorf("introspection credentials and at least one remote grant are required")
	}
	for _, grant := range c.Grants {
		if grant.ClientID == "" || grant.Subject == "" || len(grant.Scopes) == 0 {
			return fmt.Errorf("each remote grant requires client_id, subject and scopes")
		}
		for _, scope := range grant.Scopes {
			if !slices.Contains(remoteScopes, scope) {
				return fmt.Errorf("unknown remote scope %q", scope)
			}
		}
	}
	return nil
}

// Advertise the minimum configured capability set during initial discovery.
// Write scopes can be requested explicitly or via the tool scope challenge.
func (c remoteConfig) discoveryScopes() []string {
	var read, write []string
	for _, scope := range remoteScopes {
		for _, grant := range c.Grants {
			if slices.Contains(grant.Scopes, scope) {
				if strings.HasSuffix(scope, ":read") || scope == "mail:draft" {
					read = append(read, scope)
				} else {
					write = append(write, scope)
				}
				break
			}
		}
	}
	if len(read) > 0 {
		return read
	}
	return write
}

func loadRemoteConfig(path string) (remoteConfig, error) {
	var cfg remoteConfig
	f, err := storageguard.OpenRegular(path)
	if err != nil {
		return cfg, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return cfg, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 65536 {
		return cfg, fmt.Errorf("remote config must be a private regular file (chmod 600, max 64 KiB)")
	}
	decoder := json.NewDecoder(io.LimitReader(f, 65537))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil {
		return cfg, fmt.Errorf("invalid remote configuration JSON")
	}
	if decoder.Decode(new(any)) != io.EOF {
		return cfg, fmt.Errorf("unexpected data after remote configuration")
	}
	return cfg, cfg.validate()
}

type remoteIdentity struct {
	clientID string
	subject  string
	scopes   map[string]bool
}
type remoteIdentityKey struct{}

func identityFrom(ctx context.Context) remoteIdentity {
	identity, _ := ctx.Value(remoteIdentityKey{}).(remoteIdentity)
	return identity
}

func (i remoteIdentity) allows(tool string) bool {
	scope, known := remoteToolScopes[tool]
	if tool == "save_draft" && i.scopes["mail:write"] {
		return true
	}
	return known && i.scopes[scope] && (tool != "get_contact" || i.scopes["mail:read"])
}

// The private remote policy is explicit approval for scoped draft operations
// and read-only AI helpers. Other mutations retain local per-action approval.
func remoteApprovedRequest(ctx context.Context, req mcp.CallToolRequest) bool {
	identity := identityFrom(ctx)
	if identity.clientID == "" || identity.subject == "" || !identity.allows(req.Params.Name) {
		return false
	}
	switch req.Params.Name {
	case "save_draft", "update_draft":
		return identity.scopes["mail:draft"]
	case "semantic_search_emails", "semantic_search_contacts", "summarise_email",
		"summarise_thread", "extract_action_items", "draft_reply":
		return true
	}
	return false
}

func remoteServerOptions() []server.ServerOption {
	return []server.ServerOption{
		server.WithRecovery(),
		server.WithToolFilter(func(ctx context.Context, tools []mcp.Tool) []mcp.Tool {
			identity := identityFrom(ctx)
			var allowed []mcp.Tool
			for _, tool := range tools {
				if identity.allows(tool.Name) {
					if tool.Name == "get_attachment" {
						tool.InputSchema.Properties = maps.Clone(tool.InputSchema.Properties)
						delete(tool.InputSchema.Properties, "dest_path")
						tool.Description = "Read screened untrusted text by part ID or unique filename. Binary or uncertain content is refused. Remote saves are disabled."
					}
					allowed = append(allowed, tool)
				}
			}
			return allowed
		}),
		server.WithToolHandlerMiddleware(func(next server.ToolHandlerFunc) server.ToolHandlerFunc {
			return func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
				identity := identityFrom(ctx)
				allowed := identity.allows(req.Params.Name)
				log.Printf("remote MCP client=%q subject=%q tool=%q authorized=%t", identity.clientID, identity.subject, req.Params.Name, allowed)
				if !allowed {
					if attachmentRead(req) {
						return partError("denied"), nil
					}
					return mcp.NewToolResultError("Remote access denied: insufficient scope or tool unavailable"), nil
				}
				if req.Params.Name == "get_attachment" {
					if _, supplied := req.GetArguments()["dest_path"]; supplied {
						return attachmentState(mcp.NewToolResultError("Remote attachment download cannot write to the laptop filesystem"), "denied"), nil
					}
				}
				return next(ctx, req)
			}
		}),
	}
}

type introspectionResult struct {
	Active    bool            `json:"active"`
	Issuer    string          `json:"iss"`
	Audience  json.RawMessage `json:"aud"`
	ClientID  string          `json:"client_id"`
	Subject   string          `json:"sub"`
	Scope     string          `json:"scope"`
	TokenType string          `json:"token_type"`
	Expires   int64           `json:"exp"`
	NotBefore int64           `json:"nbf"`
}

func (r introspectionResult) hasAudience(resource string) bool {
	var single string
	if json.Unmarshal(r.Audience, &single) == nil {
		return single == resource
	}
	var multiple []string
	return json.Unmarshal(r.Audience, &multiple) == nil && slices.Contains(multiple, resource)
}

func (c remoteConfig) introspect(ctx context.Context, client *http.Client, token string) (remoteIdentity, bool) {
	form := url.Values{"token": {token}, "token_type_hint": {"access_token"}}
	endpoint := c.IntrospectionURL
	if c.IntrospectionLoopbackURL != "" {
		endpoint = c.IntrospectionLoopbackURL
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		return remoteIdentity{}, false
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	req.SetBasicAuth(url.QueryEscape(c.IntrospectionID), url.QueryEscape(c.IntrospectionSecret))
	resp, err := client.Do(req)
	if err != nil {
		log.Print("remote MCP OAuth introspection request unavailable")
		return remoteIdentity{}, false
	}
	defer resp.Body.Close()
	var result introspectionResult
	now := time.Now().Unix()
	if resp.StatusCode != http.StatusOK {
		log.Printf("remote MCP OAuth introspection rejected with HTTP %d", resp.StatusCode)
		return remoteIdentity{}, false
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 || json.Unmarshal(data, &result) != nil {
		log.Print("remote MCP OAuth introspection returned invalid JSON")
		return remoteIdentity{}, false
	}
	issuerMatch := result.Issuer == c.Issuer
	audienceMatch := result.hasAudience(c.Resource)
	bearer := strings.EqualFold(result.TokenType, "Bearer")
	current := result.Expires > now && result.NotBefore <= now
	if !result.Active || !issuerMatch || !audienceMatch || !bearer || !current {
		log.Printf("remote MCP OAuth token rejected: active=%t issuer_match=%t audience_match=%t bearer=%t current=%t",
			result.Active, issuerMatch, audienceMatch, bearer, current)
		return remoteIdentity{}, false
	}
	identity := remoteIdentity{clientID: result.ClientID, subject: result.Subject, scopes: make(map[string]bool)}
	tokenScopes := strings.Fields(result.Scope)
	for _, grant := range c.Grants {
		if grant.ClientID == result.ClientID && grant.Subject == result.Subject {
			for _, scope := range grant.Scopes {
				if slices.Contains(tokenScopes, scope) {
					identity.scopes[scope] = true
				}
			}
		}
	}
	if len(identity.scopes) == 0 {
		log.Print("remote MCP OAuth token has no matching client, subject and scope grant")
		return remoteIdentity{}, false
	}
	return identity, true
}

func remoteHandler(cfg remoteConfig, s *server.MCPServer, consent func() error, client *http.Client) http.Handler {
	resource, _ := url.Parse(cfg.Resource)
	origin := "https://" + resource.Host
	metadata := origin + "/.well-known/oauth-protected-resource/mcp"
	transport := server.NewStreamableHTTPServer(s,
		server.WithStateLess(true),
		server.WithDisableStreaming(true),
		server.WithAllowedHosts(resource.Host),
	)
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if !strings.EqualFold(r.Host, resource.Host) || len(r.Header.Values("Origin")) > 1 || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != origin) {
			http.Error(w, "Forbidden host or origin", http.StatusForbidden)
			return
		}
		if r.URL.Path == "/.well-known/oauth-protected-resource/mcp" || r.URL.Path == "/.well-known/oauth-protected-resource" {
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resource": cfg.Resource, "authorization_servers": []string{cfg.Issuer},
				"scopes_supported": cfg.discoveryScopes(), "bearer_methods_supported": []string{"header"},
			})
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		challenge := "Bearer resource_metadata=" + strconv.Quote(metadata)
		auth := strings.Fields(r.Header.Get("Authorization"))
		if len(r.Header.Values("Authorization")) != 1 || len(auth) != 2 || !strings.EqualFold(auth[0], "Bearer") || len(auth[1]) > 16384 || r.URL.RawQuery != "" || r.URL.ForceQuery {
			w.Header().Set("WWW-Authenticate", challenge)
			http.Error(w, "OAuth access token required", http.StatusUnauthorized)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			http.Error(w, "Too many requests", http.StatusTooManyRequests)
			return
		}
		identity, ok := cfg.introspect(r.Context(), client, auth[1])
		if !ok {
			w.Header().Set("WWW-Authenticate", challenge+`, error="invalid_token"`)
			http.Error(w, "Access denied", http.StatusUnauthorized)
			return
		}
		if consent != nil && consent() != nil {
			http.Error(w, "Herald MCP sharing consent is required", http.StatusForbidden)
			return
		}
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", http.MethodPost)
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// Inspect the bounded JSON-RPC body for an OAuth scope challenge.
		// The tool middleware independently enforces the same policy.
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		if err != nil {
			http.Error(w, "Request body too large or unreadable", http.StatusBadRequest)
			return
		}
		var request struct {
			Method string `json:"method"`
			Params struct {
				Name string `json:"name"`
			} `json:"params"`
		}
		if json.Unmarshal(body, &request) == nil && request.Method == "tools/call" && !identity.allows(request.Params.Name) {
			name := request.Params.Name
			log.Printf("remote MCP client=%q subject=%q tool=%q authorized=false", identity.clientID, identity.subject, name)
			if scope, known := remoteToolScopes[name]; known {
				if name == "get_contact" {
					scope += " mail:read"
				}
				w.Header().Set("WWW-Authenticate", challenge+`, error="insufficient_scope", scope=`+strconv.Quote(scope))
			}
			http.Error(w, "Remote access denied: insufficient scope or tool unavailable", http.StatusForbidden)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		transport.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), remoteIdentityKey{}, identity)))
	})
}

func validateRemoteListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || (host != "127.0.0.1" && host != "::1") {
		return fmt.Errorf("remote MCP must listen on a literal loopback address")
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return fmt.Errorf("invalid remote MCP port")
	}
	return nil
}

func serveRemote(address string, cfg remoteConfig, s *server.MCPServer, consent func() error) error {
	client := &http.Client{
		Timeout: 5 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	if cfg.IntrospectionLoopbackURL != "" {
		transport := http.DefaultTransport.(*http.Transport).Clone()
		transport.Proxy = nil
		client.Transport = transport
	}
	httpServer := &http.Server{
		Addr: address, Handler: remoteHandler(cfg, s, consent, client),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 60 * time.Second, IdleTimeout: 30 * time.Second,
		MaxHeaderBytes: 32 << 10,
	}
	log.Printf("remote MCP listening on %s for %s", address, cfg.Resource)
	return httpServer.ListenAndServe()
}
