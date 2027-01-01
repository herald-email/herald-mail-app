---
title: What's New in v0.15
description: Enroll and verify an additional YubiKey or passkey for remote MCP in Herald v0.15.2-beta.1.
---

The current beta is [Herald v0.16.1-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.16.1-beta.1). Read [What's New in v0.16](/whats-new-in-v0-16/) before installing. This page records the v0.15 changes.

[Download Herald v0.15.2-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.15.2-beta.1) for macOS or Linux. You can now add a YubiKey or another passkey to an existing passwordless Keycloak account for remote MCP. Enrollment leaves your mail permissions unchanged. If you use Gmail OAuth or Google Calendar, check the [processing changes](#beta-notes) before upgrading. They can affect every account in the same profile.

## Release Delta

You can now review a change where you make it, from a single line in a draft to the permissions for an entire profile.

- [x] **Edit settings together.** Change an endpoint or masked API key in place, move between categories and save with Ctrl+S. Cancel the current edit with Esc.
- [x] **Check a reminder before inserting it.** Select a Compose Radar reminder to preview the full text. If a refresh replaces it, Herald asks you to review the new selection.
- [x] **Check which inbox a result came from.** MCP clients can narrow searches by account or source and inspect cache freshness. Filters do not limit a client's permissions.
- [x] **Connect a remote client.** Optional [remote MCP](/advanced/mcp/#remote-access-over-https-and-oauth-21) uses OAuth over HTTPS. A draft scope lets a client edit standalone plain-text drafts without granting send access. Herald rejects rich or threaded replacements.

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

`v0.15.2-beta.1` adds a browser flow for enrolling an additional passkey. You need an existing working passkey and a [configured Keycloak enrollment client](/advanced/mcp/#enroll-and-verify-an-additional-passkey-from-herald).

- [x] Open **Settings → MCP access → Enroll passkey** and enter the HTTPS issuer. Sign in with your existing passkey, then choose a FIDO2 security key such as a YubiKey or a passkey manager in your browser.
- [x] From the CLI, run `herald settings mcp enroll-passkey --issuer https://auth.example.com/realms/herald` with your own issuer. Add `--verify` to test sign-in with the new credential without registering another one.
- [x] Remote MCP can use a local Keycloak endpoint for token checks. See the [remote setup guide](/advanced/mcp/#remote-access-over-https-and-oauth-21) for deployment details.
- [x] MCP can edit standalone plain-text Proton Bridge drafts that reference only their own Message-ID. Replies and threaded drafts remain protected.

`v0.15.1-beta.1` updates the local cache automatically. Back up your profile and cache as described above, then let each affected folder sync. A search of cached mail alone cannot fill gaps.

- [x] Messages with the same Message-ID can appear in different folders or as distinct copies in one folder. Each copy keeps its own cached body and classification.
- [x] IMAP sync checks message identifiers and recovers missing entries even when the local and server message counts match.
- [x] For [MCP body lookup](/advanced/mcp/), pass both `message_id` and `local_id` from a search result. The running private daemon can fetch uncached text and Herald screens it before returning it.

In `v0.15.0-beta.1`, granting permission alone no longer enables optional processing for profiles with Gmail OAuth or Google Calendar. Ordinary mail and calendar access continues.

- [x] AI and MCP access require a current review of the configured destination. Run `herald google-data-review -config ~/.herald/conf.yaml` to inspect the review status. This includes mixed profiles and can persist after account removal because cached data may remain.
- [x] External rule webhooks and shell commands remain on hold for these profiles. Check automations you depend on before upgrading.
- [x] Herald screens retrieved content before using it in AI requests. Review [sharing permissions](/security-privacy/#manage-sharing) before connecting a client.

## How To Try It

Open [Settings](/features/settings/) with Shift+S or use the terminal with an existing profile.

- [x] Run `herald settings` and choose Yes, No or Keep for each permission. Review the summary before saving. Use `herald settings mcp` to review MCP access separately.
- [x] In AI settings, press Enter on a model row and Ctrl+T to time a selected model where permitted. Tests send sample text and may incur provider charges.

## Previous Release

[What's New in v0.14](/whats-new-in-v0-14/) covers compact layouts, attachment recovery and profile migration.

## Next Release

[What's New in v0.16](/whats-new-in-v0-16/) covers mailbox identity and explicit local attachment inspection.
