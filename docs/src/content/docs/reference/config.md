---
title: Config Reference
description: Reference for Herald YAML config fields, defaults, provider presets, and file locations.
---

Herald reads YAML config from `~/.herald/conf.yaml` by default or from the path passed with `-config`. The first-run wizard and settings overlay write the same config shape, but account setup writes or applies account fields only after the selected mail and calendar provider validation passes.

## Upgrade and recover a profile

The commands in this section remain available in [v0.17.0-beta.1](/whats-new-in-v0-17/). Check the installed version with `herald --version` before you begin.

Stop older Herald clients, including the daemon, and keep a separate encrypted backup before upgrading. The first TUI, daemon, SSH or MCP launch migrates the selected profile automatically before connecting to mail. Demo, help, version and daemon management commands do not trigger migration.

| Command | Result |
| --- | --- |
| `herald storage-check` | Checks storage destinations without opening the cache, requesting secrets from a credential store or migrating the profile. Returns 1 for unverified storage even when the startup override is enabled. For an unconfigured Obsidian vault, set a protected vault path or disable Obsidian sync. |
| `herald migrate --check` | Checks the readable profile, existing credential references, storage, configured cache header and any recovery record. Does not create lock files, open SQLite or contact a provider. |
| `herald migrate --dry-run` | Shows the planned actions without writing anything or printing account or credential values. |
| `herald migrate` | Creates a protected recovery record, upgrades and verifies the profile and any existing mail cache, or resumes after interruption. Repeating a completed upgrade leaves the backup intact. |
| `herald migrate --rollback` | Restores the previous YAML and the original cache snapshot if safe. Stops when a client still holds the profile or later changes would be lost. |

Add `-config /path/to/profile.yaml` to any command to select a different profile. Run each command as the same user, from the same working directory for relative cache paths. Stop every older client first because older binaries do not participate in the new locking protocol. Separate profiles need separate caches.

Read-only checks cannot establish that a new secret can be written, that there is enough space to stage a full cache copy or that the entire database passes integrity checks. Allow room for the original, a backup and a temporary working copy. Check the OS keychain is unlocked or supply the same secret-manager key in `HERALD_TOKEN_STORE_KEY` for each headless process. Leave disk encryption and key provisioning to the host administrator.

The private `<config>.migration/` directory contains an authenticated, encrypted profile recovery record in `state.json` and an owner-only SQLite snapshot when a cache already existed. After the first encrypted open, that snapshot is a SQLCipher copy of the live cache and still needs the same mailbox data key. Keep recovery files, the profile at its original absolute path, any `.tokens` directory and the original credential store available. Recovery files may retain disconnected account data. Account removal and ordinary cache cleanup do not erase backups.

**Rollback can restore older plaintext passwords or tokens.** Keep the restored file private. Rollback checks the profile, resolved credentials and the upgraded cache before replacing them. It refuses to discard newer mail, changed permissions or a cache now using a newly generated path. In that case preserve the current profile and recover from a separate backup. A rollback does not reverse remote mail operations or restore revoked provider access.

If power is lost during rollback, rerun the rollback command. The next launch also finishes an interrupted restore and stops. Run the previous binary with the restored profile or explicitly use `herald migrate` to upgrade again. Review AI and MCP permissions in Settings. The upgrade never grants access or turns on a TCP listener from legacy bind or port settings.

## Core Example

```yaml
credentials:
  username: "your_email@example.com"
  password: "your-password-or-app-password"
server:
  host: "imap.example.com"
  port: 993
smtp:
  host: "smtp.example.com"
  port: 587
compose:
  signature:
    text: "Best,\nYour Name"
keyboard:
  profile: default
  custom_keymap: ""
theme:
  name: inherited
  image_style: auto
  symbols: true
  wide_emoji: false
  overrides:
    chrome.tab_active:
      fg: "#ffffff"
      bg: "#1a73e8"
      bold: true
ollama:
  host: "http://localhost:11434"
  model: "gemma3:4b"
  embedding_model: "nomic-embed-text-v2-moe"
semantic:
  enabled: false
ai:
  provider: ollama
  agent:
    provider: ollama
    model: "gemma3:4b"
memories:
  enabled: true
  directory: "~/.herald/memories"
  sources:
    folders: ["INBOX", "Sent"]
    contacts: true
    calendar: false
    calendar_lookback_days: 30
    calendar_lookahead_days: 90
    obsidian: false
    max_obsidian_notes: 100
    research_notes: false
    max_research_notes: 50
  obsidian:
    vault_path: ""
    frontmatter_mode: minimal
    yaml_headers: true
    link_mode: wiki
    tag_mode: conservative
```

## External mailbox passwords

Use a password manager or secret store without writing the mailbox password into YAML. The same configuration works in legacy `credentials` and in each mail source's `sources[].credentials`.

```yaml
credentials:
  username: "user@example.com"
  password:
    command: ["pass", "show", "mail/example"]
```

The array runs the executable directly, preserving each argument exactly; it does not expand shell variables, `~`, pipes, or wildcards. A shell string supports pipelines and expansion:

```yaml
credentials:
  username: "user@example.com"
  password:
    command: "pass show mail/example | head -n 1"
```

- [x] Shell strings run with `sh -c` on Unix and `cmd.exe /C` on Windows. Configure only commands you trust; they run with Herald's user permissions and inherited environment.
- [x] The helper must exit successfully and print one nonempty password line to stdout. Trailing CR/LF is removed, while spaces and tabs are preserved. If a password manager prints metadata, select only the password line as in the shell example.
- [x] Commands run only when authenticating a new IMAP or SMTP connection, including an explicit account connection check. Reconnecting resolves the password again; an existing authenticated connection does not. OAuth authentication does not run password commands.
- [x] Loading, validating, saving, editing Settings, demo mode, and cache-only operations do not execute commands. Resolved passwords are never cached in config or saved to disk.
- [x] Execution is limited to 30 seconds (or an earlier caller deadline) and 64 KiB of stdout. Empty, multiline, NUL-containing, oversized, failed, and timed-out results are rejected. Standard input is closed and stderr is discarded; use a password manager's own unlock agent if needed.
- [x] Errors omit command text, arguments, stdout, and stderr. On Unix, cancellation kills the helper's process group; on other platforms it terminates the direct helper process.
- [x] Existing `password: "literal"` configs still work. Settings preserves an existing command when the password field is left blank; entering a new literal password replaces it. Edit YAML to add or change a command.

## Fields

| YAML path | Purpose |
| --- | --- |
| `vendor` | Optional provider shortcut: `gmail`, `protonmail`, `fastmail`, `outlook`, or `icloud`. |
| `bridge_certificate` | Optional absolute path to a trusted public PEM certificate. Overrides the imported default only for local `protonmail` accounts. See [Bridge trust and upgrades](/custom-imap/#proton-mail-bridge-trust). |
| `sources[]` | Optional source-based account list for multi-account mail and calendar. First-run Google OAuth writes explicit mail/calendar sources; the legacy single-account IMAP shape remains supported. |
| `sources[].kind` | Source capability: `mail` or `calendar`. |
| `sources[].provider` | Provider adapter such as `imap`, `gmail`, `google_calendar`, or `caldav`. `provider: gmail` uses the Gmail API mail source; `provider: gmail_api` remains a compatibility alias. |
| `sources[].account_id` | Stable account grouping key used to keep mail and calendar sources together without exposing provider IDs in the TUI. |
| `cache.database_path` | SQLite cache file path. Generated as an absolute `<home>/.herald/cached/<config-name>.db` path when missing. |
| `compose.signature.text` | Optional default signature inserted into new Compose messages, replies, forwards, and quick replies. |
| `keyboard.profile` | Keyboard profile: `default`, `vim`, `emacs`, or `custom`. Default `default`. |
| `keyboard.custom_keymap` | Optional path to a YAML custom keymap file when `keyboard.profile` is `custom`. |
| `theme.name` | Theme name: `inherited`, `herald-dark`, `herald-light`, another built-in theme such as `jade-signal`, or a local theme installed in `~/.herald/themes`. Default `inherited`. |
| `theme.image_style` | `auto` (default, follows CRT themes), `original`, `amber-crt`, `burnt-amber-crt`, `vault-green-crt`, `dark-olive-crt`, `gloom-crt` (darkened original colors), `old-color-tv`, `worn-vhs`, or `haunted-broadcast`. Independent of image protocol; local static inline effects only. |
| `theme.overrides` | Optional semantic role overrides keyed by role ID, e.g. `chrome.tab_active`. Colors accept `inherit`, `ansi:N`, `xterm:N`, or quoted `#RRGGBB`. |
| `credentials.username` | IMAP/SMTP username or provider/bridge username. |
| `credentials.password` | Literal password, app password, bridge password, or a mapping containing `command`. |
| `credentials.password.command` | Shell string or argument array that prints the mailbox password at IMAP/SMTP authentication time. Also supported under `sources[].credentials`. |
| `server.host` | IMAP host. Required for non-demo mode. |
| `server.port` | IMAP port. Required for non-demo mode. |
| `smtp.host` | SMTP host for Compose send. |
| `smtp.port` | SMTP port for Compose send. |
| `ollama.host` | Ollama base URL. |
| `ollama.model` | Local chat/classification model. Default `gemma3:4b`. Setup and changed AI settings verify that the model is installed locally before saving. |
| `ollama.embedding_model` | Local embedding model. Default `nomic-embed-text-v2-moe`. Setup and changed AI settings verify that the model is installed locally before saving. |
| `sync.interval` | Fallback poll seconds. Default `60`. |
| `sync.poll_interval_minutes` | Minute value stored by Settings. Entering zero resets `sync.interval` to 60 seconds. |
| `sync.idle` | Enables IMAP IDLE when supported. |
| `sync.idle_enabled` | Saved preference updated with `sync.idle` when you edit IMAP IDLE in Settings. |
| `sync.background` | Enables background sync of other folders. |
| `sync.notify` | Enables status notification behavior. |
| `notifications.enabled` | Enables desktop notification delivery. Default `true`. |
| `notifications.new_mail` | Notify when new mail arrives. Default `true`. |
| `notifications.sync_failures` | Notify when active-folder sync fails. Default `true`. |
| `notifications.deletion_completion` | Notify when delete/archive batches finish. Default `false`. |
| `notifications.classification_completion` | Notify when folder classification finishes. Default `false`. |
| `notifications.chat_results` | Notify when a long-running chat answer completes. Default `false`. |
| `notifications.sound` | Request notification sound where supported. Default `false`. |
| `calendar.week_start` | Calendar week layout: `monday` by default, or `sunday` for Apple Calendar-style US weeks. |
| `calendar.selected_calendars` | Persisted allow-list of visible calendar collection keys; provider URLs, tokens, ETags, and event IDs stay out of YAML. |
| `semantic.enabled` | Enables semantic search indexing and automatic background embedding/contact enrichment when AI is configured. Keep `false` to avoid background body fetches and embedding work. |
| `semantic.provider` | Embedding provider, either `ollama` or `openai`. Defaults to OpenAI for OpenAI chat and Ollama otherwise. |
| `semantic.independent` | Keeps a customized embedding provider when you change the chat provider in the panel. |
| `semantic.ollama_host` | Optional embedding server URL. Defaults to `ollama.host`. |
| `semantic.openai_base_url` | Optional OpenAI-compatible embedding URL. A dedicated URL requires its own key. |
| `semantic.openai_api_key` | Credential for the embedding service. When both OpenAI embedding fields are absent, Herald uses the existing OpenAI connection. Protect the config file as a secret. |
| `semantic.model` | Embedding model name. Defaults to the selected provider’s embedding model. When Ollama is selected, setup validates this effective embedding model and shows `ollama pull <model>` when it is missing. |
| `semantic.batch_size` | Embedding batch size. Default `20`. |
| `semantic.min_score` | Minimum semantic result score. Default `0.30`. |
| `gmail.access_token` | Legacy access token migrated to protected storage on load. |
| `gmail.refresh_token` | Legacy refresh token migrated with the access token. |
| `gmail.token_expiry` | OAuth access-token expiry in RFC3339 format. |
| `gmail.email` | OAuth Gmail account email. |
| `service_ref` | Managed reference to service passwords and AI keys. Leave this value under Herald's control. |
| `mcp_approval_command` | Absolute path of a trusted local tool that reviews MCP actions. |
| `daemon.socket_path` | Optional override for the private Unix socket. |
| `daemon.tcp` | Defaults to false. Enabling HTTPS requires `token_file`, `tls_cert` and `tls_key` under `daemon`. |
| `daemon.port` | Port for explicit HTTPS mode only. Default `7272`. |
| `daemon.bind` | Local daemon bind address. Default `127.0.0.1`. |
| `daemon.pid_file` | Daemon pidfile path. |
| `daemon.log_file` | Daemon log path. |
| `classification.prompts` | YAML-defined custom prompt list. |
| `classification_actions` | YAML-defined rule/action list. |
| `cleanup.schedule_hours` | Auto-cleanup schedule interval; `0` disables schedule. |
| `claude.api_key` | Claude API key. |
| `claude.model` | Claude model. Default `claude-sonnet-4-6`. |
| `openai.api_key` | OpenAI or compatible provider key. |
| `openai.base_url` | API base URL. Default `https://api.openai.com/v1`. |
| `openai.model` | OpenAI-compatible model. Default `gpt-5.6-terra` when empty. For a third-party endpoint, explicitly select a model that provider supports. |
| `ai.provider` | `ollama`, `claude`, `openai`, or `disabled`. Default `ollama`. |
| `ai.local_max_concurrency` | Local AI concurrency. Default `1`. |
| `ai.external_max_concurrency` | External AI concurrency. Default `4`. |
| `ai.background_queue_limit` | Background AI queue limit. Default `64`. |
| `ai.pause_background_while_interactive` | Pauses background AI while interactive tasks run. Default true. |
| `ai.agent.provider` | Optional chat-agent provider override: `ollama`, `anthropic`, `openai`, `kimi`, or `fireworks`. Defaults to the global `ai.provider`; `claude` maps to Anthropic. |
| `ai.agent.model` | Optional chat-agent model override. For Ollama, defaults to `ollama.model` when empty. For Anthropic, defaults to `claude.model`; for OpenAI, defaults to `openai.model`. |
| `ai.agent.api_key` | Optional provider API key for remote Gollem chat-agent providers. Treat as credential. |
| `ai.agent.base_url` | Optional provider base URL. Ollama defaults to `ollama.host`; OpenAI defaults to `openai.base_url`; Kimi and Fireworks use built-in OpenAI-compatible defaults when empty. |
| `ai.agent.reasoning_effort` | Optional OpenAI chat-agent reasoning effort: `low`, `medium`, `high`, or `xhigh`. Default `low` for interactive chat speed. |
| `memories.enabled` | Enables Herald Memories. Default `true`. |
| `memories.directory` | Local immutable memory record directory. Default `~/.herald/memories`. |
| `memories.sources.folders` | Mail folders used for cached-mail extraction. Default `INBOX` and `Sent`. |
| `memories.sources.contacts` | Includes contact enrichment metadata when available. Default `true`. |
| `memories.sources.calendar` | Opt-in cached calendar event ingestion. Default `false`. |
| `memories.sources.calendar_lookback_days` | Days of past cached calendar events to inspect when calendar ingestion is enabled. Default `30`. |
| `memories.sources.calendar_lookahead_days` | Days of upcoming cached calendar events to inspect when calendar ingestion is enabled. Default `90`. |
| `memories.sources.obsidian` | Opt-in ingestion of Markdown note bodies under configured Obsidian destination folders. Default `false`. |
| `memories.sources.max_obsidian_notes` | Maximum configured Obsidian Markdown notes to inspect per refresh. Default `100`. |
| `memories.sources.research_notes` | Opt-in ingestion of saved research Markdown notes with explicit source URLs. Default `false`. |
| `memories.sources.max_research_notes` | Maximum saved research notes to inspect per refresh. Default `50`. |
| `memories.tasks.memory_extraction` | Allows extraction from cached mail. Default `true`. |
| `memories.tasks.track_status_update` | Allows generated track status updates. Default `true`. |
| `memories.tasks.compose_radar_nudges` | Allows Compose Radar nudges from existing memories. Default `true`. |
| `memories.tasks.dossiers` | Allows contact, company, and thread dossier assembly. Default `true`. |
| `memories.tasks.obsidian_section_format` | Allows generated Obsidian section formatting and sync previews. Default `true`. |
| `memories.tasks.research_note_summary` | Allows saved research-note summarization. Default `true`. |
| `memories.destinations.people` | Obsidian people note folder. Default `People`. |
| `memories.destinations.companies` | Obsidian company/job note folder. Default `Job search/active`. |
| `memories.destinations.daily_briefing` | Daily memory briefing folder. Default `Scheduled Task Artifacts`. |
| `memories.thresholds.chat_retrieval` | Minimum confidence for chat retrieval. Default `0.35`. |
| `memories.thresholds.dossier` | Minimum confidence for dossier inclusion. Default `0.55`. |
| `memories.thresholds.obsidian_write` | Minimum confidence for Obsidian sync. Default `0.70`. |
| `memories.thresholds.compose_radar` | Minimum confidence for Compose Radar nudges. Default `0.75`. |
| `memories.update_rules.cadence` | Automatic extraction trigger such as manual, compose open, after sync, daily briefing, or idle background. This controls record extraction; Compose, chat, and dossiers may still read existing memories. Default `manual`. |
| `memories.update_rules.retention_days` | Optional retention window for dismissals and controls; `0` means no automatic expiry. |
| `memories.obsidian.vault_path` | Optional Obsidian vault path for preview/apply sync. |
| `memories.obsidian.frontmatter_mode` | `full`, `minimal`, `generated_section`, or `none`. Default `minimal`. |
| `memories.obsidian.yaml_headers` | Shows YAML headers when true. Can be disabled for cleaner notes. |
| `memories.obsidian.link_mode` | `wiki`, `markdown`, `path`, or `none`. Default `wiki`. |
| `memories.obsidian.tag_mode` | `none`, `conservative`, `workflow`, or `custom`. Default `conservative`. |
| `memories.research.enabled` | Enables explicit Research Mode planning. Default `false`. |
| `memories.research.external_opt_in` | Allows external public research only after explicit opt-in. Default `false`. |
| `memories.research.private_bodies_allowed` | Allows private body/note context in research only when enabled and requested. Default `false`. |

Existing Ollama configs are checked at startup without blocking cached/offline mail. If a configured local model is unavailable, Herald shows `AI down`, disables AI actions, and lists the relevant `ollama pull <model>` commands in Settings > AI.

The Gollem chat-agent config is UI-only in the first iteration and is the only chat runtime when AI is configured. It can search and summarize mail through read-only tools, project typed Timeline results, and propose Compose edits through the existing review flow; it cannot send, delete, archive, or mutate calendar events. Set `ai.provider: disabled` to disable chat and the other in-memory AI actions.

Herald Memories are UI-first in the current release. They are available inside Herald chat, Compose, Contacts, Timeline preview, Settings, and local Markdown sync, but are not exposed as MCP or daemon memory APIs.

## Provider Presets

| Vendor | IMAP | SMTP |
| --- | --- | --- |
| `gmail` | `imap.gmail.com:993` | `smtp.gmail.com:587` |
| `protonmail` | `127.0.0.1:1143` | `127.0.0.1:1025` |
| `fastmail` | `imap.fastmail.com:993` | `smtp.fastmail.com:587` |
| `icloud` | `imap.mail.me.com:993` | `smtp.mail.me.com:587` |
| `outlook` | `outlook.office365.com:993` | `smtp.office365.com:587` |

## File Permissions

Herald checks config permissions on startup and warns if group or other users can read the file. Use:

```sh
chmod 600 ~/.herald/conf.yaml
```

## Theme Files

**Mail symbols and emoji** in **Settings → Theme Selection** controls decorative markers. It defaults to On. Choose **Plain text** or set `theme.symbols: false` for text markers including `[S]` for stars, `!` for unread and `[file]` for attachments.

**Wide emoji in Timeline** defaults to **Auto**. Terminals that report Unicode grapheme support show original emoji. Otherwise Timeline uses `+` for attachments and `[emoji]` in the list. The Timeline and Contacts split readers use `[]` for two-cell emoji, including in Save. Open Help while editing a path to identify each marker by its Unicode value, such as `[U+1F4EC]`. Full-screen mail, copied text, link targets and saved filenames keep the originals. If your terminal displays emoji in two cells, select **Wide** or set `theme.wide_emoji: true`. The separate plain-text marker preference still applies.

Local theme files can be installed from Settings. A validated theme is copied to `~/.herald/themes/<name>.yaml` with private permissions.

```yaml
version: 1
name: quiet-slate
display_name: Quiet Slate
inherits: herald-dark
roles:
  focus.panel_border_focused:
    fg: "#55c2ff"
```

Use the [Jade Signal baseline YAML](/examples/themes/jade-signal-baseline.yaml) as a complete starter file when building your own theme. It uses `name: my-jade-signal` so it can be installed as a local theme without colliding with Herald's built-in `jade-signal`.

Use `-theme` to launch a built-in theme or theme file for one session without changing the config:

```sh
./bin/herald --demo -theme jade-signal
./bin/herald --demo -theme ./jade-signal-baseline.yaml
./bin/herald -theme ./quiet-slate.yaml
```

To install a local file from the TUI, open Settings with `S`, choose `Theme Selection`, and enter the YAML path in `Install local theme YAML`. After installation, set `theme.name` to the file's slug, for example `my-jade-signal`.

## OpenAI Model Defaults

Herald uses `gpt-5.6-terra` when `openai.model` is empty. The OpenAI chat agent inherits this model unless `ai.agent.model` overrides it; its default reasoning effort remains `low`.

OpenAI [schedules `gpt-5-mini` and `gpt-5-mini-2025-08-07` for shutdown on December 11, 2026](https://developers.openai.com/api/docs/deprecations), with `gpt-5.6-terra` as the recommended replacement. Existing explicit model selections are preserved. If your configuration pins either retiring model on OpenAI, update `openai.model` and any `ai.agent.model` override before that date, or remove the pin to use the default.

Changing `openai.base_url` does not discover or select a model for that provider. With LM Studio, llama.cpp, or another OpenAI-compatible service, set `openai.model` (and any `ai.agent.model` override) to a supported provider-specific ID. Herald preserves those IDs and custom base URLs. Embedding models are unchanged.

## Related Pages

- [First-run Wizard](/first-run-wizard/)
- [Settings](/features/settings/)
- [Themes](/themes/)
- [Provider Setup](/provider-setup/)
- [Daemon Commands](/advanced/daemon/)
- [Privacy and Security](/security-privacy/)
