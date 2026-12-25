---
title: Settings
description: Find and edit Herald settings, manage MCP access, and review permissions and preferences from the command line.
---

Press **Shift+S** in Herald to open Settings. To connect an MCP client, choose **MCP access** directly or run `herald settings mcp` in your terminal. You can leave AI disabled.

## Overview

Use **↑** and **↓** to browse categories. The right pane shows saved values. Green **On** and red **Off** follow the active theme. A separate cursor marks the selection. Type `/mcp` for client access, `/cache` or `/rules` for Sync & Cleanup, or `/identities` for Accounts. Press **→** or **Tab** to focus the values, then **↑** or **↓** to select a row.

Use **Space** to toggle a switch, **←** to turn it off or **→** to turn it on. For numbers and lists, use **←** or **→** to adjust the value. Keep moving with **↑** and **↓**. **Tab** takes you back to the sidebar to edit another category. A dot marks each category with changes, and the heading counts all pending edits.

In **AI**, press **Enter** on **Chat model** or **Embeddings** to search the provider’s models. Type part of a name, use **↑** or **↓** and press **Enter** to select. **Esc** closes the list without changing your selection. On either model row, **←** and **→** cycle through likely matches and **Space** opens manual entry.

On **Endpoint**, **API key**, **Directory**, **Sources** or **Vault**, press **Enter** to edit the text in the row. Press **Ctrl+U** to clear it or use **←** and **→** to move the cursor. **Enter** keeps the edit on that row. **↑** and **↓** keep the edit and move to the next row. **Esc** restores the value you started typing over.

Press **Ctrl+S** from either pane to save all inline changes, including the text under the cursor. To review first, finish typing with **Enter** and press **r**. If the batch enables AI, background processing or MCP access, read the scope and recipients before granting access. Use **↓** for longer reviews and confirm when the footer says **enter allow**. **Esc** from the review keeps your edits.

For example, press **Tab** on **Sync & Cleanup**, then **→** to increase the polling interval. Press **↓**, then **Space** to switch IMAP IDLE. Press **Ctrl+S** once to save both changes.

To undo a single change, select the changed row and press **Esc**. To discard everything, press **Tab** to return to the sidebar, clear any filter with **Esc**, then press **Esc** and confirm with **Y**. Press **N** to keep editing. Save or discard your pending changes before opening detailed forms or cleanup tools. With no changes pending, **Enter** on a row such as **Provider** opens its detailed editor.

<!-- HERALD_SCREENSHOT id="settings-review" page="settings" alt="Four proposed settings across two categories" state="demo mode, 80x24, pending changes summary" desc="Shows the previous and proposed values and changes across categories." capture="tmux demo 80x24; dismiss welcome with Esc; press S Down Down Down Right Right Down Space Down Right Tab Down Tab Space r" -->

![Four proposed settings across two categories](/screenshots/settings-review.png)

## Command-line settings

Run `herald settings` to review an existing config without opening the mail interface. For a different config, use `herald settings -config PATH`.

1. Review the scope of AI sharing, background processing and MCP access. For each permission, choose **Yes** to allow, **No** to revoke, or press **Enter** to keep the current choice. Background processing requires AI sharing.
2. Review the polling interval, IMAP IDLE, offline cache policy and keyboard profile. Keep the current values for anything you want to leave unchanged.
3. Check the summary. Only an explicit **Yes** at the final prompt saves changes.

To change only MCP access, run `herald settings mcp -config ~/.herald/conf.yaml`. Use the same file when you start `herald mcp`. The server uses standard input for JSON-RPC and never prompts for permission.

## Screen Anatomy

The category list and details share the screen when space permits. Narrow terminals use a compact layout.

| Area | What it shows |
| --- | --- |
| Settings menu | Scrollable categories, a filter and a preview of the selected task. |
| Accounts | Configured mail and calendar sources, `Add account`, `Add calendar only`, provider credentials, OAuth, IMAP, SMTP, CalDAV, and disconnect actions. |
| Calendar | First day of the week. Open Accounts to connect a calendar. |
| IMAP fields | Host, port, and related server settings. |
| SMTP fields | Host, port, and send settings. |
| AI | Ollama local/custom, Claude, OpenAI-compatible, disabled, chat/classification model, and embedding model fields. |
| MCP access | Review and change access for attached MCP clients independently of AI and background processing. |
| Sync & Cleanup | Poll interval minutes, IMAP IDLE setting, offline cache policy, manual offline-cache reclaim, cleanup schedule hours, automation-rule launcher, custom-prompt launcher, and cleanup-rule manager launcher. |
| Memories | Memory directory, included sources, vault path, destinations, Obsidian output modes, update rules, prompt templates, confidence thresholds, research safety, and read-only store counts. |
| Keyboard | Keyboard profile and optional custom keymap YAML path. |
| Theme Selection | App theme selection, independent inline image style, and local YAML install. |
| Theme Editor | Semantic role color editing, live preview, reset controls, and custom theme creation. |
| Signature | Preview the default signature and any mail account overrides. Press **Tab** to choose a row, then **Enter** to edit it. Clear an override to use the default. |
| Save/cancel controls | Category-level save returns to the menu; `esc` backs out one level before exiting and does not save unsaved category edits. |
| OAuth wait overlay | URL/open-browser state while waiting for OAuth callback and token storage. |

<!-- HERALD_SCREENSHOT id="settings-main-panel" page="settings" alt="Settings categories and selected task preview" state="demo mode, 120x40, settings overlay active" desc="Shows the scrollable categories and preview above the current Herald view." capture="tmux demo 120x40; ./bin/herald --demo; dismiss welcome with Esc; press S" -->

![Settings categories and selected task preview](/screenshots/settings-main-panel.png)

## Controls

The active panel determines what a key does. Check the hints before accepting a change.

| Key | Context | Preconditions | Result |
| --- | --- | --- | --- |
| `S` | Main UI | Settings closed. | Opens Settings over your current screen. |
| `↑` / `↓` | Settings menu | Category list is focused. | Scrolls through categories and updates the preview. |
| `Home` / `End` | Settings menu | Category list is focused. | Jumps to the first or last category. |
| `PgUp` / `PgDn` | Settings menu | Category list is focused. | Moves one page at a time. |
| `/` | Settings menu | Category menu is focused. | Opens the category filter prompt. |
| `→` / `tab` | Sidebar | Filter input is inactive. | Focuses the saved values. |
| `enter` | Sidebar | A category is highlighted. | Opens the value list for AI, Sync & Cleanup and Memories. Other categories open their editor or account list. |
| `↑` / `↓` | Saved values | Right pane is focused. | Selects a setting and shows its help. |
| `←` / `→` | Saved values | Switch, list or numeric row. | Previews Off or On, the previous or next option, or a numeric adjustment. |
| `←` / `→` | Provider | AI values are focused. | Switches providers and shows their models and connection settings. |
| `←` / `→` | Chat model or Embeddings | AI values are focused. | Fetch the model list on first use and cycle through choices. Press Space to type a name. |
| `Ctrl+B` | Model search | At least one match. | Review the count and press Enter to test all matches. Esc cancels. |
| `Ctrl+T` | Model search | A result is highlighted. | Test the highlighted model with sample text. Repeat on other models to compare times before selecting. API charges may apply. |
| `Enter` | Chat model or Embeddings | AI values are focused. | Search all provider models. Use ↑/↓ or Page Up/Page Down, then Enter to select. Esc cancels. |
| `t` | Chat model or Embeddings | Model row selected outside search or text entry. | Test just this model and show its response time in milliseconds. Esc cancels this check. |
| `Enter` | Test connection | AI values are focused. | Test both draft models. Press Esc on this row to cancel, or Enter after completion to retry. |
| `←` / `→` | Embed provider | AI values are focused. | Selects Ollama or OpenAI for embeddings while keeping chat unchanged. |
| `enter` | API key or Embed API key | A key field is selected. | Opens an empty masked replacement field. Leave it blank to keep the key. |
| `space` | Saved values | Switch selected. | Toggles the proposed value. |
| `tab` | Unsaved changes | Editing values. | Changes pane and retains pending edits. |
| `enter` | Text row | Row selected. | Starts or finishes typing. |
| `↑` / `↓` / `tab` | Text row | Typing. | Keeps the text and moves to another row or the sidebar. |
| `esc` | Text row | Typing. | Cancels typing and keeps earlier edits. |
| `ctrl+s` | Either pane | Changes pending or typing. | Saves all changes or requests a permission review. |
| `enter` | Other rows | Changes pending. | Same as Ctrl+S. |
| `r` | Either pane | Changes pending and filter input inactive. | Reviews the batch. Press Esc to keep editing. |
| `esc` | Values | A changed row is selected. | Undoes the selected change. |
| `esc` | Sidebar | Changes pending and no filter. | Asks whether to discard all edits. |
| `enter` | Other rows | No change pending. | Opens the detailed editor. |
| `tab` / `esc` | Saved values | No change pending. | Returns to categories. |
| `tab` | Settings category form | A form field is active. | Moves through form controls according to the form component. |
| `enter` | Settings category form | Current field or form action is valid. | Accepts selection, advances, or saves when on final action. |
| `esc` | Settings menu filter | Filter is active or applied. | Exits filter entry or clears the applied filter before panel close. |
| `esc` | Settings category form | No field-local escape action is active. | Discards the draft and returns to the previous selection. |
| `esc` | Settings menu | No filter is active. | Exits Settings and returns to the underlying screen. |
| `enter` | OAuth wait overlay | OAuth URL available. | Opens browser to the authorization URL. |
| `ctrl+c` | Any settings state | Any state. | Quits Herald. |

## Workflows

Choose a task below to find its category and the changes you can save there.

### Open and Save Settings

1. Press `S`.
2. Highlight a category and press **→**.
3. Select a row and press **Enter** to make changes.
4. Save the category.
5. Herald writes config, applies runtime changes that can be applied immediately, and returns to the settings menu.

### Allow or revoke MCP access

1. Press **Shift+S**, type `/mcp` and press **Enter**.
2. Review what attached clients can do across all configured accounts. They can read cached mail and contacts and share results with their own AI providers. Actions require a separate permission and local approval. Google data also requires a current recipient review.
3. Choose **Allow** only if you trust the clients. If access is already on, choose **Keep on** or **Turn off**. Choose **Save** to apply the decision. This leaves your AI provider and permissions unchanged.
4. If your client failed to start Herald, retry with the same config. See [MCP Server](/advanced/mcp/) for setup and a smoke test.

<!-- HERALD_SCREENSHOT id="settings-mcp-access" page="settings" alt="MCP access in Settings" state="demo mode, 80x24, MCP access open" desc="Shows the scope, permission and save controls for attached clients." capture="tmux demo 80x24; ./bin/herald --demo; dismiss welcome with Esc; press S, /mcp and Enter" -->

![MCP access in Settings](/screenshots/settings-mcp-access.png)

### Add Mail or Calendar Sources

1. Press `S`.
2. Choose `Accounts`.
3. Choose `Add account` to add a mail source, or choose `Add calendar only` for a standalone calendar.
4. For Gmail OAuth, leave `Include Google Calendar` enabled when you want Gmail and Google Calendar added through one browser consent flow.
5. For standalone calendars, choose Google Calendar OAuth or a CalDAV provider such as Fastmail, iCloud, Yahoo, or Custom CalDAV.
6. Save after Herald validates the selected source. Mail saves validate read/send access; calendar saves validate by listing calendars before writing config.

### Disconnect a service

In **Accounts**, select the account and press `d` to review the disconnect confirmation. To keep Gmail and remove only its paired Calendar, edit the account and turn off **Include Google Calendar**. Follow [Disconnect an account](/advanced/account-disconnect/) to review Google access, pending cleanup and local copies.

### Reclaim Offline Cache Storage

1. Press `S`.
2. Choose `Sync & Cleanup`.
3. Open **Reclaim space** and enable **Reclaim offline cache storage**.
4. Save the category.
5. Review the before/after byte estimate and the preserved-data note.
6. Press `y` to prune disallowed cached preview bytes and compact SQLite, or press `n`/`Esc` to cancel.

### Manage Cleanup Automation

1. Press `S`.
2. Choose `Sync & Cleanup`.
3. Press **W** for automation rules, **P** for custom prompts or **C** for cleanup rules.
4. Use the compact overlay to edit, preview, save, enable, or run the chosen rule surface.

### Set the sync interval

Use **←** or **→** on **Poll interval** to adjust it in whole minutes. For direct entry, press **Enter** on the unchanged row. Zero in the editor restores the default of 60 seconds. If the config already uses a custom interval such as 90 seconds, leave the field unchanged to keep it. Enabling IMAP IDLE lets supported single-account servers notify Herald of changes. Restart Herald to use the new sync settings.

<!-- HERALD_SCREENSHOT id="settings-inline" page="settings" alt="Polling and IMAP IDLE changes before saving" state="demo mode, 80x24, two pending sync changes" desc="Shows the saved and proposed values, Unsaved label and save or cancel keys." capture="tmux demo 80x24; ./bin/herald --demo; dismiss welcome with Esc; press S Down Down Down Right Right Down Space" -->

![Polling and IMAP IDLE changes before saving](/screenshots/settings-inline.png)

### Choose Offline Cache Policy

The `Offline Cache` selector controls how much fetched preview data Herald keeps for later reading. New configs default to `Message bodies without attachments`, which lets background preview loading support offline reading without keeping downloadable attachment bytes. `Lightweight previews` keeps preview text, headers, and attachment metadata only. `Full offline archive` keeps fetched preview data including attachment bytes, using more disk and keeping more mail data locally.

### Change AI models together

Open **AI**, select **Chat model** and press **Enter**. The first lookup uses the current endpoint and key, including unsaved changes. It sends no email content. Start typing even while the list loads. Search runs locally and ignores case. The **current** label marks your existing choice. Use **↑** and **↓** or **Page Up** and **Page Down**, then press **Enter** to keep a selection. Repeat on **Embeddings**.

To compare models, highlight one and press **Ctrl+T**. Move to another and press **Ctrl+T** again while the first request runs. Herald sends sample text only. API charges may apply. Each time in milliseconds measures a single request. Highlight a failed result to see the error and press **Ctrl+T** to retry.

To test the entire filtered list, press **Ctrl+B**, check the count, then press **Enter**. An empty search includes the full catalog. Each test may incur API charges. Herald runs up to three at a time and shows the fastest successful responses first. Failed tests appear last. The highlight stays on the same model as results arrive. Filtering during a run changes the view and leaves the original batch intact.

You can filter the list without losing results. **Enter** stages the highlighted model and carries its timing to the settings row. **Esc** cancels unfinished dropdown tests and keeps your original choice. Completed results stay available when you reopen the same list during this Settings session.

<!-- HERALD_SCREENSHOT id="settings-compare-models" page="settings" alt="Three chat models with individual response times in the search results" state="synthetic configuration, 80x24" desc="Compare timings before choosing a model." capture="Use a loopback provider, open Chat model, type team, press Ctrl+B and confirm with Enter." -->

![Three chat models with individual response times in the search results](/screenshots/settings-compare-models.png)

The dropdown includes all listed IDs. Likely matches for the selected task appear first. Models marked **other** may be intended for a different task. If a name is missing or listing fails, **Ctrl+E** opens the manual editor with your search text. **Space** on the model row goes directly to manual entry. Reopen Settings to refresh a cached list.

**Ctrl+S** saves both models along with any pending switches or list changes. Changing the embedding model resets cached embeddings. If Ollama validation fails, correct the name and retry with the other edits intact.

Turning off AI sharing also turns off background AI.

### Test connections before saving

In **AI**, finish any text edit and highlight **Chat model** or **Embeddings**. Press **t** to test only that model. You can move to the other row and test it while the first request runs. **Esc** on a model row cancels just that request.

A green check or red cross appears beside the model with the elapsed time in milliseconds. The time includes the full request, response decoding and any fallback request. If a missing key or invalid URL prevents a request, the panel shows the error without a time.

To test both together, press **End** to select **Test connection**, then press **Enter**. Herald uses the selected chat and embedding models, endpoints and keys, including unsaved changes. It sends “Reply with OK.” to chat and “Connection test” for embedding. These requests can incur API charges. They send no email content and leave your sharing preferences unchanged.

The panel checks for a nonempty reply and a nonempty embedding vector independently. **Esc** on the test row cancels pending checks. If either check fails, correct its settings and press **t** on that model to retry. A changed connection or model clears the corresponding result. **Ctrl+S** saves your draft separately.

<!-- HERALD_SCREENSHOT id="settings-test-connection" page="settings" alt="Response times next to the chat and embedding models" state="synthetic configuration, 80x24, both checks complete" desc="Separate chat and embedding results before saving." capture="Use a loopback profile, stage both models, press t on Chat model and then on Embeddings, then wait for both responses." -->

![Response times next to the chat and embedding models](/screenshots/settings-test-connection.png)

### Change AI provider, endpoint and API key

1. Press **Shift+S**, select **AI** and press **Tab**. On **Provider**, use **←** or **→** to cycle through Ollama, OpenAI, Claude and Disabled.
2. Select **Endpoint** and press **Enter**. Press **Ctrl+U** to clear the field, then type the base URL. For an OpenAI-compatible service, choose OpenAI and enter the service URL here. Claude has a fixed endpoint. Ollama needs a server URL only.
3. On **API key**, press **Enter** and paste a replacement. Herald masks the input and keeps the saved key if you leave the field blank. When the OpenAI host, port or scheme changes, enter a key for that destination.
4. Check **Chat model** and **Embeddings**. Linked providers follow the new selection. Once you customize the embedding connection, it keeps its own provider. Switch back before saving to recover edits for the previous provider. Only the visible connections are saved.
5. Changing a provider or endpoint resets AI and background permissions. Enable each permission you want, then press **Ctrl+S** to save everything together. Review recipients and confirm any new grants. MCP access is independent.

For advanced setup, press **Enter** on **Provider** before making changes. To change only client access, use **MCP access** or `herald settings mcp`.

### Choose a separate embedding service

Open **AI** and press **Tab**. On **Embed provider**, press **←** or **→** to choose **Ollama** or **OpenAI**. Choose OpenAI for an OpenAI-compatible service. The chat provider and model stay unchanged.

1. Move to **Embed endpoint** to configure the connection before choosing a model.
2. Press **Enter**, then **Ctrl+U** to replace the URL. You can use a different server even if chat and embeddings use the same provider.
3. For an OpenAI-compatible endpoint, enter its key in **Embed API key**. A dedicated URL needs a dedicated key. Ollama only needs its host and model.
4. Return to **Embeddings** and press **Enter** to search and select a model, or **Space** to type a name. Press **Ctrl+S** to save all edits, including the active field. If you enable sharing, review the chat and embedding recipients before granting access. Changing the embedding service resets cached embeddings.

<!-- HERALD_SCREENSHOT id="settings-provider-inline" page="settings" alt="Separate chat and embedding connections with masked keys" state="synthetic configuration, 80x24, changing the embedding provider from Ollama to OpenAI" desc="Shows the separate providers, models, endpoints and masked keys in one panel." capture="Use a temporary loopback profile with OpenAI chat and Ollama embeddings, switch the embedding provider to OpenAI, edit the embedding model and URL, then type a synthetic embedding key." -->

![Separate chat and embedding connections with masked keys](/screenshots/settings-provider-inline.png)

Review the accounts, destinations and [four sharing permissions](/security-privacy/#manage-sharing). Choosing a provider alone does not authorize sharing.

### Configure Herald Memories

1. Press `S`.
2. Choose `Memories`.
3. Edit **Directory** and **Sources** directly in their rows. Separate folder names with commas. With Obsidian enabled, edit the path in **Vault** and use **Vault options** for links and tags.
4. Use **Ctrl+S** to save pending changes. The main Memories editor loads record counts and vault status in the background. You can edit or press **Esc** while it loads.

### Change Keyboard Profile

1. Press `S`.
2. Choose `Keyboard`.
3. Choose `Default`, `Vim`, `Emacs`, or `Custom YAML`.
4. For `Custom YAML`, enter the keymap file path.
5. Save.
6. Reopen shortcut help with `?` to verify the active profile shown in the overlay.

### Change Theme

Theme settings stay local-first while separating quick selection from deeper editing. Theme Selection switches built-in themes and installs validated YAML files from disk; Theme Editor edits semantic roles without adding a new global shortcut.

1. Press `S`.
2. Choose `Theme Selection`.
3. Choose `Inherited`, `Herald dark`, `Herald light`, a built-in palette such as `Jade Signal` or `Amber Furnace`, or an installed theme.
4. Set **Image style** to Follow theme, Original, Amber CRT, Burnt Amber CRT, Vault Green CRT, or Dark Olive CRT. Optionally enter a local YAML theme file path to install it into `~/.herald/themes`.
5. Save.
6. Reopen Settings and choose `Theme Editor`.
7. Select a semantic role, edit foreground/background with `inherit`, `ansi:N`, `xterm:N`, or `#RRGGBB`, and review the swatches/live preview.
8. Use reset controls for one role or all overrides, or provide a new theme name to save the current overrides as a reusable local theme.
9. Save.

### Start OAuth

1. Choose an OAuth-capable provider path from `Settings > Accounts`.
2. In first-run onboarding or the in-app settings overlay, choose the OAuth path directly.
3. Confirm you are using Homebrew/a release binary with OAuth defaults, a source build made with `.herald-dev.env` or exported Google OAuth variables, or a shell that has `HERALD_GOOGLE_CLIENT_ID` and `HERALD_GOOGLE_CLIENT_SECRET` exported. See [Local OAuth Builds](/development/local-oauth-builds/) for source-build options.
4. In the OAuth wait overlay, press `enter` to open the browser.
5. Complete provider consent.
6. Wait for Herald to validate the selected mail and calendar access. First-run setup then continues to optional preferences; in-app account settings save token data and return to the app after validation succeeds.

## States

| State | What happens |
| --- | --- |
| Menu mode | The sidebar shows categories. The right pane shows current values and any notice from the last save. |
| Menu filter | `/` filters the category menu; `esc exit filter` leaves filter entry, `esc clear filter` clears applied text, and only the next `esc` closes Settings. |
| Category mode | Settings shows the selected form with save and cancel controls. Wide terminals keep the category sidebar visible. `Esc` returns to the menu first; the next menu-level `Esc` exits. |
| Overlay mode | Settings appears over the current screen at supported sizes; at `80x24` it fits inside the viewport, and at `50x15` the standard minimum-size guard appears instead of a clipped form. |
| First-run mode | Account details are validated before optional preference steps, and wizard completion is required before the main mailbox opens. |
| Account validation | Account settings are held in memory while Herald checks the selected mail and calendar provider access before saving or applying them. |
| OAuth waiting | Herald shows authorization URL state, waits for callback, and lets `Esc`/`q` cancel without saving settings. |
| OAuth cancelled or timed out | Herald shows a clear error, keeps previous settings active, and does not write token data. |
| OAuth saved | After validation and final save, the credential store holds the tokens and the profile holds references. |
| AI model changed | Herald may reset embeddings so stale vectors do not mix with a new embedding model. |
| Memories unavailable | Settings still opens; memory counts show zero or a bounded unavailable state when the store cannot be read. |
| Offline cache reclaim pending | Herald shows the current policy, before/after byte estimate, and note that preview text, headers, and attachment metadata stay cached before it accepts `y` to proceed. |
| Offline cache reclaimed | Herald reports rows pruned, bytes removed, and whether SQLite compaction completed. |
| Config permission warning | Startup warns if group/other users can read the config file. |
| Save error | The panel reports an error if config cannot be written. |

## Data And Privacy

Settings stores account details, endpoints, credential references and sharing decisions in your private profile. Saved passwords, OAuth tokens and AI keys use the [protected credential store](/security-privacy/#local-files). Review AI destinations, background processing and MCP permissions separately. Withdraw a permission and save to stop future requests. Account settings are validated before they replace the active account; failed validation leaves the previous config, backend, and SMTP client active. OAuth refresh tokens and external AI keys should be treated as credentials. Offline-cache reclaim removes only preview binary payloads that the current cache policy disallows; preview text, headers, unsubscribe data, and attachment metadata remain available.

## Troubleshooting

If Google asks you to sign in again, return to Timeline and open **Accounts** with **Alt+Shift+A**. Select your Google account and press **r** to start authorization.

If settings will not save, check file permissions for the config path and parent directory.

If account validation fails, check the IMAP or SMTP section named in the error. Run `herald -debug` and open the latest file in `~/Library/Logs/Herald` on macOS, `${XDG_STATE_HOME:-~/.local/state}/herald/logs` on Linux/BSD, or `%LOCALAPPDATA%\\Herald\\Logs` on Windows.

If OAuth does not complete, copy the displayed URL into a browser and finish consent. If you choose `Cancel` on the consent screen, Herald reports that authorization was cancelled and does not save settings.

If OAuth fails before showing a URL with `Google OAuth credentials are not configured`, use Homebrew or another release binary, export the two `HERALD_GOOGLE_*` variables before starting Herald, or build locally after filling `.herald-dev.env`. Plain `make build` embeds those values when both are available and still succeeds without them; `make build-release-local` reads `.herald-release.env` and remains strict if either value is missing. See [Local OAuth Builds](/development/local-oauth-builds/) for the detailed local build paths.

If AI stops working after model changes, verify the new model is installed or reachable and allow embedding regeneration to complete.

Use `./bin/herald --demo -theme jade-signal` to preview a theme for one session without changing Settings.

## Screenshot Placeholders

<!-- HERALD_SCREENSHOT id="settings-oauth-wait" page="settings" alt="OAuth wait overlay" state="live OAuth setup, 120x40, OAuth wait active" desc="Shows OAuth authorization URL, enter-to-open behavior, waiting status, and cancellation path." capture="tmux live 120x40; launch Gmail OAuth setup; start OAuth flow" deferred="true" reason="requires live OAuth setup" -->

<!-- HERALD_SCREENSHOT id="settings-ai-provider" page="settings" alt="Current AI settings" state="demo mode, 120x40, settings AI section focused" desc="Shows the current provider and separate AI and background sharing states." capture="tmux demo 120x40; ./bin/herald --demo; dismiss welcome with Esc; press S, Down and Right" -->

![Current AI settings](/screenshots/settings-ai-provider.png)

## Related Pages

- [First-run Wizard](/first-run-wizard/)
- [Provider Setup](/provider-setup/)
- [Local OAuth Builds](/development/local-oauth-builds/)
- [AI Features](/features/ai/)
- [Herald Memories](/features/memories/)
- [Themes](/themes/)
- [Sync and Status](/features/sync-status/)
- [Config Reference](/reference/config/)
