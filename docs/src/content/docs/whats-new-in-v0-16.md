---
title: What's New in v0.16
description: Herald v0.16.1-beta.1 keeps AI tasks on the selected mailbox copy and clarifies attachment results.
---

[Download Herald v0.16.1-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.16.1-beta.1) for macOS or Linux. This patch keeps AI summaries, reply drafts and classifications tied to the selected copy. It also fixes DOCX text order and checks PDF structure before extracting text.

## Release Delta

Herald follows the selected copy when two messages have the same Message-ID. A mailbox reset also invalidates data derived from the old mailbox.

- [x] Read a search result by its local ID and mark individual copies read, unread or starred. Ambiguous flag requests fail.
- [x] Keep separate classifications and semantic results for copies. Recover stale full-text search entries and retain other accounts’ empty-folder sync state.
- [x] Open a preview without automatically submitting inline images to a Vision model. Request local text inspection separately.

## Before you upgrade

Stop older Herald processes and back up the profile and cache securely. Run `herald storage-check` and `herald migrate --dry-run` with the intended configuration. Follow the [profile recovery guide](/reference/config/#upgrade-and-recover-a-profile) for migration and rollback. Restart the daemon and MCP server together.

## Beta Notes

Upgrade the daemon and MCP server together. In `v0.16.1-beta.1`, clients can use [the attachment response contract](/advanced/mcp/#attachment-compatibility) to distinguish blocked content from an incomplete read.

- [x] Pass the local ID from search results to select one mailbox copy for AI tasks. Herald declines ambiguous selections and checks permission again before saving classifications.
- [x] Check `structuredContent.state` on attachment reads. Only `screened` returns text or metadata. Treat every result as untrusted.
- [x] Preserve breaks, tabs and visible text in supported DOCX files. Refuse PDFs when structural checks fail or a required page cannot be inspected.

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

## Next Release

[What's New in v0.17](/whats-new-in-v0-17/) covers local cache encryption and tighter PDF and DOCX inspection.
