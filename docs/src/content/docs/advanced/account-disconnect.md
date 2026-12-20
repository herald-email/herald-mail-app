---
title: Disconnect an account
description: Remove local mail and calendar data, check Google access, and review retained files and backups.
---

Disconnecting removes a source from this Herald profile. Your provider keeps your messages, folders and calendars. You can reconnect later to sync them again.

If you only want to stop sending data to AI services or MCP clients, [withdraw sharing permissions](/security-privacy/#manage-sharing) and save. If you want to stop using the entire profile, including its final mail account, follow [Retire a profile](/uninstall/#retire-a-profile) before removing files.

## Remove an account or unpair Calendar

Finish pending mail changes and close other Herald, SSH and MCP sessions using this profile. Those processes can hold independent connections or cached copies. If a daemon owns the backend, stop it first and reopen the local TUI with the same config path.

```sh
herald stop -config ~/.herald/conf.yaml
herald -config ~/.herald/conf.yaml
```

1. In **Settings → Accounts**, select the account. To keep Gmail and remove just the paired Google Calendar, edit the account, turn off its paired Calendar option and save.
2. To remove the whole account, press `d` or `\` and review the confirmation. The shortcuts `D` and `|` act immediately. Herald requires one mail source, so add a replacement before removing the final mail account.
3. Wait for the status message. Herald saves the new profile, closes the previous local backend and clears attributable cached data. If a cleanup warning appears, check the affected storage and close other users of the database. Account removal and local cleanup can finish separately.

## Google access and retries

Gmail and Calendar may share one Google grant. Unpairing Calendar stops its use in this profile. Google can retain previously granted permissions while Gmail stays connected.

When the last linked service for a Google identity is removed, Herald attempts [Google token revocation](https://developers.google.com/identity/protocols/oauth2/web-server#tokenrevoke). This can affect every client under the same Google project for that identity, including other Herald installations or profiles. Herald checks current links within the saved profile only. Review access at [Google Account connections](https://myaccount.google.com/connections) to remove access manually. To reduce an existing combined grant, revoke it and reconnect only the services you need. Revoke app passwords separately in the provider's account settings.

If you are offline or the credential store is unavailable, Herald can retain an unused protected credential for retry. The `pending_google_cleanup` section holds references and cleanup metadata. Restore connectivity, unlock the same store and reopen the local TUI with the same profile. Herald rechecks linked accounts before retrying and removes unused credential entries when cleanup succeeds. Reconnecting the same Google identity before a retry prevents revoking its active grant through that profile. Avoid editing pending entries or moving the profile during cleanup.

## Upgrade an existing profile

Use a private config on protected storage. On loading a valid legacy profile, Herald migrates inline OAuth tokens into the operating system credential store. Unlock it before upgrading. For headless operation supply `HERALD_TOKEN_STORE_KEY` from a secret manager to every process using the profile. Use a stable random 32-byte key encoded as base64. Protect the encrypted files in `<config-path>.tokens/` and keep the key separately.

Mail, CalDAV and AI credentials use a separate protected bundle. If the old bundle cannot be deleted after a change, `pending_service_cleanup` records its reference so Herald can retry at the next profile load or save.

An unavailable store can block migration. Retain access to the original store until migration and cleanup finish. If you disconnected before this version, Herald may have no record of the earlier grant or cache location. Review historical access in Google Account settings and check old profiles and backups yourself.

## What remains on your device

The table distinguishes data Herald can attribute to a source from files you may need to review. Check `cache.database_path` and any per-source databases, normally under `~/.herald/cached/`. Paths may differ for custom profiles.

| Data | What disconnect does |
| --- | --- |
| Mail, previews, calendar events and collections | Removes attributable SQLite records, classifications, embeddings, chunks, scoped rules, linked action history, categories and sync state. Rebuilds the full-text mail index when present. |
| Contacts | Removes contributions from disconnected sources. Clears affected company, topic and vector enrichment, including for shared contacts. Keeps retained sources, user notes and linked address book entries. Historic records with no reliable ownership can remain. On macOS with v0.14.0-beta.1, set `HERALD_DISABLE_APPLE_CONTACTS=1` before restarting to prevent [future system imports](/using-herald/contacts/#data-and-privacy). |
| SQLite storage | Requests secure deletion and truncation of the write-ahead log. Active readers can block truncation. SQLite manages `-wal` and `-shm` files. Never remove those files from a live cache. |
| Memory | Removes unchanged, generated heuristic records whose evidence belongs entirely to the removed sources. Mixed evidence, pins, edits, control history, imports and records with ambiguous ownership stay for review. |
| Files and history | Global settings, saved searches, prompts, manually saved attachments, exported notes, terminal scrollback, editor or viewer temporary files, clipboard history and logs can remain. Disconnect cannot recall data already sent to clients, providers or model services. |

## Review retained data

Close all users of the profile before managing local files. Keep information you still need, including unsynced work and evidence shared across accounts.

1. Inspect `memories.directory` (normally `~/.herald/memories`). Review the evidence account and source IDs in `records/`. Preserve shared or authored records you want. Remove only reviewed files you own and check related control history and exports for retained details.
2. If a cache cleanup failed or old databases remain, identify every profile using each database. A full cache reset discards all local accounts in that database and can lose local-only data. Only retire a closed database and its matching sidecars together after checking the impact. Reopen Herald to sync the remaining sources.
3. Review your downloads, external viewer and editor directories, exports, service logs and Herald logs. Common log locations include `~/Library/Logs/Herald`, `${XDG_STATE_HOME:-~/.local/state}/herald/logs` and `%LOCALAPPDATA%\Herald\Logs`.
4. Check the `<config>.migration/` directory for a protected profile copy and a possible SQLite snapshot. Review [recovery requirements](/reference/config/#upgrade-and-recover-a-profile) before removing either. Apply your retention rules to cloud backups, previous config copies, old credential stores and other devices. Restoring an old backup can restore disconnected accounts, tokens or cached content. Review it offline before reuse. Local deletion cannot guarantee forensic erasure on every filesystem or device.
