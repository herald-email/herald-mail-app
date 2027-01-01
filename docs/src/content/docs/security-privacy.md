---
title: Security & Privacy
description: Understand what Herald stores locally and when data leaves your machine.
---

Herald connects to your mail and calendar providers through the Gmail and Google Calendar APIs, IMAP, SMTP or CalDAV. Mail sync, reading, compose, search, cleanup and Calendar work with AI and MCP sharing off. When you use SSH or a daemon, the host running Herald can hold the profile and cached data.

These instructions apply to [v0.17.0-beta.1](/whats-new-in-v0-17/) and later builds that keep the same controls. Check `herald --version` on each host. The v0.10 and v0.13 betas have combined MCP access and lack both the Contacts switch and the storage and migration commands. Read the [privacy policy](https://herald-mail.app/privacy/) for the public notice that covers website forms and Google user data.

## Manage sharing

Press `S`, open **Settings → AI** and check the accounts and destinations shown before saving. The four choices start at **No**. Signing in to Google or choosing an AI provider does not grant these permissions. They cover the profile, including retained history. Use separate profiles and caches when only some accounts should be available.

| Settings prompt | What Allow permits |
| --- | --- |
| Allow AI data sharing? | AI features can send private context to the listed chat, embedding and agent services. Review each destination, including local servers that may forward requests to cloud models. |
| Allow background AI processing? | With AI sharing enabled, Herald can index, classify and enrich mail or contacts automatically. |
| Allow MCP clients to read all accounts? | Every attached MCP client can read data through the enabled tools and may send results to its own providers. |
| Also allow MCP actions? | With MCP reads enabled, clients can request actions such as sending mail or saving files. Stdio actions and remote mailbox mutations other than scoped draft edits require [local approval](/advanced/mcp/#authorize-a-client). |

To stop future requests, choose **No** for the permissions you want to revoke, check the four choices on the save screen and select **Save**. Review them again after changing accounts or destinations. Requests already sent cannot be recalled. Manage existing copies with each recipient.

Profiles with Gmail OAuth or Google Calendar data also require a current recipient review decision before AI or MCP access can proceed. This hold includes mixed profiles and retained data after account removal. Run `herald google-data-review -config <profile>` to inspect review status. Consent is a separate requirement. Local and hosted model configurations require documented evidence of their actual processing behavior; changing models, recipients or protected credentials requires an updated review.

Herald screens retrieved text for suspicious instruction and credential-request patterns before supported AI and MCP operations. Flagged text may be withheld from the AI/client. The original message remains available in the normal mail reader. Screening has limits and cannot independently approve actions.

Review [automation rules](/features/rules-automation/) separately in **Settings → Sync & Cleanup**. External rule webhooks and shell commands stay paused for profiles subject to Google review. On other profiles, rules can share message details even when AI and MCP are off.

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

The default SQLite cache under `~/.herald/cached/` includes mail, indexes, embeddings and related data. Herald encrypts that cache and its WAL/SHM files with SQLCipher, and encrypts Herald memory records with AES-256-GCM. Interactive hosts keep the data key in the OS credential store. Headless hosts derive it from the same `HERALD_TOKEN_STORE_KEY` used for credentials. Keep the cache path stable and unlock the credential store, or supply the original headless key, before starting the TUI, daemon, SSH or MCP server. A missing or wrong key fails closed. Logs, downloads, editor drafts, print files and Obsidian vault notes still rely on host storage controls. Use an encrypted volume for backups and exports too. If a protection check fails, stop Herald and verify or move the data before restarting. `HERALD_ALLOW_UNVERIFIED_STORAGE=1` accepts an unverified volume and does not turn off mailbox encryption. See [storage migration](https://github.com/herald-email/herald-mail-app/blob/main/engineering/STORAGE_PROTECTION.md).

Herald Memories are local immutable records under `~/.herald/memories` by default. They store compact claims, evidence pointers, bounded snippets, prompt version, confidence, freshness, and optional Obsidian target metadata.

## Local file access after upgrading

Use the real default profile directory and a regular configuration file. If a legacy daemon PID file blocks startup, follow the [daemon recovery steps](/advanced/daemon/#troubleshooting). If you use an external editor, save the draft as a regular file in its private temporary directory.

Compose requires [explicit attachment selection for local images](/features/attachments/#embed-a-local-image-in-markdown). [Memories](/features/memories/#vault-and-memory-file-boundaries) checks note locations during preview and again during sync.

## Local mail and contacts

Both IMAP and SMTP verify the server certificate before authenticating a Proton Mail Bridge connection. See [Bridge trust and upgrades](/custom-imap/#proton-mail-bridge-trust) for importing, checking and replacing a self-signed certificate.

On macOS, Herald can import system Contacts into the active mail cache when the OS grants access. A separate profile or cache does not isolate that address book. Set `HERALD_DISABLE_APPLE_CONTACTS=1` before launching Herald or an SSH session host to prevent future system imports. Existing cached contacts are unchanged. Demo mode always skips this import.

## Logs

Herald stores diagnostic logs on the host running the app. The TUI log viewer can also display entries. Review logs and terminal captures for private data before sharing them.

| Platform | Location |
| --- | --- |
| macOS | `~/Library/Logs/Herald` |
| Linux/BSD | `${XDG_STATE_HOME:-~/.local/state}/herald/logs` |
| Windows | `%LOCALAPPDATA%\Herald\Logs` |

Set `HERALD_LOG_DIR` to override the log directory.

## AI behavior

Interactive AI can send prompts, mail, calendar data, contacts, images, attachments, agent tool results and retained history. Embedding requests can include the source text. Ollama on the local host is the default destination when AI is enabled.

An API key or HTTPS connection alone does not establish a provider's retention or training policy. For Google data, leave sharing off until your deployment has verified each recipient and any downstream services.

Herald v0.16.1-beta.1 sends OpenAI-compatible Chat Completions requests without a `store` field, so provider defaults and project logging settings apply. Responses requests can follow the provider default, which for some services stores state unless `store` is false. Current development builds from `main` set `store` to false on Chat Completions and Responses requests. That setting does not disable abuse monitoring or other provider retention. Herald cannot guarantee zero retention.

Opening a preview does not submit inline images to a Vision model. Request local attachment inspection separately. In v0.16.1-beta.1, the bounded attachment reader supports password-based IMAP with verified TLS. Gmail OAuth and other providers can report inspection as unavailable.

Current development builds treat an `api.moonshot.ai` host as a Kimi destination even when the configured provider name is different. Standard Kimi or Moonshot terms can permit reuse and training unless a binding restriction is recorded. The use of information received from Google Workspace APIs adheres to the [Google API Services User Data Policy](https://developers.google.com/terms/api-services-user-data-policy) and the [Google Workspace user data and developer policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy), including Limited Use. Herald does not use Google user data to create, train or improve a general-purpose machine-learning or AI model. Optional providers remain separate recipients whose own terms still apply.

Semantic search stores embeddings in the local SQLite cache. Embeddings are tied to the configured embedding model so Herald can invalidate stale vectors when the model changes.

Research Mode is explicit. By default, external research queries use public identifiers such as person name, company, domain, role, or URL, and do not include private email bodies, private note text, attachments, or full thread summaries.

Herald Memories source expansion is opt-in. Calendar memories use cached events, Obsidian note ingestion is bounded to configured destination folders in the vault, and saved research-note ingestion requires explicit URLs in local Markdown notes.

## MCP behavior

Stdio does not identify individual MCP clients. A trusted `mcp_approval_command` reviews the tool, accounts and arguments for each stdio action, including drafts. Those arguments can contain private data. The optional [remote HTTPS transport](/advanced/mcp/#remote-access-over-https-and-oauth-21) additionally identifies approved client and subject pairs using OAuth token introspection and a private local scope policy. An explicit `mail:draft` grant authorizes creating and editing unsent drafts without a separate per-action prompt. Sending and other allowed mailbox mutations still require the independent action grant and local approval. Remote AI helpers require AI sharing; Google review requirements apply to remote access as well. Revoking the profile's MCP read grant blocks all subsequent private-data calls. See [MCP permissions](/advanced/mcp/).

The daemon uses an authenticated private Unix socket by default. Keep its bearer file private. SSH serves sessions under the server user's account. Authorize only users who should have that access.

The current UI-first Herald Memories release does not expose a memory API through MCP or the daemon.

## Deletion and archive

Deleting or archiving a message can change the provider's mailbox. [Disconnecting an account](/advanced/account-disconnect/) removes its link to this profile and starts local cleanup while leaving provider mail and events intact. Check for cleanup warnings and pending Google revocation. To retire an entire profile, follow the [uninstall guide](/uninstall/) before removing the configuration file.
