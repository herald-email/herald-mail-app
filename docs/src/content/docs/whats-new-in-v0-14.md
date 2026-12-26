---
title: What's New in v0.14
description: Find mail faster, keep your place while reading, recover attachment saves, and prepare a profile for v0.14.0-beta.1.
---

[Download Herald v0.14.0-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.14.0-beta.1) for macOS or Linux. This beta makes it easier to see which account, message or attachment an action affects. If you already use Herald, read [Before you upgrade](#before-you-upgrade) before opening your regular profile.

## Release Delta

The changes since v0.13 follow a message from the first search to the final reply.

- [x] **Find the right message.** Search shows its scope. Empty filters explain how to get back to your mail, and bulk actions make the selected set clearer. If the targets change while you confirm deletion, Herald cancels the action.
- [x] **Keep your place.** Resize the reader without losing the passage you were reading. Short terminals use a compact layout automatically. Choose your preferred layout and attachment display in Settings.
- [x] **Recover a save.** A failed save keeps the selected attachment and editable path. Open Help to inspect a long filename. The split reader can use narrow markers for emoji without changing the saved filename.
- [x] **Return to a conversation.** Open recent mail from Contacts, save an attachment and return to the same message. Follow a Chat match back to mail, then return to your question.
- [x] **Review drafts.** Forwarded drafts keep the attachments you chose. Review AI suggestions without losing your edits when the terminal resizes. Undo and redo apply to the latest edit in that draft.
- [x] **Inspect details.** Scroll long Calendar events, open cited mail from Memories and see the account, list and destination before confirming an unsubscribe request.

## Before you upgrade

Stop older clients and the daemon, then make a separate encrypted backup of the profile and cache. Check the version before following these instructions. The v0.10 and v0.13 betas lack the commands below.

```sh
herald --version
herald storage-check
herald migrate --dry-run
```

- [x] Run the checks against an existing profile. Add `-config /path/to/profile.yaml` to select another one. Resolve unverified storage and unlock the credential store before continuing.
- [x] The first regular launch migrates the profile automatically. Review [migration, recovery and rollback](/reference/config/#upgrade-and-recover-a-profile) first. A rollback can restore old plaintext credentials.
- [x] For Proton Mail Bridge, [trust the exported public certificate](/custom-imap/#proton-mail-bridge-trust) before reconnecting. Keep the private key private.
- [x] On macOS, set `HERALD_DISABLE_APPLE_CONTACTS=1` before each launch if you want to prevent future address book imports. A separate profile still has access to the same address book. Previously cached entries remain.

## Beta Notes

`v0.14.0-beta.1` adds separate controls for external clients and changes how Herald accesses local files. Review permissions before reconnecting integrations.

- [x] In [Settings → AI](/security-privacy/#manage-sharing), review AI sharing, background processing, MCP reads and MCP actions separately. Access covers the profile. [MCP actions](/advanced/mcp/#authorize-a-client) also need a local approval command.
- [x] Select local Markdown images explicitly with Ctrl+A in Compose. Reopening an older draft can require [selecting the image again](/features/attachments/#embed-a-local-image-in-markdown).
- [x] Review [account disconnect](/advanced/account-disconnect/) and [profile retirement](/uninstall/#retire-a-profile) for retained copies, backups and pending cleanup.
- [x] Each macOS and Linux archive contains Herald, MCP and SSH binaries for the selected architecture. Choose arm64 or amd64. Linux requires glibc 2.39 or newer.

## How To Try It

Use the demo inbox to explore without connecting a real account or migrating your profile. If you installed Herald through Homebrew, upgrade with these commands.

```sh
brew update
brew upgrade herald
herald --version
herald --demo
```

- [x] Dismiss the welcome message. Press `?` on Timeline and look up an everyday task.
- [x] Search for `Step 5`, open the message and resize the terminal to see the compact reader.
- [x] Open Settings and search for `Layout`. Switch back to automatic layout to let Herald adapt to the terminal height.

## Previous Release

[What's New in v0.13](/whats-new-in-v0-13/) covers Gmail labels, draft editing and Calendar navigation.

## Next Release

[What's New in v0.15](/whats-new-in-v0-15/) explains the new Settings controls and Google profile restrictions.
