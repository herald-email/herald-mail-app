---
title: MCP Setup
description: Expose Herald email tools to local stdio clients and authenticated remote HTTP clients.
---

Herald exposes MCP through the primary `herald mcp` subcommand. It reads the configured SQLite cache and exposes email tools over stdio by default, with optional authenticated HTTP for remote assistants. The legacy `herald-mcp-server` binary remains available only as a compatibility wrapper for older configs.

## Install or Build

```sh
go install github.com/herald-email/herald-mail-app/cmd/herald@v0.14.0-beta.1
```

From a local checkout, you can also build the same primary CLI:

```sh
go build -o bin/herald ./cmd/herald
```

Use `./bin/herald` instead of `herald` in the examples below when you are
testing the checkout binary directly.

## Review MCP access

For an existing config, run the following command in your terminal before connecting a client. You can also open Herald and press **Shift+S → MCP access**.

```sh
herald settings mcp -config ~/.herald/conf.yaml
```

Review what attached clients can access across all configured accounts. They can read cached data, request changes and forward results to their own providers. Choose **Yes** only for trusted clients, **No** to revoke access, or **Keep** to leave the current decision unchanged. Confirm your changes before saving. This leaves AI and background permissions unchanged.

Start the server with the same config. `herald mcp` uses standard input for JSON-RPC and never prompts for permission.

```sh
herald mcp -config ~/.herald/conf.yaml
```

## Quick smoke test

Check that the server can list tools with the config you just reviewed.

```sh
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | herald mcp -config ~/.herald/conf.yaml
```

If the cache is empty, open the TUI first and let Herald sync at least one folder.

## Readiness checklist

Use the same `-config` path for the TUI, daemon, and MCP server. Cache-only tools can run after Herald has synced mail; live IMAP/SMTP tools need the daemon.

| Capability | Requirement |
| --- | --- |
| Recent/unread mail, keyword search, sender stats, contacts, rules, dry-run cleanup previews, and stored classifications | Run the TUI or daemon long enough to populate the SQLite cache. |
| Body lookup, summaries, action items, and draft replies | Open the email in the TUI first so body text is cached. Listing outputs include `message_id=...` for follow-up calls. |
| Semantic search, summaries, classification, and action-item extraction | Configure an AI provider and grant AI sharing separately in [Settings](/features/settings/). |
| Sync, drafts, attachments, sending, folder changes, and mail mutations | Start `herald serve -config ~/.herald/conf.yaml`; `herald status` should report a running daemon. |

## Claude Code

```sh
claude mcp add herald -- herald mcp -config ~/.herald/conf.yaml
```

## Cursor

Add to `.cursor/mcp.json`:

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

## Windsurf

Add to `~/.codeium/windsurf/mcp_config.json`:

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

## Codex

Start a session with an explicit profile path and only the five cache-discovery and search tools enabled in this Codex client. In Herald, open **Settings → AI**, grant MCP read access for this profile, leave MCP actions disabled, and save.

```sh
codex \
  -c 'mcp_servers.herald.command="herald"' \
  -c 'mcp_servers.herald.args=["mcp","-config","/absolute/path/profile.yaml"]' \
  -c 'mcp_servers.herald.enabled_tools=["get_server_info","get_sync_status","list_folders","search_emails","search_by_sender"]'
```

The client-side allowlist limits tools available in that session. The Herald read grant still covers the profile, and revocation applies to an already-running server.

### Account-specific search

Call `get_server_info` or `list_folders` to discover stable `source_id` and `account_id` values. Then, for example, invoke `search_emails` with:

```json
{"source_id":"work-mail","folder":"INBOX","query":"expense report"}
```

`search_by_sender`, `search_emails`, `list_folders`, `get_server_info`, and `get_sync_status` accept both selectors. If supplied together, both must match. An omitted selector includes every matching configured mail source. An unqualified folder name such as `INBOX` covers that folder across the selected sources. `search_by_sender` also supports omitting the folder to search all cached folders.

These tools return cache-only results, including the source/account scope, last-known folder inventory and attempted folders, cached row counts, last successful folder sync, and historical freshness. `recent`/`stale` use a 15-minute threshold. `offline` means the last recorded connection attempt failed; `unknown` means there is insufficient evidence; `partial` identifies incomplete coverage. An equal cached and server count from the last sync is historical evidence only. Unopened folders, bounded Gmail syncs, old caches without scoped observations, or unavailable sources may be incomplete. A zero result applies only to the cache searched. Discovery and searches never trigger a provider sync. The multi-account TUI's source-specific cache and the daemon's primary cache may both be listed for the same source.

## Available tool categories

Herald includes tools for recent mail, unread mail, sender search, date search, semantic search, body lookup, classification, summaries, contacts, draft replies, rule inspection, and `dry_run_cleanup_rules` previews. AI-powered tools require an AI backend, body-based tools require cached body text, and live mail mutation still requires the daemon.

If `herald serve` crashes with `wildcard not at end`, upgrade Herald. Older binaries had an invalid daemon route pattern and cannot unlock daemon-backed MCP tools.

## Development test lanes

Demo MCP mode is deterministic and good for smoke tests, but it does not exercise real IMAP or SMTP. For realistic automated MCP tests, use `internal/testmail` to start virtual IMAP/SMTP accounts and seed sanitized fixtures from `internal/testmail/testdata/corpus`. This is the preferred fallback before private live mail when testing calendar invites, malformed MIME, inline CID images, drafts, replies, sends, or daemon-backed mutations.

Keep the boundaries explicit in reports:

- `demo`: synthetic, presentation-friendly, no IMAP/SMTP
- `virtual lab`: local IMAP/SMTP with sanitized realistic fixtures
- `live config`: provider-specific behavior with a real account
- `daemon`: required for live mutation tools such as send, draft, attachment, sync, and folder changes

## Remote assistants

For an assistant on another machine or a hosted assistant, see the [remote MCP guide](/advanced/mcp/#remote-access-over-https-and-oauth-21) for OAuth client registration, scoped access and Cloudflare Tunnel configuration.
