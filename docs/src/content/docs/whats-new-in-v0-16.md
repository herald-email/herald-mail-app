---
title: What's New in v0.16
description: Keep mailbox copies distinct and inspect selected attachments locally in Herald v0.16.0-beta.1.
---

[Download Herald v0.16.0-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.16.0-beta.1) for macOS or Linux. If your MCP client expects encoded binary files, review the compatibility change below before upgrading.

## Release Delta

Herald follows the selected copy when two messages have the same Message-ID. A mailbox reset also invalidates data derived from the old mailbox.

- [x] Read a search result by its local ID and mark individual copies read, unread or starred. Ambiguous flag requests fail.
- [x] Keep separate classifications and semantic results for copies. Recover stale full-text search entries and retain other accounts’ empty-folder sync state.
- [x] Open a preview without automatically submitting inline images to a Vision model. Request local text inspection separately.

## Before you upgrade

Stop older Herald processes and back up the profile and cache securely. Run `herald storage-check` and `herald migrate --dry-run` with the intended configuration. Follow the [profile recovery guide](/reference/config/#upgrade-and-recover-a-profile) for migration and rollback. Restart the daemon and MCP server together.

## Beta Notes

The MCP attachment contract changes in this release. Older daemons cannot supply the bounded part reader. Upgrade both ends before using these tools.

- [x] `list_attachments` returns screened metadata. `get_attachment` returns screened UTF-8 text instead of a base64 payload. Binary and uncertain reads return an error with a state and no file bytes.
- [x] Local users can still save the original with an explicit `dest_path`, separate write permission and approval. Existing files remain untouched. Remote clients cannot save files.
- [x] The new reader supports password-based IMAP with verified TLS. Other providers, including Gmail OAuth, can report unavailable. Ordinary message previews and direct manual downloads remain available.
- [x] Local extraction currently requires an Apple Silicon macOS installation with the supported sandbox, Homebrew tools under `/opt/homebrew` and a matching English language pack for OCR. Linux and other unsupported environments return unavailable. No models or language packs are downloaded.

## How To Try It

Select an attachment in an open Timeline message. Extracted text is untrusted and may contain mistakes. Review the original before acting.

- [x] Use `[` and `]` to choose a file and F10 to inspect it. Press F10 again to hide the result or cancel. Switching the selected message discards the result.
- [x] In [MCP](/advanced/mcp/), pass the search result’s `message_id` and `local_id` to `list_attachments`, then use its `part_id` with `read_attachment_text`. A filename works only when unique.
- [x] Try a single opaque PNG or JPEG, a simple PDF of up to five pages or a basic text-only DOCX. Complex formatting, image orientation metadata, transparency, embedded Office objects and low-confidence OCR can prevent extraction. PDF inspection screens native text and OCR on every page and returns the visible OCR only.

## Previous Release

[What's New in v0.15](/whats-new-in-v0-15/) covers remote MCP enrollment, draft editing and account-aware search.
