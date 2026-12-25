---
title: MCP Server
description: Connect Herald's cached mail, AI, contacts, drafts, rules, and daemon-backed write tools to MCP clients.
---

Herald exposes its MCP server through the primary `herald mcp` subcommand. It speaks JSON-RPC over stdio, reads the configured SQLite cache, and uses the daemon for tools that must mutate mail or talk to IMAP/SMTP live. The legacy `herald-mcp-server` binary remains available only as a compatibility wrapper for older MCP configs.

## Authorize a client

[Herald v0.14.0-beta.1](/whats-new-in-v0-14/) separates read access from actions. The v0.10 and v0.13 betas have one combined MCP permission. Leave it disabled if a client needs read-only access and upgrade before granting that access.

Choose **Settings → AI** and review the complete set of accounts. Read permission lets attached clients see cached data and history. Stdio does not identify individual client applications. Run separate profiles with separate caches when only one account should be visible.

To keep read access but stop actions, allow reads and choose **No** for actions. To stop all MCP access, choose **No** for both. Review the [sharing choices](/security-privacy/#manage-sharing) and save. Remove copies already forwarded to a client or its providers through their own controls.

For actions, first install a trusted local approval program. Set `mcp_approval_command` in your profile to its absolute executable path, restart Herald, then grant MCP read and action access. Changing the path invalidates the action grant. Leave actions disabled if no trusted reviewer is available.

Herald passes a JSON object with `accounts`, `tool` and `arguments` on standard input. These may contain private content. The reviewer should display the operation and targets safely, obtain a fresh local decision, avoid logging and exit zero only on approval. Denial, missing executables, cancellation, timeouts after 90 seconds and revoked consent block dispatch. Only a minimal PATH is supplied. Keep the helper and its directory private. A client-provided approval flag has no effect.

[Example local reviewer](https://github.com/herald-email/herald-mail-app/blob/main/tools/security/review-mcp.py) uses a controlling terminal. Detached clients need a local reviewer with an independent trusted user interface. Never use an unconditional success command.

## Install or Build

After installing Herald and completing account setup, review access in an interactive terminal. You can run `herald settings mcp` or press **Shift+S → MCP access** in Herald. Only allow clients you trust with data from all configured accounts, then confirm the change.

```sh
go install github.com/herald-email/herald-mail-app/cmd/herald@v0.14.0-beta.1
herald settings mcp -config ~/.herald/conf.yaml
herald mcp -config ~/.herald/conf.yaml
```

From a local checkout, build the same primary CLI and substitute `./bin/herald`
for `herald` in the examples:

```sh
go build -o bin/herald ./cmd/herald
./bin/herald settings mcp -config ~/.herald/conf.yaml
./bin/herald mcp -config ~/.herald/conf.yaml
```

The server reads JSON-RPC from standard input and never prompts for consent. To check access and list tools in a single command, run the following smoke test.

```sh
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | herald mcp -config ~/.herald/conf.yaml
```

If the cache is empty, open the TUI first and let Herald sync at least one folder.

<!-- HERALD_SCREENSHOT id="mcp-tools-list-terminal" page="mcp" alt="MCP tools list smoke test output" state="local shell, cache initialized" desc="Shows a tools/list JSON-RPC smoke test proving the Herald MCP server is discoverable." capture="terminal; go build -o bin/herald ./cmd/herald; echo tools/list JSON into ./bin/herald mcp" -->

![MCP tools list smoke test output](/screenshots/mcp-tools-list-terminal.png)

## Readiness Checklist

MCP has a few capability levels because some tools read the SQLite cache while others need live IMAP, SMTP, attachments, or AI. Use the same `-config` path for the TUI, daemon, and MCP server so they share the same cache and daemon settings.

| Capability | Requirement |
| --- | --- |
| Cache-only read tools such as recent mail, unread mail, keyword search, sender stats, contacts, rules, dry-run cleanup previews, and stored classifications | Run the TUI or daemon long enough to sync the SQLite cache. |
| Body lookup, email summaries, action-item extraction, and draft-reply generation | Cache the message body first, usually by opening the email in the TUI. MCP listing outputs include `message_id=...` for these follow-up tools. |
| Semantic search, summarization, classification, action items, and AI draft replies | Configure an AI provider and grant AI sharing separately in [Settings](/features/settings/). Ollama can also provide embeddings for semantic search. |
| Sync, drafts, attachments, send/reply/forward, folder mutation, cleanup execution, unsubscribe, and mail mutation tools | Start `herald serve -config ~/.herald/conf.yaml` before or during the MCP client session. The MCP server re-checks the daemon when a daemon-backed tool runs. |

Recommended live setup:

```sh
herald serve -config ~/.herald/conf.yaml
herald status
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | herald mcp -config ~/.herald/conf.yaml
```

## Client Examples

Claude Code:

```sh
claude mcp add herald -- herald mcp -config ~/.herald/conf.yaml
```

Cursor `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "herald": {
      "command": "herald",
      "args": ["mcp", "-config", "~/.herald/conf.yaml"]
    }
  }
}
```

Codex users can configure an explicit local profile and limit the session to read-only discovery and search. See the [Codex setup and scoped search example](/mcp-setup/#codex).

## Account and cache coverage

`get_server_info`, `list_folders`, `get_sync_status`, `search_emails`, and `search_by_sender` accept optional `source_id` and `account_id` selectors. Discovery returns configured mail source identities and known folders with cache freshness evidence. With no source/account selector, a folder search covers that name across all configured mail sources, including repeated folder names. Both selectors together intersect the scope. No selector grants new access.

Results include the cache scope and observations even for zero matches. Freshness refers to recorded sync attempts, and a missing or stale cache cannot establish that a message is absent from the provider. These five tools never initiate a live sync. Other mail tools retain their existing behavior and consent requirements.

## Tool Categories

| Category | Tools |
| --- | --- |
| Read/search | `list_recent_emails`, `search_emails`, `get_sender_stats`, `get_email_classifications`, `get_email_body`, `list_unread_emails`, `search_by_date`, `search_by_sender`, `semantic_search_emails` |
| AI/classification | `classify_email`, `classify_folder`, `summarise_email`, `summarise_thread`, `extract_action_items`, `draft_reply`, `list_classification_prompts`, `classify_email_custom`, `get_custom_category` |
| Rules and cleanup | `list_rules`, `add_rule`, `run_rules`, `list_cleanup_rules`, `create_cleanup_rule`, `dry_run_cleanup_rules`, `run_cleanup_rules` |
| Contacts | `list_contacts`, `search_contacts`, `semantic_search_contacts`, `get_contact` |
| Folder/sync | `list_folders`, `get_server_info`, `sync_folder`, `sync_all_folders`, `get_sync_status`, `create_folder`, `rename_folder`, `delete_folder` |
| Message mutation | `mark_read`, `mark_unread`, `delete_email`, `archive_email`, `move_email`, `delete_thread`, `archive_thread`, `bulk_delete`, `archive_sender`, `bulk_move`, `unsubscribe_sender`, `soft_unsubscribe_sender` |
| Compose/drafts | `send_email`, `save_draft`, `list_drafts`, `send_draft`, `reply_to_email`, `forward_email` |
| Attachments | `list_attachments`, `get_attachment` |

Read-only cache tools can work without the daemon after the TUI has populated the cache. `dry_run_cleanup_rules` is read-only: it previews selected or enabled cleanup-rule matches without mutating mail or updating rule metadata. Write, sync, send, draft, attachment, unsubscribe, folder mutation, live cleanup execution, and many live classification tools require the daemon.

## Daemon Interaction

At startup, the MCP server probes the authenticated Unix socket or the explicitly configured HTTPS endpoint. Start the daemon with the same profile for live tools.

Start the daemon when you want MCP tools to mutate mail:

```sh
herald serve -config ~/.herald/conf.yaml
```

## Data And Privacy

The MCP server exposes cached email data to the MCP client you configure. The client may include returned mail data in its own model requests. Daemon-backed tools can mutate IMAP mail, send SMTP messages, save drafts, retrieve attachments, run cleanup rules, and trigger unsubscribe actions.

## Troubleshooting

If Herald requests consent, run `herald settings mcp -config PATH` with the exact file your client uses, review the scope and save your decision. Changing accounts can invalidate a previous grant. Use the same command and choose **No** to revoke future access. AI and background permissions are independent of this command.

If `tools/list` still fails, confirm the binary path and `-config` path. If read tools return no rows, run the TUI and sync a folder. If write tools fail, start `herald serve` and check `herald status`.

If `herald serve` prints `panic: parsing "POST /v1/folders/{name...}/rename": ... wildcard not at end`, upgrade Herald. That older binary cannot start the daemon, so daemon-backed MCP tools such as sync, drafts, attachments, sending, and folder/mail mutation will remain unavailable.

## Related Pages

- [Daemon Commands](/advanced/daemon/)
- [Rules and Automation](/features/rules-automation/)
- [Privacy and Security](/security-privacy/)
- [Config Reference](/reference/config/)
