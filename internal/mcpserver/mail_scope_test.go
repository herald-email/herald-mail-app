package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/herald-email/herald-mail-app/internal/backend"
	"github.com/herald-email/herald-mail-app/internal/cache"
	"github.com/herald-email/herald-mail-app/internal/config"
	daemonpkg "github.com/herald-email/herald-mail-app/internal/daemon"
	"github.com/herald-email/herald-mail-app/internal/migration"
	"github.com/herald-email/herald-mail-app/internal/models"
	"github.com/herald-email/herald-mail-app/internal/testmail"
	"github.com/mark3labs/mcp-go/client"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestScopedMailStdioHelper(t *testing.T) {
	if os.Getenv("HERALD_SCOPE_STDIO_HELPER") != "1" {
		return
	}
	for i, arg := range os.Args {
		if arg == "--" {
			if err := Run("herald mcp", os.Args[i+1:]); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			os.Exit(0)
		}
	}
	os.Exit(2)
}

func TestScopedMailRealStdioClient(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Cache.DatabasePath = filepath.Join(dir, "profile.db")
	cfg.AI.Provider = "disabled"
	cfg.Daemon.SocketPath = testDaemonSocket(t)
	cfg.Daemon.PidFile = filepath.Join(dir, "daemon.pid")
	cfg.Daemon.LogFile = filepath.Join(dir, "daemon.log")
	for _, id := range []string{"alpha", "beta"} {
		cfg.Sources = append(cfg.Sources, config.SourceConfig{ID: id + "-mail", Kind: "mail", Provider: "imap", AccountID: id, Credentials: config.CredentialsConfig{Username: id + "@example.test", Password: "fixture"}, IMAP: config.ServerConfig{Host: "127.0.0.1", Port: 1}, SMTP: config.ServerConfig{Host: "127.0.0.1", Port: 1}})
	}
	configPath := filepath.Join(dir, "profile.yaml")
	if err := cfg.Save(configPath); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.GrantSharing(false, false, true)
	if err := cfg.Save(configPath); err != nil {
		t.Fatal(err)
	}
	for _, source := range cfg.NormalizedSources() {
		db, err := cache.New(backend.SourceCachePath(cfg.Cache.DatabasePath, configPath, source.ID))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { db.Close() })
		if err := db.StoreScopedMailFolderList(source.ID, source.AccountID, []string{"INBOX", "Empty", "Unsynced", "Partial"}); err != nil {
			t.Fatal(err)
		}
		if err := db.CacheEmail(&models.EmailData{SourceID: models.SourceID(source.ID), AccountID: models.AccountID(source.AccountID), MessageID: "<shared@example.test>", Sender: source.AccountID + "@sender.test", Subject: "Fixture " + source.AccountID, Folder: "INBOX", Date: time.Now()}); err != nil {
			t.Fatal(err)
		}
		count := 1
		empty := 0
		if err := db.RecordMailSync(source.ID, source.AccountID, "INBOX", "synced", &count); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordMailSync(source.ID, source.AccountID, "Empty", "synced", &empty); err != nil {
			t.Fatal(err)
		}
		if err := db.RecordMailSync(source.ID, source.AccountID, "Partial", "partial", nil); err != nil {
			t.Fatal(err)
		}
		if source.AccountID == "beta" {
			// Persist a deterministic old observation and a later failed connection.
			old := time.Now().Add(-time.Hour).UTC()
			key, _ := json.Marshal([]string{source.ID, source.AccountID, "INBOX"})
			raw, _ := json.Marshal(cache.MailSyncObservation{LastSuccess: &old, LastAttempt: old, State: "synced", ServerCount: &count})
			if err := db.SetMetadata("mail_sync_observation:"+string(key), string(raw)); err != nil {
				t.Fatal(err)
			}
			if err := db.RecordMailSync(source.ID, source.AccountID, "Empty", "offline", nil); err != nil {
				t.Fatal(err)
			}
		}
	}
	c, ctx := openScopedMailClient(t, configPath)
	tools, err := c.ListTools(ctx, mcp.ListToolsRequest{})
	if err != nil {
		t.Fatal(err)
	}
	wanted := map[string]bool{"get_server_info": false, "get_sync_status": false, "list_folders": false, "search_emails": false, "search_by_sender": false}
	for _, tool := range tools.Tools {
		if _, ok := wanted[tool.Name]; ok {
			if _, ok := tool.InputSchema.Properties["source_id"]; !ok {
				t.Errorf("%s lacks source selector", tool.Name)
			}
			if _, ok := tool.InputSchema.Properties["account_id"]; !ok {
				t.Errorf("%s lacks account selector", tool.Name)
			}
			wanted[tool.Name] = true
		}
	}
	for name, found := range wanted {
		if !found {
			t.Fatalf("missing %s", name)
		}
	}
	call := func(name string, args map[string]any) (scopedMailResult, bool) {
		t.Helper()
		if _, ok := wanted[name]; !ok {
			t.Fatalf("unexpected tool %s", name)
		}
		req := mcp.CallToolRequest{}
		req.Params.Name = name
		req.Params.Arguments = args
		start := time.Now()
		response, err := c.CallTool(ctx, req)
		if err != nil {
			t.Fatal(err)
		}
		if response.IsError {
			return scopedMailResult{}, true
		}
		content, ok := response.Content[0].(mcp.TextContent)
		if !ok {
			t.Fatalf("unexpected MCP content %T", response.Content[0])
		}
		var result scopedMailResult
		if err := json.Unmarshal([]byte(content.Text), &result); err != nil {
			t.Fatalf("%s response: %v", name, err)
		}
		t.Logf("%s returned %d cached results from %d cache scopes in %s", name, result.ResultCount, len(result.Sources), time.Since(start).Round(time.Millisecond))
		return result, false
	}
	response, failed := call("get_server_info", nil)
	if failed || len(response.Sources) != 2 {
		t.Fatalf("inventory: %+v", response)
	}
	response, failed = call("search_emails", map[string]any{"query": "Fixture", "folder": "INBOX"})
	if failed || response.ResultCount != 2 {
		t.Fatalf("ambiguous folder search: %+v", response)
	}
	response, failed = call("search_emails", map[string]any{"query": "Fixture", "folder": "INBOX", "source_id": "alpha-mail"})
	if failed || response.ResultCount != 1 || !strings.Contains(response.Results[0], "Fixture alpha") {
		t.Fatalf("scoped search: %+v", response)
	}
	response, failed = call("search_by_sender", map[string]any{"sender": "alpha@sender.test", "account_id": "beta"})
	if failed || response.ResultCount != 0 || len(response.Sources) != 1 {
		t.Fatalf("zero sender search scope: %+v", response)
	}
	response, failed = call("search_by_sender", map[string]any{"sender": "beta@sender.test", "account_id": "beta"})
	if failed || response.ResultCount != 1 || !strings.Contains(response.Results[0], "account_id=beta") {
		t.Fatalf("sender identity: %+v", response)
	}
	response, failed = call("search_emails", map[string]any{"query": "absent", "folder": "INBOX", "account_id": "beta"})
	if failed || response.ResultCount != 0 || response.Sources[0].Folders[0].Freshness != "stale" {
		t.Fatalf("stale negative: %+v", response)
	}
	response, failed = call("list_folders", map[string]any{"account_id": "beta"})
	if failed || len(response.Sources[0].Folders) != 4 {
		t.Fatalf("folder inventory: %+v", response)
	}
	response, failed = call("get_sync_status", map[string]any{"account_id": "beta", "folder": "Empty"})
	if failed || response.Sources[0].Folders[0].Freshness != "offline" || response.Sources[0].Folders[0].LastSuccess == nil {
		t.Fatalf("offline status: %+v", response)
	}
	response, failed = call("get_sync_status", map[string]any{"account_id": "alpha", "folder": "Unsynced"})
	if failed || response.Sources[0].Folders[0].Freshness != "unknown" {
		t.Fatalf("unknown status: %+v", response)
	}
	_, failed = call("search_emails", map[string]any{"query": "Fixture", "folder": "INBOX", "source_id": "alpha-mail", "account_id": "beta"})
	if !failed {
		t.Fatal("mismatched selector accepted")
	}
	response, failed = call("get_sync_status", map[string]any{"account_id": "alpha", "folder": "Partial"})
	if failed || response.Sources[0].Folders[0].Coverage != "partial" {
		t.Fatalf("partial status: %+v", response)
	}
	_, failed = call("search_emails", map[string]any{"query": "Fixture", "folder": "INBOX", "source_id": 123})
	if !failed {
		t.Fatal("malformed source selector expanded search")
	}
	cfg.GrantSharing(false, false, false)
	if err := cfg.Save(configPath); err != nil {
		t.Fatal(err)
	}
	_, failed = call("get_server_info", nil)
	if !failed {
		t.Fatal("revocation ignored by running stdio server")
	}
}

func openScopedMailClient(t *testing.T, configPath string) (*client.Client, context.Context) {
	t.Helper()
	command := os.Getenv("HERALD_MCP_TEST_BINARY")
	args := []string{"mcp", "-config", configPath}
	if command == "" {
		command = os.Args[0]
		args = []string{"-test.run=^TestScopedMailStdioHelper$", "--", "-config", configPath}
	}
	c, err := client.NewStdioMCPClient(command, []string{"HERALD_SCOPE_STDIO_HELPER=1"}, args...)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancel)
	init := mcp.InitializeRequest{}
	init.Params.ProtocolVersion = mcp.LATEST_PROTOCOL_VERSION
	init.Params.ClientInfo = mcp.Implementation{Name: "herald-scope-regression", Version: "1"}
	initialized, err := c.Initialize(ctx, init)
	if err != nil {
		if stderr, ok := client.GetStderr(c); ok {
			c.Close()
			detail, _ := io.ReadAll(stderr)
			t.Fatalf("initialize stdio: %v (%s)", err, detail)
		}
		t.Fatal(err)
	}
	t.Logf("stdio server version %s", initialized.ServerInfo.Version)
	return c, ctx
}

func TestScopedMailVirtualLab(t *testing.T) {
	lab := testmail.Start(t)
	dir := t.TempDir()
	cfg := lab.Account(testmail.DefaultAliceAddress).Config(filepath.Join(dir, "profile.db"))
	cfg.Daemon.SocketPath = testDaemonSocket(t)
	cfg.Daemon.PidFile = filepath.Join(dir, "daemon.pid")
	cfg.Daemon.LogFile = filepath.Join(dir, "daemon.log")
	cfg.Sync.Background = false
	cfg.Sync.Idle = false
	for i, address := range []string{testmail.DefaultAliceAddress, testmail.DefaultBobAddress} {
		account := lab.Account(address)
		id := []string{"alpha", "beta"}[i]
		account.AppendEML("INBOX", rawVirtualLabTextMessage(id+"@sender.test", address, "Virtual fixture "+id, "<shared@scope.test>", "Synthetic body "+id))
		child := account.Config("")
		cfg.Sources = append(cfg.Sources, config.SourceConfig{ID: id + "-mail", AccountID: id, Kind: "mail", Provider: "protonmail", Credentials: child.Credentials, IMAP: child.Server, SMTP: child.SMTP})
	}
	configPath := filepath.Join(dir, "profile.yaml")
	if err := cfg.Save(configPath); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(configPath)
	if err != nil {
		t.Fatal(err)
	}
	cfg.GrantSharing(false, false, true)
	if err := cfg.Save(configPath); err != nil {
		t.Fatal(err)
	}
	// Complete the profile migration before concurrent cache readers start,
	// as the real CLI does. The stdio client then acquires a shared lease.
	cfg, release, err := migration.Open(configPath)
	if err != nil {
		t.Fatal(err)
	}
	release()
	// Start the real daemon on the same profile. Its primary cache remains
	// available to legacy daemon-backed operations.
	daemon, err := daemonpkg.New(cfg, configPath)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- daemon.Start() }()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = daemon.Shutdown(ctx)
		if err := <-done; err != nil && !errors.Is(err, http.ErrServerClosed) {
			t.Error(err)
		}
	})
	daemonClient, err := newDaemonConnection(cfg, configPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(daemonClient.client.CloseIdleConnections)
	deadlineProbe := time.Now().Add(5 * time.Second)
	for !daemonClient.probe() {
		if time.Now().After(deadlineProbe) {
			t.Fatal("daemon unavailable")
		}
		time.Sleep(25 * time.Millisecond)
	}
	// Populate the exact per-source caches used by the multi-account TUI.
	b, err := backend.NewMultiLocal(cfg, configPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { b.Close() })
	if err := b.SwitchAccount(backend.AllAccountsSourceID); err != nil {
		t.Fatal(err)
	}
	b.Load("INBOX")
	completed := map[models.SourceID]bool{}
	timeout := time.After(10 * time.Second)
	for len(completed) < 2 {
		select {
		case event := <-b.SyncEvents():
			if event.Phase == models.SyncPhaseError {
				t.Fatalf("sync failed for %s", event.SourceID)
			}
			if event.Phase == models.SyncPhaseComplete {
				completed[event.SourceID] = true
			}
		case <-timeout:
			t.Fatal("timed out syncing sources")
		}
	}
	timeline, err := b.GetTimelineEmails("INBOX")
	if err != nil || len(timeline) != 2 {
		t.Fatalf("TUI backend expected two rows, got %d: %v", len(timeline), err)
	}
	c, ctx := openScopedMailClient(t, configPath)
	req := mcp.CallToolRequest{}
	req.Params.Name = "search_emails"
	req.Params.Arguments = map[string]any{"folder": "INBOX", "query": "Virtual fixture"}
	response, err := c.CallTool(ctx, req)
	if err != nil || response.IsError {
		t.Fatalf("MCP search: %v", err)
	}
	var result scopedMailResult
	if err := json.Unmarshal([]byte(response.Content[0].(mcp.TextContent).Text), &result); err != nil {
		t.Fatal(err)
	}
	if result.ResultCount != len(timeline) || len(result.Sources) != 2 {
		t.Fatalf("MCP scope differs from TUI: %+v", result)
	}
	for _, source := range result.Sources {
		if len(source.Folders) != 1 || source.Folders[0].LastSuccess == nil || source.Folders[0].CachedCount != 1 {
			t.Fatalf("missing real sync observation: %+v", source)
		}
	}
	for _, e := range timeline {
		if e.SourceID != "beta-mail" {
			continue
		}
		bodyReq := mcp.CallToolRequest{}
		bodyReq.Params.Name = "get_email_body"
		bodyReq.Params.Arguments = map[string]any{"message_id": e.MessageID, "local_id": e.LocalID}
		body, err := c.CallTool(ctx, bodyReq)
		if err != nil || body.IsError || !strings.Contains(body.Content[0].(mcp.TextContent).Text, "Synthetic body beta") || strings.Contains(body.Content[0].(mcp.TextContent).Text, "body alpha") {
			t.Fatalf("second source body: %+v %v", body, err)
		}
	}
	// Sync a new arrival via the daemon's primary cache while the TUI source
	// cache remains unchanged. The two cache views must be combined and deduped.
	alice := lab.Account(testmail.DefaultAliceAddress)
	alice.AppendEML("INBOX", rawVirtualLabTextMessage("alpha@sender.test", alice.Address, "Virtual fixture daemon-only", "<daemon-only@scope.test>", "Synthetic body"))
	if _, status, err := daemonClient.post("/v1/sync", map[string]string{"folder": "INBOX"}); err != nil || status != http.StatusAccepted {
		t.Fatalf("daemon sync: %d %v", status, err)
	}
	primary, err := cache.OpenReadOnly(cfg.Cache.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	deadline := time.Now().Add(5 * time.Second)
	for {
		observation, err := primary.MailSyncObservation("alpha-mail", "alpha", "INBOX")
		if err == nil && observation.LastSuccess != nil && observation.ServerCount != nil && *observation.ServerCount == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("daemon cache did not record successful sync")
		}
		time.Sleep(25 * time.Millisecond)
	}
	response, err = c.CallTool(ctx, req)
	if err != nil || response.IsError {
		t.Fatalf("MCP search across caches: %v", err)
	}
	if err := json.Unmarshal([]byte(response.Content[0].(mcp.TextContent).Text), &result); err != nil {
		t.Fatal(err)
	}
	if result.ResultCount != 3 || len(result.Sources) != 3 {
		t.Fatalf("daemon and multi-account cache scope: %+v", result)
	}
	// Sync an overlapping copy through the same daemon. INBOX must remain searchable.
	alice.AppendEML("All Mail", rawVirtualLabTextMessage("alpha@sender.test", alice.Address, "Virtual fixture daemon-only", "<daemon-only@scope.test>", "Synthetic body"))
	if _, status, err := daemonClient.post("/v1/sync", map[string]string{"folder": "All Mail"}); err != nil || status != http.StatusAccepted {
		t.Fatalf("All Mail sync: %d %v", status, err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for {
		obs, err := primary.MailSyncObservation("alpha-mail", "alpha", "All Mail")
		if err == nil && obs.State == "synced" && obs.ServerCount != nil && *obs.ServerCount == 1 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("All Mail observation %+v %v", obs, err)
		}
		time.Sleep(25 * time.Millisecond)
	}
	response, err = c.CallTool(ctx, req)
	if err != nil || response.IsError {
		t.Fatalf("MCP after overlapping sync: %v", err)
	}
	if err := json.Unmarshal([]byte(response.Content[0].(mcp.TextContent).Text), &result); err != nil || result.ResultCount != 3 {
		t.Fatalf("lost INBOX result after All Mail sync: %+v %v", result, err)
	}
	// Shut down providers. Ordinary read-only MCP calls still work from cache;
	// no provider connection is attempted by the tools.
	lab.Close()
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	offline, err := backend.NewMultiLocal(cfg, configPath, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { offline.Close() })
	if err := offline.SwitchAccount("beta-mail"); err != nil {
		t.Fatal(err)
	}
	offline.Load("INBOX")
	failureTimeout := time.After(10 * time.Second)
	for failed := false; !failed; {
		select {
		case event := <-offline.SyncEvents():
			failed = event.SourceID == "beta-mail" && event.Phase == models.SyncPhaseError
		case <-failureTimeout:
			t.Fatal("expected failed provider connection")
		}
	}
	req.Params.Arguments = map[string]any{"folder": "INBOX", "query": "Virtual fixture", "source_id": "beta-mail"}
	response, err = c.CallTool(ctx, req)
	if err != nil || response.IsError {
		t.Fatalf("offline cache search: %v", err)
	}
	if err := json.Unmarshal([]byte(response.Content[0].(mcp.TextContent).Text), &result); err != nil {
		t.Fatal(err)
	}
	if result.ResultCount != 1 || !strings.Contains(result.Results[0], "Virtual fixture beta") || result.Sources[0].Folders[0].Freshness != "offline" || result.Sources[0].Folders[0].LastSuccess == nil {
		t.Fatalf("offline cache search: %+v", result)
	}
}

func TestScopedMailMissingCacheDoesNotCreateDatabase(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{}
	cfg.Cache.DatabasePath = filepath.Join(dir, "profile.db")
	cfg.Sources = []config.SourceConfig{{ID: "first-mail", Kind: "mail", AccountID: "first"}, {ID: "second-mail", Kind: "mail", AccountID: "second"}}
	cfg.GrantSharing(false, false, true)
	primary, err := cache.New(cfg.Cache.DatabasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer primary.Close()
	if err := primary.StoreFolderList([]string{"Legacy unscoped folder"}); err != nil {
		t.Fatal(err)
	}
	s := newMCPServerWithProfile(primary, nil, cfg, nil, reviewLocalAction, filepath.Join(dir, "profile.yaml"))
	req := map[string]any{"source_id": "second-mail", "folder": "INBOX", "query": "missing"}
	response := callVirtualLabTool(t, s, 1, "search_emails", req)
	if !strings.Contains(response, "cache_unavailable") || !strings.Contains(response, "second-mail") {
		t.Fatalf("missing cache coverage: %s", response)
	}
	if _, err := os.Stat(backend.SourceCachePath(cfg.Cache.DatabasePath, "", "second-mail")); !os.IsNotExist(err) {
		t.Fatalf("discovery created cache: %v", err)
	}
	response = callVirtualLabTool(t, s, 2, "list_folders", map[string]any{"source_id": "first-mail"})
	if strings.Contains(response, "Legacy unscoped folder") {
		t.Fatalf("unscoped folder inventory incorrectly attributed: %s", response)
	}
	if result := callVirtualLabTool(t, s, 4, "delete_email", map[string]any{"source_id": "first-mail", "message_id": "synthetic"}); !strings.Contains(result, "MCP write access") {
		t.Fatalf("read consent granted write access: %s", result)
	}

	if err := primary.RecordMailSync("first-mail", "first", "INBOX", "offline", nil); err != nil {
		t.Fatal(err)
	}
	response = callVirtualLabTool(t, s, 3, "get_sync_status", map[string]any{"source_id": "first-mail"})
	if !strings.Contains(response, "offline") || !strings.Contains(response, "INBOX") {
		t.Fatalf("never-synced source offline state: %s", response)
	}

}

func TestSourceBodyIdentity(t *testing.T) {
	cfg := &config.Config{}
	cfg.Cache.DatabasePath = filepath.Join(t.TempDir(), "cache.db")
	cfg.Sources = []config.SourceConfig{{ID: "alpha-mail", AccountID: "alpha", Kind: "mail", Provider: "imap"}, {ID: "beta-mail", AccountID: "beta", Kind: "mail", Provider: "imap"}}
	cfg.GrantSharing(false, false, true)
	primary := newScopedMutationTestMCP(t)
	db, err := cache.New(backend.SourceCachePath(cfg.Cache.DatabasePath, "", "beta-mail"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	e := &models.EmailData{MessageID: "same", Folder: "INBOX", UID: 11, UIDValidity: 99, SourceID: "alpha-mail", AccountID: "alpha"}
	if err := primary.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	if err := primary.CacheBodyTextByRef(e.MessageRef(), "ALPHA"); err != nil {
		t.Fatal(err)
	}
	e.SourceID = "beta-mail"
	e.AccountID = "beta"
	e.LocalID = ""
	if err := db.CacheEmail(e); err != nil {
		t.Fatal(err)
	}
	ref := e.MessageRef()
	calls := 0
	d := testDaemon(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/status" {
			return
		}
		calls++
		q := r.URL.Query()
		if q.Get("source_id") != "beta-mail" || q.Get("local_id") != ref.LocalID || q.Get("uid") != "11" || q.Get("uid_validity") != "99" {
			t.Error("lost membership")
		}
		json.NewEncoder(w).Encode(models.EmailBody{MessageID: "same", TextPlain: "BETALIVE"})
	}))
	s := newMCPServerWithProfile(primary, nil, cfg, d, nil, "")
	args := map[string]any{"message_id": "same", "local_id": ref.LocalID}
	check := func(i int, want string) {
		result := callVirtualLabTool(t, s, i, "get_email_body", args)
		if strings.Contains(result, "ALPHA") || !strings.Contains(result, want) || (want == "" && strings.Contains(result, "BETA")) {
			t.Errorf("case %d: %s", i, result)
		}
	}
	check(1, "BETALIVE")
	if err := db.CacheBodyTextByRef(ref, "BETACACHED"); err != nil {
		t.Fatal(err)
	}
	check(2, "BETACACHED")
	args["uid_validity"] = 98
	check(3, "")
	delete(args, "uid_validity")
	cfg.Cache.DatabasePath = filepath.Join(t.TempDir(), "missing.db")
	check(4, "")
	if calls != 1 {
		t.Errorf("daemon calls %d", calls)
	}
}
