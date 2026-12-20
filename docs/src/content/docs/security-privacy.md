---
title: Security & Privacy
description: Understand what Herald stores locally and when data leaves your machine.
---

Herald is designed around local-first email access. The TUI connects to your configured IMAP and SMTP servers, caches metadata and selected body text in SQLite, and does not require AI for the core app.

AI is optional. Mail sync, reading, compose, search, cleanup, Calendar, and settings work without Ollama or cloud model keys. When AI is enabled, Ollama is the local default; external providers are opt-in.

## Local files

Default config:

```sh
~/.herald/conf.yaml
```

On first launch, Herald saves a protected [migration and rollback record](/reference/config/#upgrade-and-recover-a-profile) in `<config>.migration/`. Its encrypted profile copy and private SQLite snapshot can retain older account data. Keep the directory on protected storage and include it in backup retention and disposal decisions.

Herald moves Google tokens, service passwords and AI keys from older profiles to the OS credential store on first successful load. A headless host can use the same stable, secret-manager supplied `HERALD_TOKEN_STORE_KEY` in each process. Use a random base64-encoded 32-byte key and protect it separately from the encrypted `.tokens` directory. Keep `password.command` free of literal secrets. An unavailable store stops migration and leaves the old file in place. Protect any older copies.

The YAML file still contains account names, endpoints, paths, commands and credential references. Keep it private.

```sh
chmod 600 ~/.herald/conf.yaml
```

Run `herald storage-check` or `herald storage-check -config /path/to/conf.yaml` on the machine hosting the profile. The read-only check reports storage categories without printing paths. An unknown or unsupported volume requires verification even if you previously allowed unverified storage. Check backups, exports and other devices separately.

The default SQLite cache under `~/.herald/cached/` includes mail, indexes, embeddings and related data. Herald relies on encrypted host storage for these files, WAL and SHM, memories, logs and temporary artifacts. They are readable by authorized users while the volume is unlocked. Use an encrypted volume for backups and exports too. If a protection check fails, stop Herald and verify or move the data before restarting. `HERALD_ALLOW_UNVERIFIED_STORAGE=1` explicitly accepts unverified storage and provides no encryption. See [storage migration](https://github.com/herald-email/herald-mail-app/blob/main/engineering/STORAGE_PROTECTION.md).

Herald Memories are local immutable records under `~/.herald/memories` by default. They store compact claims, evidence pointers, bounded snippets, prompt version, confidence, freshness, and optional Obsidian target metadata.

## Local file access after upgrading

Use the real default profile directory and a regular configuration file. If a legacy daemon PID file blocks startup, follow the [daemon recovery steps](/advanced/daemon/#troubleshooting). If you use an external editor, save the draft as a regular file in its private temporary directory.

Compose requires [explicit attachment selection for local images](/features/attachments/#embed-a-local-image-in-markdown). [Memories](/features/memories/#vault-and-memory-file-boundaries) checks note locations during preview and again during sync.

## Local mail and contacts

Both IMAP and SMTP verify the server certificate before authenticating a Proton Mail Bridge connection. See [Bridge trust and upgrades](/custom-imap/#proton-mail-bridge-trust) for importing, checking and replacing a self-signed certificate.

On macOS, Herald can import system Contacts into the active mail cache when the OS grants access. A separate profile or cache does not isolate that address book. Set `HERALD_DISABLE_APPLE_CONTACTS=1` before launching Herald or an SSH session host to prevent future system imports. Existing cached contacts are unchanged. Demo mode always skips this import.

## Logs

Herald writes logs to files only, never to the terminal. Default locations:

| Platform | Location |
| --- | --- |
| macOS | `~/Library/Logs/Herald` |
| Linux/BSD | `${XDG_STATE_HOME:-~/.local/state}/herald/logs` |
| Windows | `%LOCALAPPDATA%\Herald\Logs` |

Set `HERALD_LOG_DIR` to override the log directory.

## AI behavior

Open Settings → AI and review each account and destination after upgrading. Interactive AI can send prompts, mail, calendar, contacts, images, attachments and retained history to the configured chat, embedding and agent services. A local Ollama service is the default destination. A custom URL can point off the device.

Background processing needs additional permission and can classify, index and enrich mail or contacts without an interactive request. Choose No and save to revoke future calls. Data already dispatched remains subject to the recipient's policies. Changes to the account set or destination require renewed consent.

An API key or HTTPS connection alone does not establish a provider's retention or training policy. For Google data, keep remote AI disabled until your deployment has documented provider eligibility.

Semantic search stores embeddings in the local SQLite cache. Embeddings are tied to the configured embedding model so Herald can invalidate stale vectors when the model changes.

Research Mode is explicit. By default, external research queries use public identifiers such as person name, company, domain, role, or URL, and do not include private email bodies, private note text, attachments, or full thread summaries.

Herald Memories source expansion is opt-in. Calendar memories use cached events, Obsidian note ingestion is bounded to configured destination folders in the vault, and saved research-note ingestion requires explicit URLs in local Markdown notes.

## MCP behavior

MCP read permission applies to every client attached over stdio. Clients can read the whole profile and may forward data to their providers. Use separate profiles and caches to isolate accounts. Actions require an additional grant and a trusted `mcp_approval_command` for each request. See [MCP permissions](/advanced/mcp/).

The daemon uses an authenticated private Unix socket by default. Keep its bearer file private. SSH serves sessions under the server user's account. Authorize only users who should have that access.

The current UI-first Herald Memories release does not expose a memory API through MCP or the daemon.

## Deletion and archive

Message deletion and archive use provider-specific operations. Disconnecting an account in Settings is a separate action. Follow [account disconnect](/advanced/account-disconnect/) to remove local copies, check Google revocation retries and understand which shared data and exports can remain. Review old backups, exported notes, downloads and copies held by other providers separately.
