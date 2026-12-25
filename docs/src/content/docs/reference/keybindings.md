---
title: All Keybindings
description: Complete Herald keyboard reference by global scope, tab, panel, and overlay.
---

This reference lists user-facing keys backed by Herald's current key handlers and key hints. When a key appears in multiple sections, the most specific focused overlay or panel wins.

## Global

| Key | Result |
| --- | --- |
| `q` | Quit Herald from browse contexts. In Compose and search inputs, plain `q` is text. |
| `ctrl+c` | Quit Herald from any state, including text inputs and overlays. |
| `1` / `Alt+1` | Switch to Timeline in browse contexts, or choose quick reply 1 when quick reply picker is open. |
| `2` / `Alt+2` | Switch/load Contacts in browse contexts, or choose quick reply 2 when quick reply picker is open. |
| `3` / `Alt+3` | Switch/load Calendar in browse contexts, or choose quick reply 3 when quick reply picker is open. |
| `F1` / `F2` / `F3` / `F4` | Aliases for Timeline / Contacts / Contacts legacy / Calendar. |
| `F6` (`tab` / `ctrl+i` legacy) | Cycle focus forward, except in search where `ctrl+i` can run server search. |
| `Shift+F6` (`shift+tab` legacy) | Cycle focus backward where supported. |
| `h` / `j` / `k` / `l` | Vim-profile and legacy Default navigation aliases where the active pane supports them. |
| `B` | Toggle folder sidebar. |
| `g` | Toggle the AI chat panel outside text-entry fields. |
| `L` | Toggle log viewer. |
| `ctrl+r` | Refresh the current folder outside Timeline reply contexts. |
| `S` | Open settings. |
| `Alt+Shift+A` | Open Accounts. Select an account and press `r` to sign in again, including for a single account. |
| `?` | Open context-sensitive shortcut help in browse and non-text contexts. When help is open, `/` searches help and `?`, `esc`, or `q` closes it. |
| `esc` | Close or unwind the active transient state. |

## Mouse

These actions work when the terminal sends mouse events to Herald. OSC 8 link clicks are handled by the terminal, so compatible terminals open the real URL while Herald keeps the preview text readable; when mouse motion is available, hovered links brighten in place and the status bar previews the sanitized destination.

| Mouse action | Result |
| --- | --- |
| Click top tab | Switch to Timeline, Contacts, or Calendar when available. |
| Click folder/sidebar row | Select and load that folder. |
| Click Timeline row | Select the message or thread and open the preview. |
| Scroll Timeline rows | Move the Timeline cursor by small steps. |
| Scroll Timeline preview | Scroll the message body. |
| Click Calendar mini-month day | Select that calendar day or range. |
| Click Calendar event | Select the event. Double-click the same event to open its full detail. |
| Click Calendar checkbox | Show or hide that calendar and persist the visible-calendar selection in YAML. |
| Hover OSC 8 email link | Highlight the visible link label and show a short sanitized destination preview in the status bar. |
| Click or Ctrl-click OSC 8 email link | Open the target URL while Herald mouse navigation is enabled. |
| Press `m` in Timeline or Calendar | Release or restore Herald mouse capture for terminal-native text selection. |

## Sidebar

| Key | Result |
| --- | --- |
| `j` / `down` | Move down folder tree. |
| `k` / `up` | Move up folder tree. |
| `space` | Expand or collapse a folder tree node. |
| `enter` | Select folder or toggle a synthetic parent node. |

## Timeline

| Key | Result |
| --- | --- |
| `enter` | Open selected email, expand a collapsed thread, or open selected search result. |
| `j` / `down` | Move down list, scroll preview, or move quick reply selection depending on focus. |
| `k` / `up` | Move up list, scroll preview, or move quick reply selection depending on focus. |
| `space` | Toggle Timeline message or thread selection. |
| `G` | Cycle Timeline grouping between thread, sender, and domain views. |
| `shift+up` / `shift+down` | Extend Timeline selection range when supported by the terminal; plain movement finishes the range and keeps selection. |
| `V`, then `j` / `k` | Use fallback Timeline range selection without shifted-arrow support; press `V` or `esc` when done. |
| `/` / `ctrl+k` | Open Timeline search. |
| `ctrl+n` (`c` legacy) | Open a blank Compose screen for a new message. |
| `*` | Toggle star on current email. |
| `ctrl+r` (`R` legacy) | Reply sender-only to current email in Compose. |
| `ctrl+shift+r` (`r` legacy) | Reply all to current email in Compose. |
| `ctrl+f` (`f` / `F` legacy) | Forward current email in Compose. |
| `delete` (`d` / `backspace` legacy) | Delete current/selected target after confirmation. |
| `shift+delete` (`D` / `shift+backspace` legacy) | Delete current/selected target immediately, without confirmation. |
| `A` (`a` / `e` / `E` legacy) | Archive the current message immediately; bulk archive still confirms. |
| `T` | Re-classify current email with AI in Default; `A` re-classify is kept only by Vim/legacy-style profiles where feasible. |
| `ctrl+d` / `ctrl+u` | Scroll half a page down / up in scrollable list or preview contexts. |
| `ctrl+q` | Open quick reply picker. |
| `z` | Toggle full-screen reader when preview is open. |
| `s` | Save selected attachment from preview. |
| `[` | Select previous attachment. |
| `]` | Select next attachment. |
| `i` | Create or update a calendar event from an email preview with `text/calendar` or `.ics` invitation data. |
| `u` | Unsubscribe when preview body includes unsubscribe data. |
| `H` | Hide future mail from current sender. |
| `v` | Toggle visual text selection in preview/full-screen. |
| `y` | Start `yy` line copy or copy visual selection. |
| `Y` | Copy full wrapped body. |
| `m` | Toggle mouse-selection mode. |

## Timeline Search

| Key or prefix | Result |
| --- | --- |
| Plain query | Local search while typing. |
| `/b ` | Body/FTS search over cached bodies. |
| `/*` | Cross-folder cached search. |
| `?` prefix after `/` | Semantic search when AI/embeddings are available. |
| `enter` | Run search or focus existing results. |
| `tab` / `ctrl+i` | Run server IMAP search from search input. |
| `esc` | Close preview, leave results, or clear search depending on current search state. |

## Quick Reply Picker

| Key | Result |
| --- | --- |
| `j` / `down` | Move to next reply. |
| `k` / `up` | Move to previous reply. |
| `enter` | Open selected reply in Compose. |
| `1` through `8` | Choose reply by number. |
| `esc` | Close picker. |

## Compose

| Key | Result |
| --- | --- |
| Plain text and punctuation | Insert text into the focused Compose field, including literal `?`, `/`, and macOS Option-generated characters. |
| `tab` | Move through To, CC, BCC, Subject, and Body; accept subject hint when visible. |
| `ctrl+enter` | Send message. |
| `ctrl+s` | Send fallback for terminals that do not report `ctrl+enter`. |
| `ctrl+p` | Toggle Markdown preview. |
| `ctrl+x` | Open the Compose body in `$VISUAL` or `$EDITOR`, then read it back on save and exit. |
| `ctrl+a` | Open outgoing attachment path prompt. |
| `ctrl+k` | Focus the inline Compose AI prompt. |
| `ctrl+j` | Generate AI subject suggestion. |
| `ctrl+enter` | Accept AI response into body while AI review owns focus. |
| `esc` | Dismiss subject hint, AI panel, or compose status; then return to the screen that opened Compose. |
| `up` / `down` | Move autocomplete selection when suggestions are visible. |
| `enter` / `tab` | Accept autocomplete suggestion when visible. |
| `esc` | Dismiss autocomplete or attachment prompt when active. |

## Cleanup Via Timeline

| Key | Result |
| --- | --- |
| `G` | Cycle Timeline into sender or domain grouping. |
| `space` | Select the highlighted Timeline group or message. |
| `delete` (`d` / `backspace` legacy) | Delete highlighted/selected mail after confirmation. |
| `shift+delete` (`D` / `shift+backspace` legacy) | Delete highlighted/selected mail immediately, without confirmation. |
| `A` (`a` / `e` / `E` legacy) | Archive highlighted/selected mail. |
| `S` then `Sync & Cleanup` | Open automation-rule, custom-prompt, and cleanup-rule managers. |

## Calendar

Calendar shares primary browse actions with Mail while retaining its view-switching and editor keys. Custom bindings for these actions apply through the same command resolver.

| Key | Result |
| --- | --- |
| `3` / `F4` | Open Calendar when a calendar source is available. |
| `F6` / `Shift+F6` (`tab` / `shift+tab` aliases) | Cycle focus between calendar rail, main schedule/list, and detail or command panel. |
| `j` / `down` | Move to the next visible event or result. |
| `k` / `up` | Move to the previous visible event or result. |
| `left` / `right` | Move to the previous or next day, week, or 3-day range; `h`/`l` remain aliases. |
| `w` | Switch to Week Time-Grid. |
| `d` | Switch to Day Agenda. |
| `t` | Switch to 3-Day Command. |
| `a` | Switch to Agenda List. |
| `/` | Open Calendar Search. |
| `x` | Open cross-source mail-and-calendar search when available. |
| `enter` | Open full event detail for the selected event. |
| `ctrl+n` / `n` | Open Event Create on a writable calendar source in the default profile. |
| `c` (`n` alias) | Open Event Create in Vim/Emacs; Emacs `ctrl+n` keeps moving down. |
| `E` (`e` alias) | Open Event Edit for the selected event when the source supports it. |
| `delete` / `D` | Delete the selected event after confirmation when the source supports deletion. |
| `Alt+R` (`r` / `Ctrl+R` aliases) | Refresh calendar events while keeping the browsed date. |
| `space` | Show or hide the focused calendar when the rail is focused. |
| `p` | Show or hide past rows in Agenda when past rows are hidden. |
| `m` | Release or restore Herald mouse capture for terminal-native text selection. |
| `esc` | Return from detail/search/edit to the previous Calendar view. |

## Contacts

| Key | Result |
| --- | --- |
| `/` | Start keyword contact search. |
| `?` | Open context-sensitive shortcut help. |
| `?` prefix after `/` | Run semantic contact search when AI/embeddings are available. |
| Printable text | Add characters to active contact search. |
| `backspace` / `ctrl+h` | Delete a search character. |
| `enter` | Confirm search, open contact detail, or open recent email preview depending on focus. |
| `esc` | Clear search, close inline preview, or return from detail. |
| `tab` | Toggle list/detail focus when detail is open. |
| `j` / `down` | Move down contact list or recent emails. |
| `k` / `up` | Move up contact list or recent emails. |
| `e` | Enrich selected contact. |

## Keyboard Profiles

Herald resolves browse shortcuts through the active keyboard profile. Text-entry surfaces keep printable text literal in the Default profile; Vim and Custom profiles can use the modal Compose field adapter. Default bottom hints show preferred GUI-mail-style keys only, while legacy aliases remain active for at least one release and are listed here and in `?` help.

Profile-owned browse scopes include the `global`, `timeline`, `contacts`, `calendar`, and `compose` command IDs exposed by the keymap catalog. Literal text-entry fields, editor-style inputs, and fixed confirmation controls keep their local keys so custom browse shortcuts do not steal typed message text, search queries, file paths, prompt text, or yes/no confirmation choices.

```yaml
keyboard:
  profile: default # default | vim | emacs | custom
  custom_keymap: ~/.config/herald/keymaps/work.yaml
```

Custom keymap files extend a built-in profile and bind keys to predefined command IDs:

```yaml
extends: default
bindings:
  timeline:
    normal:
      x: compose.new
      a: mail.archive_current
      d: mail.delete_confirm
      D: mail.delete_immediate
fields:
  compose:
    default_mode: normal # insert | normal | visual
```

Default exposes command IDs for custom keymaps including `pane.next`, `pane.prev`, `account.switcher`, `compose.send`, `compose.attach`, and `compose.preview`. `Ctrl+,` is intentionally not bound to Settings by default because many terminals do not report it reliably, but custom keymaps may bind it when their terminal does.

## Overlays

| Overlay | Keys |
| --- | --- |
| Delete/archive confirmation | `y`/`Y` confirm, `n`/`N`/`esc` cancel. |
| Unsubscribe confirmation | `y`/`Y` confirm, `n`/`N`/`esc` cancel. |
| Attachment save prompt | `enter` save, `esc` cancel, text edits path. |
| Logs | `L` or `esc` close, `j`/`k` or arrows scroll, `q` quit. |
| Chat | `enter` send, `esc` or `tab` close/leave chat, `q` quit. |
| Shortcut help | `/` search, `j`/`k`, arrows, page keys, `home`/`end`, or mouse wheel scroll; `?`/`esc`/`q` close. |
| Calendar RSVP picker | `y` accept, `m` maybe/tentative, `n` decline, `esc` cancel. |
| Calendar invitation import | `j`/`k` choose calendar, `enter` create or update, `s` skip duplicate, `r` reconnect OAuth when available, `esc` cancel. |
| Rule editor | Launched from Settings Sync & Cleanup; form navigation, `esc` cancel. |
| Prompt editor | Launched from Settings Sync & Cleanup; form navigation, `esc` cancel. |
| Cleanup manager | Launched from Settings Sync & Cleanup; `n` new, `enter` edit, `d`/`D` delete, `r` run all, `j`/`k` move, `esc` close or cancel edit. |
| Settings | `↑` and `↓` preview categories. `/` filters by task, including `/mcp`, `/cache`, `/rules` and `/identities`. `→` or `tab` focuses saved values. `↑` and `↓` select a setting. `space` toggles switches. `←` and `→` adjust values, including Provider for chat and Embed provider for embeddings. On Chat model or Embeddings, `enter` opens model search, `←` and `→` cycle through models and `space` starts manual entry. Type to filter, use `↑` or `↓`, then `enter` to select. In the list, `ctrl+t` tests the highlighted model and shows its response time beside its name. `ctrl+b` followed by `enter` tests all current matches and ranks successful requests fastest first. `ctrl+e` edits the search text as a custom ID. Press `t` on a model row to test that model and see its response time. `esc` cancels that test. In AI, `end` selects Test connection. Press `enter` to send sample text to both models before saving. API charges may apply. On either endpoint or API key, `enter` edits the field in place. Keys are masked. `tab` changes panes and keeps edits. `r` reviews changes. `ctrl+s` saves all inline edits. `esc` undoes a selected edit or asks to discard all from the sidebar. On other text rows, `enter` starts or finishes typing, `ctrl+u` clears the field and `esc` cancels typing. `↑` and `↓` keep the text and move to another row. `ctrl+s` includes the active field. |
| OAuth wait | `enter` opens browser to authorization URL. |

## Related Pages

- [Global UI](/using-herald/global-ui/)
- [Timeline](/using-herald/timeline/)
- [Compose](/using-herald/compose/)
- [Cleanup via Timeline](/using-herald/cleanup/)
- [Contacts](/using-herald/contacts/)

## Shared Mail and Calendar browse commands

These IDs route to the active workspace. The historical serialized names remain valid so existing custom keymaps keep working; editor fields, search typing and fixed confirmations retain their local keys.

| Action | Command ID | Default primary | Vim/Emacs primary |
| --- | --- | --- | --- |
| New | `compose.new` | `Ctrl+N` | `c` |
| Edit draft/event | `draft.resume` | `E` | `E` |
| Confirmed delete | `mail.delete_confirm` | `Delete` | `Delete` |
| Refresh | `app.refresh` | `Alt+R` | `Alt+R` |
| Next/previous panel | `pane.next` / `pane.prev` | `F6` / `Shift+F6` | `F6` / `Shift+F6` |
| Back in browse views | `browse.back` | `Esc` | `Esc` |

Mail's `d` delete alias and Calendar's `d` Day action remain distinct. Bind shared IDs under `timeline` and `calendar` to customize each workspace; a global Refresh or panel binding also supplies the shared primary unless overridden locally. Enter resumes a focused draft, while Right previews it.

## Modifier hints and editor Help

The footer labels held Ctrl, Alt and Shift combinations and shows matching active bindings, including custom keys. Help and Back stay visible; `+N more` means additional actions do not fit in the two-row footer.

- [x] Press `F12` for Help inside an editor or search field; `?` remains typed text there. Browse views retain `?` Help.
- [x] Kitty event reporting supports modifier-only press/release. Terminals that report only modified keystrokes show a short-lived hint layer that expires after 1.2 seconds.
- [x] Release restores the ordinary footer; focus loss or the next unmodified key clears stale modifier state after a missed release.
- [x] Calendar Ctrl hints follow the selected profile: Ctrl+N creates in Default and navigates in Emacs. Existing-event editors show Ctrl+D delete; creation does not.
