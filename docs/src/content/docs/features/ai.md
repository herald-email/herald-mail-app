---
title: AI Features
description: Configure and use classification, embeddings, semantic search, quick replies, chat, compose assist, and enrichment.
---

AI in Herald is optional. When enabled, it powers classification tags, semantic search, mailbox chat, quick replies, Compose rewriting, subject suggestions, image descriptions, custom prompts, contact enrichment, and Herald Memories extraction.

## Overview

The default AI path is Ollama on a local host. Herald can also be configured for Claude or an OpenAI-compatible provider. Non-AI mail reading, composing, cleanup, and sync keep working when AI is disabled or unavailable.

## Screen Anatomy

| Area | What it shows |
| --- | --- |
| AI status chip | Bottom status fragment such as idle, tag, embed, reply, search, chat, defer, down, or off. |
| Classification tags | Timeline tag columns, including grouped cleanup rows, or preview tag lines. |
| Classification progress | Status fragment like current/total tag progress. |
| Embedding progress | Status fragment for embedding batch processing. |
| Semantic search | Timeline and Contacts search queries that start with `?` after opening search with `/`. |
| Quick reply picker | Canned replies plus optional AI-generated replies. |
| Chat panel | AI conversation over recent mailbox context and tool results. |
| Compose AI panel | Rewrite prompt, quick actions, AI response, and accept control. |
| Prompt editor | Saved reusable AI prompts opened from Settings > Sync & Cleanup. |

<!-- HERALD_SCREENSHOT id="ai-status-chip" page="ai" alt="AI status chip in Herald status bar" state="demo mode, 120x40, AI configured" desc="Shows AI status chip in the bottom status bar alongside folder status and key hints." capture="tmux demo 120x40; ./bin/herald --demo with AI configured; press 1" -->

![AI status chip in Herald status bar](/screenshots/ai-status-chip.png)

## Controls

| Key | Context | Preconditions | Result |
| --- | --- | --- | --- |
| `a` | Main UI | AI classifier configured and folder has classifiable mail. | Starts classification for the current folder. |
| `A` | Timeline or Cleanup preview | AI configured and a target email is selected. | Re-classifies the current single email. |
| `? query` | Timeline search after `/` | AI/embeddings available. | Runs semantic email search. |
| `? query` | Contacts search after `/` | AI/embeddings available. | Runs semantic contact search. |
| `ctrl+q` | Timeline | Current email exists. | Opens quick reply picker with canned and optional AI choices. |
| `c` | Main UI | AI configured, not loading, width allows chat. | Opens chat panel. |
| `ctrl+k` | Compose | AI configured. | Focuses the inline Compose AI prompt. |
| `ctrl+j` | Compose | AI configured and body or reply context exists. | Generates subject suggestion. |
| `ctrl+enter` | Compose AI panel | AI response available. | Accepts generated response into the body. |
| Settings > Sync & Cleanup | Main UI | Prompt editor closed. | Opens custom prompt editor. |
| `e` | Contacts | A contact is selected. | Runs contact enrichment. |

## Workflows

### Configure Local Ollama

1. Install and start Ollama.
2. Pull the configured chat/classification model and embedding model.
3. Set `ollama.host`, `ollama.model`, and `ollama.embedding_model` in config or through settings.
4. Launch Herald and check the AI chip.

### Classify a Folder

1. Open the folder in Timeline or Cleanup.
2. Press `a`.
3. Watch status progress.
4. Review the Tag column after classification completes.

### Generate Quick Replies

1. Select or open a Timeline email.
2. Press `ctrl+q`.
3. Choose a canned reply immediately or wait for AI replies when available.
4. Select a reply to open Compose.

### Use Compose AI

1. Open Compose and write body text.
2. Use `ctrl+t` or `ctrl+y` for dropdown controls, quick actions in the toolbar, or `ctrl+k` to focus the custom instruction field.
3. Type a custom instruction and press `enter` when using the inline prompt.
4. Press `ctrl+enter` to accept the generated text.

### Enrich Contacts

1. Press `3`.
2. Select a contact.
3. Press `e`.
4. Review enriched company/topics in the detail panel when complete.

## States

| State | What happens |
| --- | --- |
| AI off | No classifier is configured; chip may show `AI: off` outside demo mode. |
| AI idle | AI is configured but no task is active. |
| AI tag | Classification is running. |
| AI embed | Embedding generation is running. |
| AI reply | Quick replies are being generated. |
| AI search | Semantic search is running. |
| AI chat | Chat request/tool loop is running. |
| AI defer | Scheduler has deferred a task. |
| AI memory | Herald Memories extraction or refresh is running through the managed AI scheduler. |
| AI down | Provider is unavailable or failed recently. |
| External provider | Selected message/draft/search context may leave the machine for the requested feature. |
| Model changed | Herald can invalidate stale embeddings tied to a previous embedding model. |

## Data And Privacy

AI features send only the context needed for the requested action, but that context can include sender, subject, body snippets, full body text, contact metadata, folder summaries, or tool results. A local Ollama endpoint can call a cloud model. Check the model, server settings and upstream providers before allowing sharing. Claude and OpenAI-compatible providers receive prompts through their APIs. Embedding and agent requests can use different providers. Semantic embeddings are stored in SQLite and tied to the configured embedding model. Turn off AI sharing and background processing in Settings and save to stop future requests. Manage previously shared copies with each recipient.

Profiles with Gmail OAuth or Google Calendar also need a current recipient review before AI or background processing can proceed. See [Manage sharing](/security-privacy/#manage-sharing). Herald v0.16.1-beta.1 omits `store` on OpenAI-compatible Chat Completions requests. Current development builds set `store` to false on Chat Completions and Responses requests. Neither behavior guarantees that a provider retains nothing. For Google data, use only providers whose terms meet Limited Use, including the restriction on general-purpose model training. Read the [privacy policy](https://herald-mail.app/privacy/#optional-ai).

Herald Memories stores compact source-backed records locally and uses the managed AI scheduler so interactive reply prep can run ahead of background extraction.

## Troubleshooting

If AI actions report unavailable, test Ollama with `curl http://localhost:11434/api/tags` or verify external provider keys in settings.

If tags are blank, run `a` on the current folder and wait for classification progress to finish.

If semantic search is weak, confirm the embedding model is installed and allow embedding progress to finish.

If Compose AI says "Write something first", add body text or open Compose from a reply context.

## Screenshot Placeholders

<!-- HERALD_SCREENSHOT id="ai-classification-progress" page="ai" alt="AI classification progress in status bar" state="demo mode, 120x40, classification running" desc="Shows classification progress, AI tag status, tag column changes, and responsive UI while classification is active." capture="tmux demo 120x40; ./bin/herald --demo with AI configured; press 1; press a" -->

![AI classification progress in status bar](/screenshots/ai-classification-progress.png)

<!-- HERALD_SCREENSHOT id="ai-compose-assist" page="ai" alt="Compose AI assistant response" state="demo mode, 120x40, Compose AI toolbar with response" desc="Shows AI rewrite response, compact quick action controls, inline custom prompt field, and ctrl+enter accept state." capture="tmux demo 120x40; ./bin/herald --demo with AI configured; press c; write body; press ctrl+k; press 1" -->

![Compose AI assistant response](/screenshots/ai-compose-assist.png)

<!-- HERALD_SCREENSHOT id="ai-prompt-editor" page="ai" alt="Custom prompt editor overlay" state="demo mode, 120x40, prompt editor open" desc="Shows prompt name, output variable, system prompt, user template, saved prompt summary, and form help." capture="tmux demo 120x40; ./bin/herald --demo; press P" -->

![Custom prompt editor overlay](/screenshots/ai-prompt-editor.png)

## Related Pages

- [Search](/features/search/)
- [Chat Panel](/features/chat/)
- [Herald Memories](/features/memories/)
- [Compose](/using-herald/compose/)
- [Rules and Automation](/features/rules-automation/)
- [Privacy and Security](/security-privacy/)
