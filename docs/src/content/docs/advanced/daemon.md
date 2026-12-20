---
title: Daemon Commands
description: Run, inspect, stop, and sync through Herald's local HTTP daemon.
---

The Herald daemon is a local HTTP server that owns a backend connection, cache access, SSE events, and write endpoints used by MCP and optional SSH remote mode. It is available through subcommands on the main Herald binary.

## Commands

Use the same configuration file for each command.

```sh
./bin/herald serve -config ~/.herald/conf.yaml
./bin/herald status
./bin/herald stop
./bin/herald sync
./bin/herald sync Archive
```

| Command | Result |
| --- | --- |
| `serve` | Starts the daemon in the foreground, writes pidfile, initializes backend, and listens on the configured socket or HTTPS endpoint. |
| `status` | Requests `/v1/status` from the authenticated endpoint and writes the result to standard output. |
| `stop` | Sends SIGTERM to the pidfile process and waits for pidfile removal. |
| `sync` | Calls `/v1/sync` for `INBOX` by default or a folder argument when provided. |

Scripts should check the exit code of `herald status` before using its output. The command exits with a nonzero status if it cannot reach the daemon, receives an unsuccessful response or cannot finish reading or writing the response. Discard any partial output on failure.

<!-- HERALD_SCREENSHOT id="daemon-status-output" page="daemon" alt="Herald daemon status output" state="local shell, daemon running" desc="Shows status command output with pid, uptime, version, or HTTP reachability details." capture="terminal; ./bin/herald serve in one terminal; ./bin/herald status in another" deferred="true" reason="requires live daemon process" -->

## HTTP Surface

The daemon exposes local endpoints for:

- Status, sync, SSE events, and folders.
- Email list, body, read/unread, star/unstar, delete, archive, move, classify, reply, forward, attachments, and unsubscribe.
- Threads, bulk delete/move, sender archive/delete/soft-unsubscribe.
- Stats, search, semantic search, classifications, rules, prompts, cleanup rules, dry-run previews, and drafts.

Dry-run planning is available through `POST /v1/rules/dry-run` for automation rules and `POST /v1/cleanup-rules/dry-run` for cleanup rules. These endpoints return matched messages and planned actions without mutating IMAP mail or updating rule metadata; live cleanup execution still goes through `POST /v1/cleanup-rules/run`.

The default endpoint is a private Unix socket with a bearer token. Stop old daemons, upgrade clients together and use the same profile. TCP requires `daemon.tcp: true`, a literal bind IP, a private token file, a matching TLS key and a certificate valid for that IP. See [daemon migration](https://github.com/herald-email/herald-mail-app/blob/main/engineering/DAEMON_AUTH.md).

## TUI and MCP Behavior

The local TUI tries to connect to a running daemon first and falls back to direct local backend if the daemon is unavailable. The MCP server probes the daemon and uses it for live or mutating tools.

## Data And Privacy

Treat the socket and its adjacent bearer file as full mailbox access. Keep them private. A local client with those credentials can change mail and calendars. Use separate OS users and profiles to isolate clients.

## Troubleshooting

An unreadable or unsafe PID file can block migration. Verify that the old daemon is stopped using your service manager before repairing a stale record. If you cannot confirm that it is stopped, leave the file in place.

The configured `daemon.pid_file` and bearer token must be regular files owned by the daemon user, with no group or public permissions or additional links. After confirming the daemon is stopped, remove only the stale PID record and restart Herald to create a new one. Keep the token private and use the same token for authorized clients.

If `sync` fails, compare the profile path, file ownership and permissions used by each process.

If MCP write tools fail, start the daemon before starting the MCP client.

If `serve` crashes with `panic: parsing "POST /v1/folders/{name...}/rename": ... wildcard not at end`, upgrade Herald. That panic came from an older invalid Go `ServeMux` route pattern and prevents every daemon-backed surface from starting.

## Related Pages

- [MCP Server](/advanced/mcp/)
- [SSH Mode](/advanced/ssh-mode/)
- [Sync and Status](/features/sync-status/)
- [Config Reference](/reference/config/)
