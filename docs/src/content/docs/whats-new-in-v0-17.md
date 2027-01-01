---
title: What's New in v0.17
description: Herald v0.17.0-beta.1 encrypts the local mail cache and memory files, and tightens PDF and DOCX inspection.
---

[Download Herald v0.17.0-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.17.0-beta.1) for macOS or Linux. This release encrypts locally persisted mailbox and memory data. It also refuses PDFs whose classic 1.x profile cannot be established and keeps hidden DOCX text out of extracted results.

## Release Delta

Herald now protects the local cache and memory store with application keys, and it keeps the previous mailbox-copy and attachment-inspection rules.

- [x] Encrypt the SQLite mail cache, search indexes, embeddings and sidecar files with SQLCipher.
- [x] Encrypt Herald memory records, the control log and Obsidian sync state with AES-256-GCM.
- [x] Keep AI tasks on the selected mailbox copy, and keep attachment reads on the screened-text contract from v0.16.
- [x] Admit classic PDF 1.x documents only when the supported profile can be established, and screen native text and OCR independently.
- [x] Preserve visible DOCX run order, tabs and breaks, and withhold `vanish`, `webHidden` and `specVanish` text.

## Before you upgrade

Stop older Herald processes. Back up the profile, cache and memory directory, and keep the current mailbox data key or the original `HERALD_TOKEN_STORE_KEY`. Unlock the OS credential store, or supply that headless key, before starting Herald.

On first open, Herald migrates a legacy plaintext cache into SQLCipher and rewrites plaintext memory files as ciphertext. Interrupted encryption leaves the original cache in place. A missing or wrong key fails closed. **Losing the key loses the local cache and memory data**; restore the key or rebuild from the provider.

Keep the cache at a stable absolute path. Moving a cache or memory directory to a new path requires the original path identity or a fresh cache.

Source builds now need CGO, a C compiler, and OpenSSL development files on Linux (`libssl-dev`). macOS source builds use CommonCrypto from the Xcode command line tools. Linux release binaries need OpenSSL 3 `libcrypto` at runtime. The Homebrew formula depends on `openssl@3` on Linux.

Follow the [profile recovery guide](/reference/config/#upgrade-and-recover-a-profile) and [storage protection notes](https://github.com/herald-email/herald-mail-app/blob/v0.17.0-beta.1/engineering/STORAGE_PROTECTION.md). Restart the daemon and MCP server together.

## Beta Notes

Upgrade the daemon and MCP server together. Interactive hosts store a random mailbox key in the OS credential store. Headless TUI, SSH, daemon and MCP processes derive a distinct key from `HERALD_TOKEN_STORE_KEY`.

- [x] Start Herald only after the credential store is unlocked, or after the original headless key is present. Do not delete an encrypted cache to work around a missing key.
- [x] Expect a one-time automatic migration of an existing plaintext cache. Confirm that cached messages, search, memory and authorized accounts survive another restart.
- [x] Treat extracted attachment text as untrusted. PDF inspection still requires the supported Apple Silicon macOS worker path; Linux and other unsupported environments return unavailable.
- [x] Keep using the local ID from search results when an MCP client selects one mailbox copy.

## How To Try It

Install the new beta, unlock the credential store or supply `HERALD_TOKEN_STORE_KEY`, then start Herald against a copied profile.

- [x] Run `herald --version` and confirm `v0.17.0-beta.1`.
- [x] Open Timeline and search after the first launch so the migrated cache can reopen.
- [x] On a headless host, start the TUI, daemon and MCP server with the same `HERALD_TOKEN_STORE_KEY`.
- [x] Select a supported PDF or DOCX attachment and inspect it locally. Hidden or unsupported content should stay withheld.

## Previous Release

[What's New in v0.16](/whats-new-in-v0-16/) covers mailbox identity and explicit local attachment inspection.
