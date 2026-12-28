package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	mcpclient "github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

type introspectionTransport func(*http.Request) (*http.Response, error)

func (f introspectionTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func testRemoteConfig() remoteConfig {
	return remoteConfig{
		Resource: "https://mcp.example.test/mcp", Issuer: "https://auth.example.test/realm",
		IntrospectionURL: "https://auth.example.test/realm/introspect",
		IntrospectionID:  "herald", IntrospectionSecret: "test-secret",
		Grants: []remoteGrant{{ClientID: "assistant", Subject: "owner", Scopes: []string{"mail:read"}}},
	}
}

func TestRemoteOAuthAuthorization(t *testing.T) {
	cfg := testRemoteConfig()
	token := map[string]any{
		"active": true, "iss": cfg.Issuer, "aud": []string{cfg.Resource},
		"client_id": "assistant", "sub": "owner", "scope": "mail:read contacts:read mail:send",
		"token_type": "Bearer", "exp": time.Now().Add(time.Minute).Unix(),
	}
	client := &http.Client{Transport: introspectionTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != cfg.IntrospectionURL || r.Method != http.MethodPost {
			t.Fatalf("unexpected introspection destination: %s", r.URL)
		}
		id, secret, ok := r.BasicAuth()
		if !ok || id != cfg.IntrospectionID || secret != cfg.IntrospectionSecret {
			t.Fatal("missing introspection authentication")
		}
		if err := r.ParseForm(); err != nil || r.Form.Get("token") != "test-token" {
			t.Fatal("missing token introspection")
		}
		data, _ := json.Marshal(token)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	consent := true
	h := remoteHandler(cfg, newDemoMCPServer(remoteServerOptions()...), func() error {
		if !consent {
			return errors.New("revoked")
		}
		return nil
	}, client)
	request := func(method, path, auth, origin, host, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "https://mcp.example.test"+path, strings.NewReader(body))
		r.Host = host
		// The named tunnel connects from loopback with the public Host header.
		r.RemoteAddr = "127.0.0.1:43210"
		r = r.WithContext(context.WithValue(r.Context(), http.LocalAddrContextKey, &net.TCPAddr{IP: net.ParseIP("127.0.0.1"), Port: 18081}))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	call := func(body string) *httptest.ResponseRecorder {
		return request("POST", "/mcp", "Bearer test-token", "", "mcp.example.test", body)
	}
	list := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	w := request("GET", "/.well-known/oauth-protected-resource/mcp", "", "", "mcp.example.test", "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), cfg.Issuer) {
		t.Fatalf("resource metadata: %d %s", w.Code, w.Body)
	}
	w = request("POST", "/mcp", "", "", "mcp.example.test", list)
	if w.Code != 401 || !strings.Contains(w.Header().Get("WWW-Authenticate"), "resource_metadata") {
		t.Fatal("missing OAuth challenge")
	}
	for _, host := range []string{"localhost", "evil.example.test"} {
		if w := request("POST", "/mcp", "", "", host, list); w.Code != 403 {
			t.Fatal("unexpected host accepted")
		}
	}
	if w := request("POST", "/mcp", "", "https://evil.example.test", "mcp.example.test", list); w.Code != 403 {
		t.Fatal("cross-origin request allowed")
	}
	w = call(list)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "list_recent_emails") ||
		strings.Contains(w.Body.String(), "list_contacts") || !strings.Contains(w.Body.String(), "dry_run_cleanup_rules") || strings.Contains(w.Body.String(), "save_draft") {
		t.Fatalf("wrong tool visibility: %d %s", w.Code, w.Body)
	}
	w = call(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"list_contacts","arguments":{}}}`)
	if w.Code != 403 || !strings.Contains(w.Header().Get("WWW-Authenticate"), "insufficient_scope") || !strings.Contains(w.Body.String(), "Remote access denied") {
		t.Fatalf("direct unauthorized invocation: %s", w.Body)
	}
	w = call(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_recent_emails","arguments":{"folder":"INBOX"}}}`)
	if w.Code != 200 || strings.Contains(w.Body.String(), "Remote access denied") || !strings.Contains(w.Body.String(), "result") {
		t.Fatalf("authorized call failed: %d %s", w.Code, w.Body)
	}
	for field, bad := range map[string]any{
		"active": false, "iss": "https://evil.example.test", "aud": "https://other.example.test/mcp",
		"client_id": "other-client", "sub": "other-user", "scope": "mail:send",
		"exp": time.Now().Add(-time.Minute).Unix(), "nbf": time.Now().Add(time.Minute).Unix(), "token_type": "Refresh",
	} {
		t.Run(field, func(t *testing.T) {
			old, exists := token[field]
			token[field] = bad
			if got := call(list).Code; got != 401 {
				t.Errorf("invalid token accepted with %s: %d", field, got)
			}
			if exists {
				token[field] = old
			} else {
				delete(token, field)
			}
		})
	}
	consent = false
	if got := call(list).Code; got != 403 {
		t.Fatalf("revoked consent accepted: %d", got)
	}
	consent = true
	client.Transport = introspectionTransport(func(*http.Request) (*http.Response, error) { return nil, errors.New("unavailable") })
	if got := call(list).Code; got != 401 {
		t.Fatalf("introspection outage accepted: %d", got)
	}
}

func TestRemoteConfiguration(t *testing.T) {
	cfg := testRemoteConfig()
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "remote.json")
	data, _ := json.Marshal(cfg)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	// Make the synthetic fixture public explicitly even under the security
	// regression script’s restrictive umask.
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRemoteConfig(path); err == nil {
		t.Fatal("public secret file accepted")
	}
	if err := os.Chmod(path, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadRemoteConfig(path); err != nil {
		t.Fatal(err)
	}
	for _, bind := range []string{"0.0.0.0:8080", ":8080", "localhost:8080", "127.0.0.1:0", "[::]:8080"} {
		if validateRemoteListen(bind) == nil {
			t.Errorf("unexpected bind accepted: %s", bind)
		}
	}
	for _, bind := range []string{"127.0.0.1:8080", "[::1]:8080"} {
		if err := validateRemoteListen(bind); err != nil {
			t.Error(err)
		}
	}
}

func TestRemoteToolScopeMatrix(t *testing.T) {
	matrix := map[string][]string{
		"mail:read":     {"list_recent_emails", "get_email_body", "list_drafts", "get_draft", "get_attachment", "read_attachment_text", "semantic_search_emails", "summarise_email"},
		"contacts:read": {"list_contacts", "search_contacts"},
		"calendar:read": {"list_calendar_events", "get_calendar_event"},
		"mail:write":    {"mark_read", "mark_unread", "archive_email", "move_email"},
		"mail:draft":    {"save_draft", "update_draft"},
		"mail:send":     {"send_email"},
	}
	for scope, names := range matrix {
		identity := remoteIdentity{scopes: map[string]bool{scope: true}}
		for required, tools := range matrix {
			for _, name := range tools {
				if identity.allows(name) != (scope == required || (scope == "mail:write" && name == "save_draft")) {
					t.Errorf("scope %s granted incorrect access to %s", scope, name)
				}
			}
		}
		for _, forbidden := range []string{"delete_email", "run_cleanup_rules", "send_draft", "unknown_tool", "get_contact"} {
			if identity.allows(forbidden) {
				t.Errorf("scope %s unexpectedly permits %s", scope, forbidden)
			}
		}
		if len(names) == 0 {
			t.Fatal("scope has no tested tools")
		}
	}
	identity := remoteIdentity{scopes: map[string]bool{"contacts:read": true, "mail:read": true}}
	if !identity.allows("get_contact") {
		t.Fatal("contact details should require and accept both read scopes")
	}
	cfg := testRemoteConfig()
	cfg.Grants[0].Scopes = append(cfg.Grants[0].Scopes, "mail:send")
	scopes := cfg.discoveryScopes()
	if len(scopes) != 1 || scopes[0] != "mail:read" {
		t.Fatalf("initial discovery advertised write access: %v", scopes)
	}
}

func TestRemoteDraftOnlyDemoWorkflow(t *testing.T) {
	cfg := testRemoteConfig()
	cfg.Grants[0].Scopes = []string{"mail:read", "mail:draft"}
	token := map[string]any{
		"active": true, "iss": cfg.Issuer, "aud": cfg.Resource,
		"client_id": "assistant", "sub": "owner", "scope": "mail:read mail:draft",
		"token_type": "Bearer", "exp": time.Now().Add(time.Minute).Unix(),
	}
	client := &http.Client{Transport: introspectionTransport(func(r *http.Request) (*http.Response, error) {
		data, _ := json.Marshal(token)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	h := remoteHandler(cfg, newDemoMCPServer(remoteServerOptions()...), nil, client)
	call := func(name string, args map[string]any) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		r := httptest.NewRequest(http.MethodPost, cfg.Resource, strings.NewReader(string(body)))
		r.Header.Set("Authorization", "Bearer test-token")
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json, text/event-stream")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	resultUID := func(w *httptest.ResponseRecorder, verb string) uint32 {
		t.Helper()
		var result struct {
			Result struct{ Content []struct{ Text string } }
		}
		var uid uint32
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil ||
			len(result.Result.Content) != 1 {
			t.Fatalf("draft %s failed: %d %s", verb, w.Code, w.Body)
		}
		if _, err := fmt.Sscanf(result.Result.Content[0].Text, "Draft "+verb+" (UID: %d)", &uid); err != nil || uid == 0 {
			t.Fatalf("invalid draft location: %s", w.Body)
		}
		return uid
	}
	w := call("save_draft", map[string]any{"to": "demo@example.test", "subject": "Draft scope test", "body": "Original body"})
	uid := resultUID(w, "saved")
	w = call("get_draft", map[string]any{"uid": uid, "folder": "Drafts"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Original body") {
		t.Fatalf("read draft failed: %d %s", w.Code, w.Body)
	}
	w = call("update_draft", map[string]any{"uid": uid, "folder": "Drafts", "body": "Edited body"})
	editedUID := resultUID(w, "updated")
	w = call("get_draft", map[string]any{"uid": editedUID, "folder": "Drafts"})
	if !strings.Contains(w.Body.String(), "Edited body") || !strings.Contains(w.Body.String(), "Draft scope test") {
		t.Fatalf("edit did not persist: %s", w.Body)
	}
	for _, forbidden := range []string{"send_email", "send_draft", "delete_email", "mark_read", "archive_email", "run_cleanup_rules"} {
		if w := call(forbidden, nil); w.Code != http.StatusForbidden {
			t.Fatalf("draft grant allowed %s: %d %s", forbidden, w.Code, w.Body)
		}
	}
}

func TestRemoteAttachmentCannotWriteToDisk(t *testing.T) {
	s := server.NewMCPServer("test", "1", remoteServerOptions()...)
	called := false
	s.AddTool(mcp.NewTool("get_attachment",
		mcp.WithString("message_id"),
		mcp.WithString("filename"),
		mcp.WithString("dest_path"),
	), func(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
		called = true
		return mcp.NewToolResultText("attachment data"), nil
	})
	identity := remoteIdentity{scopes: map[string]bool{"mail:read": true}}
	ctx := context.WithValue(context.Background(), remoteIdentityKey{}, identity)
	list, _ := json.Marshal(s.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	if strings.Contains(string(list), "dest_path") || !strings.Contains(string(list), "get_attachment") {
		t.Fatalf("unsafe or missing attachment schema: %s", list)
	}
	denied, _ := json.Marshal(s.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"get_attachment","arguments":{"message_id":"test","filename":"file.txt","dest_path":"/tmp/file.txt"}}}`)))
	if called || !strings.Contains(string(denied), "cannot write") {
		t.Fatalf("filesystem destination was not denied: %s", denied)
	}
	result, _ := json.Marshal(s.HandleMessage(ctx, []byte(`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"get_attachment","arguments":{"message_id":"test","filename":"file.txt"}}}`)))
	if !called || !strings.Contains(string(result), "attachment data") {
		t.Fatalf("read-only attachment failed: %s", result)
	}
}

func TestRemoteIntrospectionRejectsMalformedAndOversizedResponses(t *testing.T) {
	cfg := testRemoteConfig()
	token := map[string]any{
		"active": true, "iss": cfg.Issuer, "aud": cfg.Resource,
		"client_id": "assistant", "sub": "owner", "scope": "mail:read",
		"token_type": "Bearer", "exp": time.Now().Add(time.Minute).Unix(),
	}
	raw, err := json.Marshal(token)
	if err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{" {}", strings.Repeat(" ", 65536)} {
		client := &http.Client{Transport: introspectionTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(raw) + suffix))}, nil
		})}
		if _, ok := cfg.introspect(t.Context(), client, "test-token"); ok {
			t.Fatal("malformed or oversized introspection response allowed access")
		}
	}
}

// Exercise the SDK's actual Streamable HTTP handshake and tool requests over
// local TLS, with a separate local TLS introspection endpoint.
func TestRemoteRealMCPClientDraftWorkflow(t *testing.T) {
	server := httptest.NewUnstartedServer(nil)
	defer server.Close()
	resource := "https://" + server.Listener.Addr().String() + "/mcp"
	var active atomic.Bool
	active.Store(true)
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/introspect" {
			t.Error("unexpected introspection request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		id, secret, ok := r.BasicAuth()
		if !ok || id != "herald" || secret != "test-secret" || r.ParseForm() != nil || r.Form.Get("token") != "test-token" {
			t.Error("unexpected introspection authentication")
			http.Error(w, "denied", http.StatusUnauthorized)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"active": active.Load(), "iss": "https://" + r.Host, "aud": resource,
			"client_id": "assistant", "sub": "owner", "scope": "mail:read mail:draft",
			"token_type": "Bearer", "exp": time.Now().Add(time.Minute).Unix(),
		})
	}))
	defer issuer.Close()
	cfg := remoteConfig{
		Resource: resource, Issuer: issuer.URL, IntrospectionURL: issuer.URL + "/introspect",
		IntrospectionID: "herald", IntrospectionSecret: "test-secret",
		Grants: []remoteGrant{{ClientID: "assistant", Subject: "owner", Scopes: []string{"mail:read", "mail:draft"}}},
	}
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	server.Config.Handler = remoteHandler(cfg, newDemoMCPServer(remoteServerOptions()...), nil, issuer.Client())
	server.StartTLS()
	client, err := mcpclient.NewStreamableHttpClient(resource,
		transport.WithHTTPBasicClient(server.Client()),
		transport.WithHTTPHeaders(map[string]string{"Authorization": "Bearer test-token"}))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	if err := client.Start(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Initialize(ctx, mcp.InitializeRequest{Params: mcp.InitializeParams{
		ProtocolVersion: mcp.LATEST_PROTOCOL_VERSION,
		ClientInfo:      mcp.Implementation{Name: "herald-remote-test", Version: "1"},
	}}); err != nil {
		t.Fatal(err)
	}
	list, err := client.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, tool := range list.Tools {
		names[tool.Name] = true
	}
	if !names["get_draft"] || !names["update_draft"] || names["send_email"] {
		t.Fatalf("unexpected remote draft tools: %v", names)
	}
	call := func(name string, args map[string]any) string {
		t.Helper()
		req := mcp.CallToolRequest{}
		req.Params.Name, req.Params.Arguments = name, args
		result, err := client.CallTool(ctx, req)
		if err != nil || result.IsError || len(result.Content) != 1 {
			t.Fatalf("remote %s failed: %v", name, err)
		}
		part, ok := result.Content[0].(mcp.TextContent)
		if !ok {
			t.Fatal("expected textual draft response")
		}
		return part.Text
	}
	saved := call("save_draft", map[string]any{"to": "demo@example.test", "subject": "SDK remote draft", "body": "Before"})
	var uid uint32
	if _, err := fmt.Sscanf(saved, "Draft saved (UID: %d)", &uid); err != nil || uid == 0 {
		t.Fatalf("no saved UID: %s", saved)
	}
	updated := call("update_draft", map[string]any{"uid": uid, "folder": "Drafts", "body": "After"})
	var newUID uint32
	if _, err := fmt.Sscanf(updated, "Draft updated (UID: %d)", &newUID); err != nil || newUID == 0 || newUID == uid {
		t.Fatalf("no replacement UID: %s", updated)
	}
	if text := call("get_draft", map[string]any{"uid": newUID, "folder": "Drafts"}); !strings.Contains(text, "After") {
		t.Fatal("replacement body missing")
	}
	active.Store(false)
	if _, err := client.ListTools(ctx, mcp.ListToolsRequest{}); err == nil {
		t.Fatal("revoked token was accepted by real client")
	}
}

func TestRemoteLoopbackIntrospectionRequiresExactEndpoint(t *testing.T) {
	cfg := testRemoteConfig()
	cfg.IntrospectionLoopbackURL = "http://127.0.0.1:18080/realm/introspect"
	if err := cfg.validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"http://192.168.1.5:18080/realm/introspect",
		"http://localhost:18080/realm/introspect",
		"http://127.0.0.1:18080/realm/token",
		"http://127.0.0.1:18080/realm/introspect?extra=1",
		"http://user@127.0.0.1:18080/realm/introspect",
	} {
		cfg.IntrospectionLoopbackURL = bad
		if cfg.validate() == nil {
			t.Fatalf("accepted unsafe loopback endpoint %q", bad)
		}
	}
	cfg.IntrospectionLoopbackURL = "http://127.0.0.1:18080/realm/introspect"
	client := &http.Client{Transport: introspectionTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != cfg.IntrospectionLoopbackURL {
			t.Fatal("did not use private loopback endpoint")
		}
		data, _ := json.Marshal(map[string]any{"active": true, "iss": cfg.Issuer, "aud": cfg.Resource, "client_id": "assistant", "sub": "owner", "scope": "mail:read", "token_type": "Bearer", "exp": time.Now().Add(time.Minute).Unix()})
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(string(data)))}, nil
	})}
	if _, ok := cfg.introspect(context.Background(), client, "test-token"); !ok {
		t.Fatal("valid issuer token rejected")
	}
}
