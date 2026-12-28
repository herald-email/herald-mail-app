# TUI Test Plan — 360 QA Matrix

This manual QA specification defines the acceptance criteria for Herald's TUI across layout, focus semantics, tab transitions, attachments, AI behavior, degraded states, and surface compatibility. It is the source of truth for tmux-driven exploratory testing after any change that touches rendering, key handling, IMAP sync, attachments, AI integration, SSH, MCP, or background work scheduling.

**Test reports** must be saved in the `reports/` folder. Use descriptive names such as `reports/TEST_REPORT_2026-04-21_360-tui.md`.

---

## Setup

The following lanes cover interactive setup and mail operations using deterministic fixtures where possible.

### Password command acceptance (issue #77)

- [ ] Load both shell-string and argv-array `credentials.password.command`, including explicit mail sources; loading and saving must not execute the helper.
- [ ] Authenticate and send with a virtual mailbox using command output; reconnect must obtain a fresh password and reuse of an authenticated connection must not rerun the command.
- [ ] Failed, missing, empty-output, and timed-out helpers fail authentication without exposing the command, stdout, or stderr in errors or logs.
- [ ] Edit an unrelated setting or account detail and save: preserve the command. Enter a new literal password: replace the command.
- [ ] Run demo TUI, demo SSH, and cache-only MCP with a marker-writing password helper configured; the marker must remain absent.

### Build targets

```bash
go build -o /tmp/herald ./cmd/herald
go build -o /tmp/herald-ssh ./cmd/herald-ssh-server  # compatibility wrapper
go build -o /tmp/herald-mcp ./cmd/herald-mcp-server  # compatibility wrapper
```

### Demo tmux session

```bash
tmux kill-session -t mp 2>/dev/null || true
tmux new-session -d -s mp -x 220 -y 50
tmux send-keys -t mp '/tmp/herald --demo' Enter
sleep 5
```

### Live tmux session

```bash
tmux kill-session -t mp-live 2>/dev/null || true
tmux new-session -d -s mp-live -x 220 -y 50
tmux send-keys -t mp-live '/tmp/herald -config ~/.herald/conf.yaml' Enter
sleep 8
```

### Onboarding tmux session

```bash
rm -f /tmp/herald-onboard.yaml
tmux kill-session -t mp-onboard 2>/dev/null || true
tmux new-session -d -s mp-onboard -x 220 -y 50
tmux send-keys -t mp-onboard '/tmp/herald -config /tmp/herald-onboard.yaml' Enter
sleep 3
```

### Capture helpers

```bash
tmux capture-pane -t mp -p -e > /tmp/cap.txt
./.agents/skills/tui-test/screenshot.sh mp /tmp/cap.png
```

### Key helpers

```bash
tmux send-keys -t mp 'j' ''
tmux send-keys -t mp Enter
tmux send-keys -t mp Escape
tmux send-keys -t mp Tab
sleep 0.3
```

---

## Test Lanes

### Lane A — Demo Deterministic UI

Use `--demo` for repeatable layout, chrome, focus, and navigation checks.
Demo mode must not require IMAP credentials, SMTP credentials, Ollama, or a
private cache database. Its synthetic mailbox and AI responses should be stable
enough that demo tapes can double as lightweight smoke tests. Mail-only
navigation should show Timeline and Contacts; calendar-enabled demo sessions add
a Calendar destination without replacing the existing mail keys. Timeline
grouping covers the former cleanup browse workflow.

Use `--demo --demo-keys` only for media captures that need a visible keypress
overlay. Normal demo sessions must keep the overlay hidden and must preserve
text entry in Compose, search prompts, and rule/prompt editors.

### Lane B — Live IMAP UX

Use the real config to validate:

- folder counts and transitions
- long subjects and real-world senders
- preview loading
- stale-state handling across tabs
- attachments with real messages
- progressive startup sync visibility and mid-sync Timeline refresh

### Lane C — Live Ollama / Semantic / Attachments

Use the real config and local Ollama to validate:

- semantic search
- quick replies
- contact enrichment
- image description
- attachment save flow
- overload and degraded-network behavior

### Lane D — SSH

Validate:

- TUI startup
- loading screen
- initial render over SSH
- no startup panic or shutdown panic

### Lane E — MCP Smoke

After TUI-affecting work, validate:

- `tools/list`
- one relevant read tool such as `list_recent_emails`
- `--demo` mode starts without loading `~/.herald/conf.yaml`

### Lane F — First-run Onboarding

Use a missing or empty temp config file to validate:

- setup wizard chrome and minimum-size handling
- Account Type first screen with Gmail OAuth, Standard IMAP, Gmail App Password, Proton Mail Bridge, Fastmail, iCloud, and Outlook visible before provider details
- compact Google account provider step with Mail enabled, Google Calendar enabled by default, no `Connect Google` button, and no IMAP/SMTP copy on the OAuth screen
- generic `Verify access` / `Checking account access...` copy on credential provider validation screens
- OAuth or validation failure returns to a populated provider setup screen so typos can be corrected without restarting
- post-validation compact `Advanced settings` review with `Enter Herald`, `Customize setup`, default preferences applied, and full preference steps available only when customizing
- Standard IMAP credential labeling and navigation
- Gmail IMAP guidance, IMAP preset visibility, provider switching without stale host/port values, and hidden advanced defaults

### Lane G — Virtual Mail Lab

Use `internal/testmail` for deterministic realistic mail scenarios before falling back to private live mail. The virtual lab starts local IMAP/SMTP servers, default `alice@herald.test` and `bob@herald.test` accounts, and sanitized corpus fixtures under `internal/testmail/testdata/corpus`.

Virtual lab scenarios should cover:

- plain two-user threads
- Calendly-like `text/calendar` invites
- table-heavy newsletters
- receipt/transactional HTML
- malformed charset/plaintext fallback messages
- inline CID images
- long safe links that preserve wrapping stress without tracking parameters
- draft, send, reply, Sent, and recipient INBOX flows

Reports that use this lane must mark `virtual lab` in `engineering/testplans/REPORT_TEMPLATE.md`. Demo mode remains the presentation lane; virtual lab is the realistic regression lane.

---

## Terminal Sizes

Run every applicable case at:

| Size | Purpose |
|------|---------|
| `220x50` | wide baseline |
| `120x40` | medium split layout |
| `80x24` | standard SSH / laptop default |
| `50x15` | minimum-size guard |

---

## Core States

Check these states during every applicable lane:

- startup / loading
- sidebar visible / hidden
- tab switching
- focus cycling
- preview open / closed
- full-screen preview
- chat open / closed
- logs open / closed
- search active / cleared
- AI available / unavailable
- network healthy / degraded / unavailable

---

## Universal Assertions

### UX consistency

- Only one focused panel has the active border color.
- Row highlight language is consistent across:
  - folder sidebar
  - timeline
  - cleanup summary/details
  - contacts list/detail email list
- Key hints always match the normalized visible focus.
- Key hints must not silently drop primary actions at `80x24`; if a primary action cannot fit in the bottom chrome, it must remain discoverable in `?` help and the bottom chrome must still advertise `?: help`.
- Visible bottom chrome must be compared against the actual shortcuts available for the active pane. Missing primary actions are first-class bugs, not harmless copy drift.
- Timeline Default protected hints must stay visible whenever contextually valid without listing every legacy alias: `Ctrl+N: compose`, `Ctrl+R: reply`, `Ctrl+Shift+R: reply all` where space/context allows, `Ctrl+F: forward`, `Del: delete`, `Shift+Del: delete now`, `a: archive`, pane `F6`/`Shift+F6`, and `?: help`. Legacy `c/f/d/D`, `e` archive, Backspace variants, and `Tab` variants must still work for at least one release and remain discoverable in `?` help/docs. Timeline `r` replies sender-only and `R` replies all.
- `?` opens context-sensitive shortcut help from every major tab, pane, and overlay where Herald owns key routing.
- While `?` help is open, the bottom hint bar belongs to help and must not continue advertising shortcuts from the underlying tab, pane, or overlay.
- Keyboard layouts with physical-key reporting can use Herald-owned browse shortcuts from the same physical keys as the advertised Latin shortcuts; printable fallback aliases cover Cyrillic and direct Japanese kana layouts when `BaseCode` is unavailable, while search and Compose text inputs still receive the actual native characters.
- Status bar never leaks stale mode or selection from another tab.
- Adjacent panels have aligned heights and closed borders.
- Tab-local overlays unwind in the right order with `Esc`.
- Copy uses consistent verbs: `open`, `close`, `preview`, `full-screen`, `back`.

### Reliability

- Semantic search has a visible success path and a visible degraded path.
- Quick replies have a visible success path and a visible degraded path.
- Contact enrichment has a visible success path and a visible degraded path.
- Image description has a visible success path and a visible degraded path.
- Attachment save supports the currently selected attachment, not only the first one.
- Local AI overload does not freeze UI and does not create runaway connection fan-out.
- Ollama-down, 404, timeout, or invalid-model failures produce bounded and deduplicated errors.
- A compact global AI chip remains visible whenever AI is configured and reflects the effective state of local AI work.
- Browser and unrelated network activity should remain usable while background Herald work runs.
- Startup live sync must visibly progress; it must not look frozen while IMAP work is still running.
- Startup live sync should progressively refresh visible Timeline rows as new mail is cached, not only after the final completion event.
- Startup sync refreshes should be microbatched so the screen feels alive without repainting on every single raw IMAP event.
- Folder switches should be latest-wins: stale sync results from an older folder request must not repaint the newly selected folder.
- The active folder visible bundle settles together: rows, unread/total counts, folder label, and folder tree presence become coherent within a 2-5 second window under normal startup conditions.
- Visible folder counts come from live IMAP folder status only; hydrated cache rows must not synthesize or overwrite sidebar, status-bar, or cleanup counts.
- Cached last-known folder names may seed the sidebar before live IMAP listing completes, but cached folder names must not seed unread/total counts.
- Timeline unread dots reflect live IMAP `\Seen` flags after refresh/sync, including messages read externally in Gmail when no new mail arrived.
- The top sync strip reflects only unsettled active-folder work and disappears once the active folder bundle is settled.
- Startup must show the full folder tree as soon as the server folder list is known; loading the active folder must not collapse the sidebar to only a partial tree.
- Cleanup summary selection checkmarks and cleanup selection status text must always agree.
- Cleanup summary layout must resize cleanly without clipping the checkmark column or hiding the sender/domain column behind stale fixed-width assumptions.

### Network and backpressure

- Local AI work runs with bounded concurrency and prefers interactive requests over background tasks.
- Background embedding and enrichment defer or pause while interactive local AI work is active.
- Background work that is already in flight may finish, but no new background local-AI task starts while interactive work is queued or running.
- Queue saturation fails open: UI stays responsive and low-priority work is skipped or deferred.
- Herald must not suddenly open enough outbound connections to starve the rest of the machine.

---

## Test Cases

### TC-01 — Startup baseline

**Lane:** A, B
**Sizes:** `220x50`, `120x40`

**Steps:**
1. Start the app.
2. Wait for loading to finish.
3. Capture text and PNG.

**Expect:**
- `Herald` and the `F1`-`F3` tab labels share one title row.
- Inactive tab labels inherit the terminal default foreground; the selected tab remains visually distinct.
- No raw panic output.
- Status bar present.
- Key hint bar present and readable in the terminal default foreground.
- Status bar and key hint bar are separated by a full-width horizontal line divider.
- Active tab and active panel are visually obvious.
- If cached data is already visible while live sync continues, the UI explains that clearly and shows active sync progress in a human-readable way.
- If the startup cache snapshot is empty, the app still shows the real Timeline chrome with an empty list and sync strip instead of staying on the standalone loading screen.
- First-run/full-resync startup progressively hydrates Timeline rows from cached IMAP batches, starting with the newest available batch, rather than waiting for every envelope scan to finish.
- The top sync strip uses stream language (`opening`, `syncing`, `reconciled`) rather than vague spinner-only wording.
- The sidebar folder tree is present as soon as the server folder list is available; it must not remain stuck on only `INBOX` and diagnostic entries while the active folder sync continues.

### TC-01a — Accidental exit protection

Press Ctrl+C once in Timeline, Compose, Calendar, and an overlay; Herald stays open and shows a caution-colored status message asking for Ctrl+C again within 3 seconds. Press Ctrl+C again within that window to exit. Wait longer than 3 seconds or press another key to cancel confirmation; a later Ctrl+C must start a new window. Browse quit shortcuts (including q) request confirmation, while q in text fields remains text. Check 220×50, 80×24, and the 50×15 minimum-size screen.

### TC-02 — Tab switching and hint updates

**Lane:** A, B
**Sizes:** all except `50x15`

**Steps:**
1. Press `F1`, `F2`, `F3`, and `F4` in a calendar-enabled demo session.
2. Capture after each switch.
3. In a non-text browse context, press `1`, `2`, and then `3`.
4. Repeat in a mail-only session with no calendar agenda backend.

**Expect:**
- `F1`/`1` open Timeline, `F2`/`2` open Contacts, `F3` remains a legacy Contacts alias, and `F4` opens Calendar only when Calendar is advertised.
- Plain `3` opens Calendar only when the title row advertises Calendar; otherwise it is not a top-level tab switcher outside quick-reply selection.
- `Herald` and tabs remain on one title row; no separate tab-bar row appears.
- Tab-specific layout appears.
- Key hints change with the tab and advertise `1-2: tabs` for mail-only sessions or `1-3: tabs` for calendar-enabled sessions.
- Key hints consistently include `?: help` when there is room or wrapped hint space.
- Browse-number aliases keep working but are not the primary tab hint.
- Compose is not shown as a top-level tab.
- No stale status fragments from previous tabs.
- Profile-owned tab shortcuts route through the keyboard command catalog: a Custom keymap that remaps `tab.timeline` and `tab.contacts` changes the title row, bottom hints, shortcut help, and actual tab switching together.

### TC-02A — Layout-independent physical-key shortcuts

**Lane:** A, D
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start in Timeline with the app in a browse context.
2. In a terminal with keyboard enhancement support, use a Latin non-US layout such as Swiss German QWERTZ and press printable keys that differ from US QWERTY, including `y`, `z`, and the layout's `?`.
3. In a terminal with keyboard enhancement support, use a non-Latin keyboard layout and press the physical keys advertised as `h`, `j`, `k`, `l`, `c`, `/`, and `?`.
4. In fallback mode or synthetic tests, send Cyrillic characters that correspond to advertised physical shortcut keys on a Russian keyboard: `р` for `h`, `о` for `j`, `л` for `k`, `д` for `l`, `с` for `c`, `.` for `/`, and `,` for `?`.
5. In fallback mode or synthetic tests, send direct Japanese kana layout characters that correspond to advertised physical shortcut keys: `く` for `h`, `ま` for `j`, `の` for `k`, `り` for `l`, `そ` for `c`, and `め` for `/`.
6. Open Timeline search with the layout's printable `/` or `?` keys, Cyrillic fallback `.`, or direct-kana fallback `め`, then type native query text such as `привет` or `まのり`.
7. Open Compose from Timeline with printable `c` or Cyrillic fallback lowercase `с`, type native body text, and then leave Compose with `Esc`.
8. Repeat the safe browse-key portion over SSH.

**Expect:**
- Latin non-US printable keys route by the actual associated text: CH-QWERTZ `y` and `z` are not swapped, and CH `?` opens shortcut help in browse contexts while remaining literal text in search and Compose.
- Non-Latin physical `h/j/k/l` positions navigate left/down/up/right where the active view has a meaningful target.
- Printable `c` opens Compose from Timeline while literal `c` stays text in editable fields.
- Printable `/` opens Timeline search and printable `?` opens shortcut help in browse contexts.
- The Cyrillic and direct-kana fallback aliases continue to behave the same way when `BaseCode` is unavailable and the terminal sends one committed character per keypress.
- Search and Compose text fields preserve the typed native characters instead of converting them to Latin shortcut names.
- Japanese romaji IME pre-edit is not treated as command input before the IME commits text; those sessions need terminal `BaseCode`/keyboard-enhancement support for true physical shortcuts while composing.
- SSH supports the fallback aliases everywhere it receives normal UTF-8 key messages; physical-key support depends on the SSH client and terminal reporting keyboard enhancements.

### TC-03 — Focus border exclusivity

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open Timeline.
2. `Tab` focus through sidebar, timeline, preview, and chat if visible.
3. Repeat in Cleanup and Contacts.

**Expect:**
- Exactly one panel shows active border at a time.
- Timeline border deactivates when sidebar or preview owns focus.
- Inactive panels remain readable but visually secondary.
- The Timeline bottom hint bar advertises `Tab` / `Shift+Tab` panel switching when navigation hints are visible.

### TC-04 — Row highlight consistency

**Lane:** A, B

**Sizes:** `220x50`, `80x24`

**Steps:**
1. Compare focused row in sidebar, timeline, cleanup list, cleanup detail list, contacts list, and attachment list.
2. Capture each.

**Expect:**
- Focused row styling uses one consistent visual language.
- Inactive selected rows use a subdued variant.
- Folder sidebar navigation skips non-selectable section headers or gives selectable section rows the same active/inactive highlight language.
- No list uses a conflicting selection pattern.

### TC-05 — Timeline preview geometry

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open Timeline.
2. Open preview with `Enter`.
3. Capture.
4. Toggle full-screen with `z`.
5. Close with `Esc`.

**Expect:**
- Timeline and preview panels have aligned top/bottom borders in split mode.
- Preview border is active only when preview has focus.
- Key hints reflect list mode vs preview mode correctly.
- When the split preview has focus, the bottom hint bar still exposes read/write message actions that work from preview focus: `r: sender`, `R: all`, `f: forward`, `d: delete`, `D: delete now`, and `a: archive`.

### TC-05C — Timeline reading-first row layout

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open Timeline with demo data and capture the list.
2. Confirm the focused row includes a sender, subject, local human date, and tag when width allows.
3. Select an email with an attachment and confirm the subject cell carries the attachment marker.
4. Open the split preview, then repeat the captures at `220x50` and `80x24`.
5. Resize to `50x15`, then back to `80x24`.

**Expect:**
- Timeline headers do not include `Size KB` or standalone `Att`.
- Attachment state appears next to the subject for single rows and collapsed threads that contain attachments.
- Sender and Subject remain the dominant columns; at `80x24` with preview open, optional `Tag` and then `When` may hide before Sender/Subject collapse.
- Dates use local human labels in the list and a full local human timestamp in the preview header.
- Header rows are visually distinct from body rows without breaking row selection styling.
- At `50x15`, the minimum-size guard appears instead of clipped row chrome, and resizing back restores a clean Timeline.

### TC-05D — Timeline grouping switch

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Timeline with demo data and confirm the Timeline frame starts with `Grouped by: Thread (G to change)`.
2. Press `G` once and capture the Timeline list.
3. Press `G` again and capture the Timeline list.
4. Press `G` a third time and capture the Timeline list.
5. In sender and domain modes, press `Enter` on a collapsed grouped row, then `Esc` or left arrow / `[` to return to normal browsing.
6. Open Compose from Timeline, type a literal `G` in an editable field, then cancel back to Timeline.
7. Resize to `50x15`, then back to `80x24`.

**Expect:**
- `G` rotates `Thread -> Sender -> Domain -> Thread` without switching tabs or opening chat/log/sidebar overlays.
- Sender and domain modes use Timeline row chrome: disclosure markers, message counts, newest dates, unread/star indicators, attachment state, and tags where width allows.
- Existing Timeline actions remain available in grouped modes: preview, expand/fold, select, delete/archive confirmation, reply/forward on highlighted message, search, help, logs, and chat.
- The Timeline frame top border shows `Grouped by: Thread/Sender/Domain (G to change)` for the active grouping mode.
- Status text reflects grouping changes and stays scoped to Timeline.
- Hints and shortcut help advertise `G: group` where Timeline browse shortcuts are valid.
- Literal `G` remains text in Compose and other editable fields.
- At `50x15`, the minimum-size guard appears instead of clipped grouping UI, and resizing back restores a clean Timeline.

### TC-05E — Timeline sorting modes

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Timeline with demo data and confirm the default `When ↓` order is newest-first.
2. Press `O` repeatedly and capture the visible order and active column header for `When ↑`, `Sender ↑`, `Sender ↓`, `Subject ↓`, `Subject ↑`, and back to `When ↓`.
3. Press `G` into sender and domain grouping, then repeat enough sort changes to prove grouped rows sort by sender/domain label, group count through the `Subject` header, and newest message date through `When`.
4. Click the `Sender`, `Subject`, and `When` headers. Click the active sorted header a second time to flip the direction.
5. Open Compose from Timeline, type a literal `O` in an editable field, then cancel back to Timeline.
6. Resize to `50x15`, then back to `80x24`.

**Expect:**
- `O` cycles `When ↓ -> When ↑ -> Sender ↑ -> Sender ↓ -> Count ↓ -> Count ↑ -> When ↓` without switching grouping modes.
- The active sorted column header shows `↑` or `↓`; `Subject` is the visible click target and indicator for count sorting because group counts appear as `[N]` in that cell.
- Clicking an unsorted supported header selects its default direction: `Sender ↑`, `Subject ↓`, or `When ↓`; clicking the active sorted header flips direction.
- Starred or pinned groups remain above unstarred groups, with sorting applied inside each bucket, and starred rows keep a high-contrast star marker plus subject emphasis at normal Timeline sizes.
- Sorting preserves message selections, expanded groups, and any open preview whenever the selected email remains visible.
- Hints and shortcut help advertise `O: sort` where Timeline browse shortcuts are valid.
- Literal `O` remains text in Compose, Timeline search, prompt, and editor fields.
- At `50x15`, the minimum-size guard appears instead of clipped sorting UI, and resizing back restores clean headers and rows.

### TC-05B — Timeline horizontal reading movement

**Lane:** A, B

**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Timeline with the sidebar visible and focus the Timeline list.
2. Press right arrow on a single-message row.
3. With that preview open and Timeline still focused, press right arrow or `]`.
4. Move to a collapsed thread row and press right arrow.
5. Focus the preview panel and press left arrow.
6. Move Timeline focus to an expanded thread parent row and press left arrow or `[`.
7. Move Timeline focus to a collapsed thread row or single-email row and press left arrow or `[`.
8. Expand a thread, move Timeline focus to the first visible message row inside it, and press `Enter`.
9. With no preview open, press left arrow or `[` from Timeline focus.
10. Focus the folder sidebar and press right arrow or `]`.
11. Open a preview with multiple attachments, focus the preview panel, and press `[` / `]`.
12. Press `U` from a previewed message, then repeat in a virtual read-only Timeline view such as `All Mail only`.
13. Open an unread message preview, move to another message before 2 seconds elapse, and refresh or inspect row state; then open an unread message and leave the loaded preview open for 2-3 seconds.

**Expect:**
- Right arrow and `]` open the split preview without moving focus out of the Timeline list when no preview is open.
- With a preview already open, right arrow and `]` from Timeline focus move focus into the preview without changing the previewed message.
- Collapsed thread rows preview the newest thread message and do not unfold.
- `Enter` on the first concrete message row inside an expanded thread opens that message preview instead of folding the thread.
- Left arrow from preview focus moves focus back to the Timeline list without closing the preview.
- Left arrow and `[` from Timeline focus fold an expanded thread parent row before moving focus farther left.
- Left arrow and `[` from Timeline focus close an open preview and focus folders when the current row is a single email or collapsed thread.
- With no preview open, left arrow and `[` show and focus the folder sidebar when the terminal can render it.
- Right arrow and `]` from folder focus return focus to the Timeline list.
- When preview focus is active and the email has multiple attachments, brackets navigate attachments instead of closing/opening panes.
- `U` marks the current previewed or focused Timeline message unread, updates the unread dot immediately, and is blocked in read-only diagnostic views.
- Automatic read marking is dwell-based: quick scrolling away before the timeout keeps the first message unread, while leaving the same loaded preview open for 2-3 seconds marks that message read.
- At `50x15`, the minimum-size guard appears instead of clipped horizontal-navigation UI.

### TC-05A — Timeline bulk selection for delete and archive

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Timeline.
2. Press `space` on a single-message row.
3. Move to a collapsed thread row and press `space`.
4. Where the terminal reports shifted arrows, press `Shift+Down` and `Shift+Up` from the Timeline list to toggle rows into and out of the selected range.
5. Press `V`, then `j` / `k`, then `V` to verify fallback range selection toggles rows without shifted arrows.
6. Press `D`, confirm the prompt copy references selected messages, then cancel with `Esc`.
7. Press `e`, confirm archive prompt copy references selected non-draft messages, then cancel with `Esc`.
8. Expand a thread with `Enter`, select one child row with `space`, resize through the required sizes, and capture.
9. With no preview, search, or confirmation open, press `Esc` after selecting messages and confirm the full Timeline selection clears.
10. Select a virtual read-only Timeline view such as `All Mail only` and try `space`, `Shift+Down`, `V`, `D`, and `e`.

**Expect:**
- Timeline rows include a leading `✓` selection column.
- Selected individual rows show `✓`; collapsed thread rows show checked or partial state based on represented messages.
- Status text shows `N messages selected` only on Timeline and does not leak into Cleanup or Contacts.
- Hints advertise `space: select`, `V: toggle`, `Esc: clear`, and shifted-arrow toggle selection where space allows.
- Shifted-arrow range selection stops when plain `j/k` or arrows are used; the selected set remains selected and normal navigation resumes.
- Fallback `V` range mode stays active until `V` finishes it or `Esc` clears the selection; its hints show `j/k: toggle range`, `V: done`, `Esc: clear`, `d: delete selected`, `D: delete now`, and `a: archive selected`.
- `Esc` first unwinds local Timeline preview, search, confirmation, and text-entry state; when none of those are open and messages are selected, it clears the full Timeline selection.
- `d`, `D`, `Backspace`, `Shift+Backspace`, and `e` use the selected message set instead of the current cursor row while any Timeline messages are selected; lowercase/delete-Backspace paths prompt, uppercase/Shift+Backspace paths delete immediately.
- Read-only diagnostic views do not allow selection or destructive actions.
- At `50x15`, the minimum-size guard appears instead of clipped selection UI.

### TC-06 — Sidebar focus behavior

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Focus sidebar with `Tab`.
2. Navigate with `j/k`.
3. Expand/collapse with `space`.
4. Open folder with `Enter`.

**Expect:**
- Sidebar row focus matches canonical row style.
- The selected folder remains visibly selected after focus leaves the sidebar.

### TC-07 — Global AI status chip

**Lane:** A, B, C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start with AI configured and idle.
2. Trigger background embedding or enrichment.
3. Trigger quick reply while background AI is active.
4. Trigger semantic search while local AI is busy.
5. Repeat once with Ollama unavailable or an embedding model missing.

**Expect:**
- Status bar shows a compact `AI: ...` chip whenever AI is configured.
- Idle state reads `AI: idle`.
- Background-only work reads `AI: embedding`.
- When quick reply or semantic search is queued behind a running background call, the chip prefers the interactive intent over background progress.
- Degraded states read `AI: unavailable` or `AI: deferred`, not only log spam.

### TC-08 — Interactive-first local AI scheduling

**Lane:** C
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start live Herald with Ollama configured.
2. Allow background embedding or contact enrichment to begin.
3. Trigger quick reply from Timeline.
4. Trigger semantic search after that.
5. Watch status bar, logs, and UI responsiveness.

**Expect:**
- Quick reply and semantic search may wait for at most one already-running local call.
- After that call completes, queued interactive work runs before any queued background work.
- No additional background local-AI task starts while interactive work is queued or running.
- The UI remains navigable throughout.

### TC-09 — Background batch dedupe

**Lane:** B, C  
**Sizes:** `220x50`

**Steps:**
1. Load Timeline in a folder with unembedded mail and contacts needing enrichment.
2. Switch away and back to Timeline repeatedly.
3. Refresh while background embedding is still progressing.

**Expect:**
- Herald does not create duplicate background embedding bursts for the same folder.
- Herald does not create duplicate contact-enrichment bursts while one is already running or queued.
- Logs stay bounded and do not show a storm of repeated duplicate background launches.

### TC-10 — Fail-open backlog behavior

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Create a local-AI backlog by letting background semantic work run.
2. Trigger additional background-producing actions such as folder reloads or enrichment.
3. Keep navigating the UI and open at least one interactive AI action.

**Expect:**
- Low-priority work is deferred or coalesced instead of opening a connection burst.
- The status chip can show `AI: deferred`.
- Browser and unrelated network activity on the machine remain usable.
- Herald does not wedge the terminal or chat/quick-reply flows.

### TC-11 — Compose AI assistant success and degrade

**Lane:** C  
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open Timeline and press `c` to open Compose with a non-empty draft body.
2. Confirm the AI command bar is visible by default between the message headers and body without narrowing the body editor.
3. Confirm the bar is one compact row with Translate, Style, quick actions, Undo, and an inline `Ask:` input.
4. Open the Translate dropdown with `Ctrl+T` and choose a language option.
5. Open the Style dropdown with `Ctrl+Y` and choose a style option.
6. Trigger typo-fix with `Ctrl+F`, shorten with `Ctrl+N`, and expand with `Ctrl+E` from the AI bar.
7. Press `Ctrl+K`, type a custom freeform instruction such as `make this warmer and translate it to Spanish`, then press `Enter`.
8. Wait for a suggestion or bounded failure.
9. Confirm the suggestion replaces the main body editor instead of appearing below it, and that prompt scaffolding such as `Current draft:` or model context explanations are not inserted into the suggestion text.
10. Confirm the Changes box shows inline word-level changes, not whole-line delete/add blocks, and the action hints sit directly below the Changes box without a large empty gap.
11. Press `Tab` to compare the original draft, then `Tab` again to return to the suggestion.
12. Edit the suggestion once, then press `Ctrl+Enter` to accept it into the compose body. Replace a word before accepting. Confirm Changes includes the exact addition and a readable struck-through deletion in both Sonokai Signal and Solar Paper.
13. Confirm the AI command bar remains usable after accept by triggering another quick action such as `Ctrl+F`.
14. Press `Ctrl+Z` and confirm the previous body is restored.
15. Repeat once with AI unavailable, misconfigured, or using an invalid model.

**Expect:**
- The AI command bar is open by default without pushing the compose chrome off-screen or narrowing the body editor.
- The freeform instruction input is inline with the toolbar controls, not a separate `Ask:` row.
- Success path shows loading state, a bounded diff/change strip, and an editable suggestion in the main editor slot.
- AI review shows only the rewritten body in the suggestion editor; request context and `Current draft:` prompt echoes are stripped before display.
- The Changes box uses readable word-level highlighting with changed tokens separated clearly, and does not advertise unsupported change paging controls.
- The original body editor is hidden during AI review; the original draft is reachable with `Tab`, and the AI suggestion is reachable by pressing `Tab` again.
- Quick actions include typo-fix, translation dropdown, style dropdown, and length adjustments.
- Translate and Style actions use visible dropdown menus in the AI bar.
- Freeform instructions behave like a chat-style writing request over the current draft and produce an editable rewrite.
- `Ctrl+Enter` copies the accepted suggestion into the compose body, closes review mode, and leaves the AI command bar available for another action.
- `Ctrl+Z` restores the body from before the accepted rewrite.
- With AI unavailable, the default bar shows an `AI disabled` warning and does not advertise active rewrite controls.
- If the AI provider declines a rewrite or translation request, Herald shows a concise Compose status warning and does not place the refusal text in the editable suggestion area.
- Narrow sizes degrade cleanly without broken borders or hidden compose inputs.
- Failure path stays responsive and shows concise bounded feedback in compose status instead of panicking or flooding logs.

### TC-11A — Compose CC/BCC collapse and reveal

**Lane:** C
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open Timeline and press `c` to open a blank Compose screen.
2. Confirm empty CC and BCC rows are hidden and the header advertises `Ctrl+Alt+C` and `Ctrl+Alt+B`.
3. Press `Tab` repeatedly and confirm focus cycles through To, Subject, Body without stopping on hidden CC/BCC.
4. Press `Ctrl+Alt+C`, type a CC address, then press `Ctrl+Alt+B` and type a BCC address.
5. Confirm CC/BCC rows stay visible once non-empty, contact autocomplete still opens in those fields, and `Tab` includes visible CC/BCC fields.
6. Open or restore a draft/reply that already has CC and confirm the CC row is visible without pressing the hotkey.
7. At 80×24 type `ma` in each address field. Use Down past the first page where available. Verify a full address is visible before accepting it. Shrink the terminal or switch fields during a lookup and confirm no hidden or obsolete match is inserted.
8. Reply to Welcome with five lines, then repeat when forwarding with files. Toggle Markdown preview and resize twice through 220×50, 80×24, 50×15 and back. Verify the active line, original message, attachments and footer recover.

**Expect:**
- Empty CC/BCC no longer consume vertical space.
- `Ctrl+Alt+C` and `Ctrl+Alt+B` reveal and focus their fields without interfering with `Ctrl+C` quit or plain text entry.
- Non-empty CC/BCC preserve existing send, draft-save, draft-restore, and autocomplete behavior.
- At `50x15`, the minimum-size guard is acceptable; returning to larger sizes restores the composed layout cleanly.

### TC-11B — Compose external editor handoff

**Lane:** C
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Launch Herald in demo mode with `EDITOR` or `VISUAL` set to a terminal editor command.
2. Open Timeline and press `c` to open a blank Compose screen.
3. Confirm the bottom hint bar advertises `Ctrl+X` for the external editor.
4. Type a short body, press `Ctrl+X`, edit the temporary buffer in the external editor, save, and exit.
5. Confirm Compose restores with the edited body text, the Body field focused, and the draft still available for preview, attachment, or send.
6. Repeat once from a reply or forward Compose screen that has preserved original-message context.

**Expect:**
- Herald temporarily releases the TUI, opens the configured `$VISUAL` or `$EDITOR`, then restores the TUI after the editor exits.
- The edited buffer replaces only the Compose body/top note; To, CC, BCC, Subject, attachments, and preserved original-message context remain unchanged.
- If the editor command fails, Compose keeps the previous body and shows a bounded error in the Compose status line.

### TC-12 — Compose AI subject hint accept and dismiss

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open Timeline and press `c` for a non-empty draft body, or press `R` from a Timeline message for reply context.
2. Press `Ctrl+J` to request a subject suggestion.
3. Capture the hint line when it appears.
4. Press `Tab` to accept the suggestion.
5. Trigger another suggestion and press `Esc` to dismiss it.
6. Repeat once with AI unavailable or no valid draft context.

**Expect:**
- A subject-hint line appears below the Subject field with visible accept/dismiss guidance.
- `Tab` accepts the hint only while the hint is visible and does not advance focus first.
- `Esc` dismisses the hint cleanly without disturbing the rest of the compose state.
- Missing draft context or unavailable AI produces bounded feedback such as `Write something first` or `No AI backend configured`.

### TC-13 — Stale status leakage across tabs

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. In Cleanup, select rows and messages.
2. Switch to Timeline and Contacts.
3. Open preview and capture.

**Expect:**
- Cleanup selection counts do not appear in Timeline or Contacts.
- Tab-local status fragments stay tab-local.

### TC-14 — Compose and Contacts chrome sanity

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open Timeline, press `c` to open Compose, and cycle focus through fields and preview.
2. Open Contacts in demo mode at 80×24 and 220×50. Press Enter on Northstar Cloud, Tab, Down, Enter, Esc. Repeat with F6 and Right, then try Shift+Tab and Left to return to the list.
3. Check a person with no recent mail and a long history. Press Esc to close details, then try ? from the list and / followed by ? in search. Repeat with custom pane and search bindings.
4. Capture each state.

**Expect:**
- Exactly one focused region looks active.
- Northstar stays selected when moving to the second email. Enter previews Budget forecast update, and Esc returns to the selected email. Closing the detail preserves the person and any confirmed search.
- The active recent email remains visible while scrolling. An empty history shows a completed empty state. The list advertises ? only for Help, and the search prompt explains semantic mode.
- List and detail borders are closed.
- Blank Compose fills the terminal height with no empty rows below the bottom key hints.
- Key hints match the focused region.

### TC-14A — Profile-aware command layer and text-entry safety

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open Timeline and press `Ctrl+N` to open Compose, then repeat with legacy `c`.
2. Type `q123?/` into the focused address field, then tab to the body and type `q123?/` again.
3. Type at least one macOS Option-generated character such as `™` or `¬` where available.
4. Press `Esc`, confirm Timeline returns, then verify `1` and `2` switch Timeline/Contacts in browse contexts, while `3` switches Calendar only when Calendar is advertised; repeat with `Alt+1`, `Alt+2`, and `Alt+3` where the terminal reports Alt-number keys.
5. Return to Timeline and confirm `F1`, `F2`, and `F3` remain legacy mail tab aliases; `F4` opens Calendar only when Calendar is advertised.
6. Open Timeline search with `/`, type `q?/` into the query, and press `Ctrl+C` only after confirming the query text is editable.
7. Open Settings with `S`, choose each keyboard profile (Default, Vim, Emacs, Custom), verify the Custom Keymap path field appears only when Custom YAML is selected, and verify invalid custom keymap paths or unknown command IDs are reported without replacing the active working map.
8. Use a Custom keymap that extends Default with no `fields.compose.default_mode`, then another that sets `fields.compose.default_mode: normal`.

**Expect:**
- Plain `q`, digits, `?`, `/`, and Option-generated text remain in Compose text fields and do not quit, search, or switch tabs.
- `Esc` from Compose returns to the Timeline state that opened it after local Compose transient state is dismissed.
- `1/2` are the advertised mail tab keys in browse contexts; `3` joins the advertised tab keys only when Calendar is available, and `F1/F2/F3` remain supported as legacy mail aliases.
- Compose and browse hints use the active keyboard profile's resolved catalog instead of hand-written shortcut strings, and Default bottom hints show preferred keys without listing legacy aliases.
- A Custom keymap that remaps tab switching, Compose, reply, forward, archive, delete, re-classify, sidebar, logs, or chat shows the remapped primary keys in the bottom hint bar, title-row tabs, and `?` shortcut help.
- Timeline `Ctrl+N` opens blank Compose, with `c` still accepted as a legacy alias; `r` and `Ctrl+R` reply sender-only in Timeline while refresh is advertised on `Alt+R`; `Ctrl+R` remains a refresh fallback only outside Timeline mail contexts; `R` and `Ctrl+Shift+R` reply all; `Ctrl+F` forwards; `a` and `e` archive immediately without a confirmation prompt; `u` opens unsubscribe confirmation in loaded previews with `List-Unsubscribe`; `U` unsubscribes that loaded preview immediately but continues to mark unread elsewhere; `H` hides future mail immediately; `Alt+A` opens the account switcher; `T` re-classifies; `L` opens logs; `B` toggles the sidebar/folder browser; chat remains reachable through the advertised chat command without stealing text.
- Timeline search treats plain `q` as query text while `Ctrl+C` remains the universal quit path.
- Settings shows the Custom Keymap path field only for Custom YAML, while persisting `keyboard.profile` and any configured `keyboard.custom_keymap` without losing unrelated config fields.
- Custom keymaps that extend Default keep Compose insert-first until `fields.compose.default_mode` opts into a modal field mode.

### TC-14G — Vim profile field modes and visual selection

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Set `keyboard.profile: vim`, launch demo mode, and open Compose.
2. Confirm the body field starts in normal mode when the Vim profile is active.
3. Press `i`, type text, press Escape, then press `A`, type more text, and press Escape.
4. Use `h/j/k/l` in normal mode to move within the body without inserting characters.
5. Press `v`, extend the selection, and copy with `y`.
6. Repeat the safe text-entry check in the prompt editor and Settings text fields.

**Expect:**
- The status/hint chrome shows `NORMAL`, `INSERT`, or `VISUAL` only when a modal field owns focus.
- Visual mode shows a visible anchor/cursor/highlight and does not appear as a dead mode.
- Prompt editor and Settings text fields preserve literal printable input unless their active field mode owns a Vim command.

### TC-14I — Preview mouse text selection

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode, open a Timeline split preview whose loaded body exposes `From:`, `To:`, `Cc:`, `Date:`, `Subj:`, `Tags:`, and `Actions:` rows.
2. Drag with the mouse across visible preview header text, including at least one email address, then press `y`.
3. Drag from a visible header row into body text, then press `y`.
4. Press `z`, repeat the same drag/copy checks in full-screen preview, then exit full-screen.
5. Open Contacts, open a contact detail, then open a recent email inline and repeat visible header/body drag selection and `y` copy.
6. Press `Esc` after a selection and confirm it clears the selection before closing the preview surface.
7. Repeat at `50x15`, confirm the minimum-size guard appears, then resize larger and repeat one selection.

**Expect:**
- Drag selection highlights visible rendered text in read-only preview content without requiring terminal-native mouse-capture release.
- Selected ranges can include visible header rows, email addresses, and body rows; hidden, truncated, or off-screen content is not copied.
- `y` copies the highlighted range, `yy` copies the current visible/selectable row where supported, and `Y` copies all visible/selectable preview text where supported.
- Preview wheel scrolling, Timeline visual mode, Contacts navigation, Contacts search typing, Compose typing, and `m` mouse-capture release/restore remain intact.
- At `50x15`, the minimum-size guard appears and recovery restores normal selectable previews.

### TC-14H — Modifier-aware key hint layers

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Timeline in demo mode and capture the default bottom hint bar.
2. In a terminal that reports key event types, press and hold Shift, then capture the bottom hint bar before releasing it.
3. Press `Shift+Down` from the Timeline list, capture the momentary Shift hint layer, then press a plain navigation key and confirm default hints return.
4. Press and hold Ctrl in a supported terminal, then capture the bottom hint bar; in unsupported terminals, press an existing Ctrl chord such as `Ctrl+D` or `Ctrl+R` and capture the short-lived fallback layer.
5. Press and hold Alt in a supported terminal, then capture the bottom hint bar; if the current context has no Alt-owned actions, confirm the default hints remain visible with a compact no-Alt-actions notice.
6. Repeat the same checks from Timeline preview, Cleanup summary, and Compose.
7. Open Compose, Timeline search, and a prompt/editor surface, type printable text including `?`, `/`, and an Option-generated character where available, and confirm no modifier hint state steals the text.
8. Open a delete or archive confirmation, press `?`, then return and confirm `y` remains the only confirming action while `Esc` cancels.

**Expect:**
- Modifier hint layers are presentation-only and never add a new shortcut.
- Default hints still include primary actions and `?: help` in browse contexts where help is available.
- The Shift layer advertises only existing shifted/uppercase actions valid for the current state, including `U` as unsubscribe-now only when the loaded Timeline preview exposes `List-Unsubscribe` and as unread elsewhere.
- The Ctrl layer advertises only existing Ctrl actions valid for the current state.
- The Alt layer advertises existing Alt actions where present, or a compact no-Alt-actions note without hiding primary default actions.
- Multiple active modifiers prefer Ctrl, then Alt, then Shift.
- At `50x15`, the minimum-size guard still appears and recovers cleanly when resized larger.

### TC-14B — Demo Compose send is offline

**Lane:** A
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start `/tmp/herald --demo` with no SMTP credentials configured.
2. Open Timeline, press `c`, then fill To, Subject, and Body.
3. Press `Ctrl+S` and capture the resulting status line.
4. Repeat at `80x24`.

**Expect:**
- Demo mode shows `Message sent!` after `Ctrl+S`.
- Demo mode does not show `Send failed` or require `smtp.host`.
- The success status remains visible and readable at `80x24`.

### TC-14C — Preserved HTML reply and forward compose

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open a Timeline message that has an HTML body, inline image, and attachment.
2. Press `R` and confirm Compose opens as a top-note editor with a read-only `Original message` pane rather than pasting the original body into the textarea.
3. Press `Ctrl+O` repeatedly and confirm the preservation mode cycles through Safe, Fidelity, and Privacy.
4. Press `Esc` to return to Timeline, press `f`, and confirm Compose shows separate `Response` and `Original message` regions.
5. Confirm forwarded attachments appear below Compose as included original attachments.
6. Focus the forwarded attachment list, move with `j`/`k`, press `x` to mark one attachment removed, then press `x` again to include it.
7. Repeat at `80x24` and confirm the response/original split and summary remain readable without overflow.

**Expect:**
- Replies and forwards show a concise preserved-content summary with mode, original HTML status, inline image count, and forwarded attachment count.
- The body textarea contains only the user's new note, not the converted original message.
- Reply Compose labels the editable top note as `Response` and shows a read-only `Original message` preview rendered from preserved original content.
- Forward Compose labels the editable top note as `Response` and shows a read-only `Original message` preview rendered from preserved original content.
- When the original-message pane has focus, `j`/`k` or arrow keys scroll the source without changing the editable response.
- The forwarded attachment focused row uses the same active focus color language as other navigable lists.
- Reply sends preserve the original HTML quote and threading headers.
- Forward sends preserve original HTML, preserve referenced inline images, include original attachments by default, and omit attachments toggled off with `x`.
- Missing HTML falls back to escaped plain-text quote without blocking send.

### TC-14D — Compose attachment path autocomplete

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Create a temp directory with two files that share a prefix, one subdirectory, one filename containing a space, and one dotfile.
2. Open Timeline, press `c` to open Compose, press `Ctrl+A`, type the temp path plus the shared file prefix, and press `Tab`.
3. Press `Tab` again when the common prefix is exhausted.
4. Cycle suggestions with `Tab`, `Shift+Tab`, `up`, and `down`.
5. Select a directory and press `Enter`, then select a file and press `Enter`.
6. Repeat the prompt and press `Esc` to cancel.

**Expect:**
- First `Tab` completes a unique match or longest common prefix.
- Repeated `Tab` shows a compact suggestion list only when multiple matches remain.
- Suggestions list directories before files, appends `/` to directories, and hides dotfiles until the typed segment starts with `.`.
- Selecting a directory keeps the prompt open with a trailing `/`.
- Selecting a file stages exactly that attachment and closes the prompt.
- Paths with spaces are inserted literally.
- At `50x15`, the minimum-size guard appears and the Compose view recovers cleanly when resized back to `80x24`.

### TC-14E — Timeline draft edit workflow

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Open Timeline and find a thread with at least one draft message.
3. Confirm the collapsed thread row marks the draft count as `Draft` or `Draft N`.
4. Expand the thread and confirm the individual reply draft row is marked `Draft reply` without using the classification Tag column.
5. Open the draft preview and capture the header plus the thread context above the body.
6. Press `Ctrl+S` from the draft preview, confirm the send prompt, and confirm the draft is removed only after send success.
7. Repeat from a draft row without opening Compose.
8. Press `E` from the draft row or preview.
9. Confirm Compose opens with the draft recipients, subject, and body restored.
10. Send the message in demo mode and press `Esc` to return to Timeline.
11. Repeat at `80x24`; at `50x15`, confirm the minimum-size guard or compact layout does not render overlapping draft labels.

**Expect:**
- Draft state is visible in both Timeline thread rows and individual message rows, including rows that are also marked as replies.
- Reply drafts show `Draft reply` in Timeline and preview state text.
- Draft reply preview shows compact thread context with the other visible messages in the conversation before the draft body.
- Preview header shows `State: Draft - E edit draft - Ctrl+S send` for plain drafts or `State: Draft reply - E edit draft - Ctrl+S send` for reply drafts.
- Draft preview/list hints prioritize `E: edit draft`, `Ctrl+S: send draft`, `d: discard draft`, and `D: delete now`.
- `E` opens Compose from a highlighted draft, from draft preview focus, and from a collapsed thread that contains a draft.
- `Ctrl+S` sends a highlighted draft, draft preview, or collapsed thread draft without switching to Compose.
- Sending deletes the source draft only after send success; autosave replacement never deletes the previous draft before the new save succeeds.

### TC-14F — Compose signatures

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Configure `compose.signature.text` with a multiline signature that starts with `-- ` and start Herald.
2. Open Timeline and press `c` to open blank Compose.
3. Return to Timeline, open a reply with `r`, and open a forward with `f`.
4. Open the quick-reply picker from a preview, choose a reply, and inspect the Compose body.
5. Open an existing draft with `E`.
6. Open Settings with `S`, find `Email Signature`, edit it, save, and open a new Compose screen.
7. Repeat the Compose and Settings captures at `80x24`; at `50x15`, confirm the minimum-size guard or compact recovery behavior.

**Expect:**
- Blank Compose, reply Compose, forward Compose, and quick replies visibly include the configured signature in the editable body with two empty lines before the signature.
- Blank Compose, reply Compose, forward Compose, and quick replies start the body cursor at the first editable line above the inserted signature so typing begins above it.
- Reply and forward signatures stay in the editable top-note body and do not alter the read-only original-message pane.
- Existing draft edits restore the saved body exactly and do not append another configured signature.
- Opening and leaving a blank Compose screen containing only the automatic signature does not create a draft.
- Settings exposes the multiline `Email Signature` field, explains the `-- ` delimiter, normalizes a bare `--` delimiter on save, and saves future Compose openings without mutating the currently open draft.
- Timeline preview renders the signature delimiter and following signature text as separate lines, preserving the delimiter's trailing space.
- Reopening Compose does not duplicate a signature when the body already ends with the configured signature.

### TC-15 — Narrow screen behavior

**Lane:** A, B
**Sizes:** `80x24`, `50x15`

**Steps:**
1. Resize the session to `80x24`.
2. Open Timeline, Timeline-launched Compose, Cleanup, Contacts.
3. Resize to `50x15`.
4. Capture all screens.

**Expect:**
- `80x24` remains readable with no overflow, replacement glyphs, or broken borders.
- Optional panels degrade before borders break.
- `50x15` shows a complete actionable minimum-size message with exact required dimensions.

### TC-16 — Timeline search and clear

**Lane:** A, B, C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. In Timeline press `/`.
2. Type a query slowly, then type another quickly.
3. Press `Enter` and move into the result list.
4. Open a result with `Enter`.
5. Use a preview action such as quick reply or full-screen.
6. Press `Esc` repeatedly to unwind.
7. Repeat with a query that returns no matches.
8. Repeat and use `Ctrl+I` from the search input.
9. Repeat with `/`, type `? infrastructure budget risk`, press `Enter`, and open a semantic result.

**Expect:**
- Search state is visible.
- Results do not fire on every keystroke; search waits briefly before running.
- `Enter` from search input moves into result navigation when results exist.
- Results are navigable.
- Preview opened from search behaves like normal Timeline preview.
- Default Timeline search merges keyword and semantic results when embeddings are available.
- Semantic search remains available from search input with a leading `? query` prefix; plain `?` opens shortcut help instead.
- Exact keyword matches remain predictable and appear before semantic-only tail results.
- Duplicate emails from the keyword and semantic legs appear only once.
- No-match case gives a clear fallback hint.
- `Esc` unwinds in order: preview → results → input → original timeline state.
- The original cursor position and thread expansion state are restored after the final `Esc`.
- Timeline search does not advertise or use `Ctrl+S`.

### TC-16A — Timeline cross-participant reply threads

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Open Timeline and select a thread that contains a reply between `demo@demo.local` and another participant.
3. Confirm the collapsed row shows a `▸` disclosure marker and multiple participants, including `me`.
4. Press `Enter` to expand the thread.
5. Confirm the expanded root row shows a `▾` disclosure marker.
6. Move through the expanded rows.
7. In the virtual mail lab or live config, reply to an Inbox message, wait for send success, then refresh the active Inbox folder.
8. Reopen the original Inbox thread and inspect any unrelated Sent message with the same normalized subject.

**Expect:**
- Messages with the same normalized subject appear as one thread even when participants differ.
- Sent replies linked by provider thread ID, `In-Reply-To`, or `References` appear inline in the original active-folder thread after refresh.
- Unrelated Sent messages with the same normalized subject but no provider/RFC thread metadata link do not appear in the active-folder thread.
- Inline Sent reply rows keep their real Sent folder/source identity for preview and message actions.
- The collapsed sender cell starts with `▸` after unread/star indicators and shows the newest unique participants rather than only the newest sender.
- The expanded root sender cell starts with `▾` after unread/star indicators.
- Rows whose subject starts with a reply prefix show a visible `↩` reply marker at the beginning of the sender cell; an expanded reply root shows `▾ ↩`.
- Non-reply child rows still use the existing `↳` indentation marker.

### TC-16B — Multi-recipient preview headers and reply-all

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Open Timeline and select the Cobalt Works reply thread.
3. Open the message preview for a Cobalt Works message whose loaded body has multiple `To` recipients and a `Cc` recipient.
4. Confirm the split preview header shows `From:`, `To:`, `Cc:`, `Date:`, `Subj:`, `Tags:`, and `Actions:` in that order when recipients exist.
5. Press `z` and confirm the full-screen preview shows the same loaded `To:` and `Cc:` recipient headers without showing `Bcc:`.
6. Press `r` from the message and confirm Compose opens as reply-all with the sender plus non-self `To` and `Cc` participants filled.
7. Return to Timeline, press `R` from the same message, and confirm Compose addresses only the original sender.

**Expect:**
- Demo fixtures include at least one Cobalt Works message with more than one `To` recipient and at least one visible `Cc` recipient.
- Split and full-screen preview headers show loaded `To:` and `Cc:` lines only after the body is loaded and only when those headers are non-empty.
- Preview headers never show `Bcc:`.
- Reply-all filters the current account and duplicate addresses while preserving sender, other primary recipients, and copied participants.
- Sender-only reply remains sender-only.
- At `50x15`, Herald shows the minimum-size guard and recovers when resized larger.

### TC-17 — Preview unwind order

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open Timeline preview.
2. Enter full-screen.
3. Open visual mode if available.
4. Press `Esc` repeatedly.

**Expect:**
- `Esc` closes the nearest transient state first.
- Visual mode exits before full-screen.
- Full-screen exits before preview.
- Preview exits before broader tab state changes.

### TC-17A — Preview cursor selection and rich copy

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open the Timeline preview for `Step 4: Select text from an email`, press `v`, and move the visible cursor with `h/j/k/l` plus arrow keys before selecting anything.
2. Press `v` again to anchor selection at the current cursor, then move with `h/j/k/l` plus arrow keys.
3. Confirm cursor-only movement does not highlight from the top of the preview, the anchored range highlights only after the second `v`, and vertical movement preserves the preferred column while scrolling.
4. Press `yy`, then reopen cursor mode, press `v` to start selection, and press `y`; confirm the status indicates a copied line or selected range without closing the preview.
5. Press `Y`; confirm the whole preview text is copied without changing the selected Timeline row.
6. Repeat cursor selection in Timeline full-screen preview, Contacts inline preview, and the Compose original-message pane for a reply or forward.
7. On an inline image row, press `y`; confirm macOS+cgo builds copy image bytes, while fallback builds save a temp image and copy/report that path.
8. Type literal `v`, `y`, `h`, `j`, `k`, `l`, arrow keys, and printable punctuation in Compose body, search, Settings, prompt editor, and rule editor text-entry fields.

**Expect:**
- Read-only preview cursor mode has a visible cursor without an accidental range; selection highlight starts only from the cursor position where the second `v` was pressed.
- Existing `m` mouse-selection mode still releases/restores mouse capture, and `Esc` exits selection before closing the enclosing preview state.
- `yy`, `y`, and `Y` keep their existing copy meanings while gaining exact row/range behavior from the visible cursor.
- Plain-text clipboard payloads are exact and ANSI-free; HTML-derived selections include rich HTML where supported; image-copy fallback is explicit and bounded.
- Preview-selection shortcuts do not fire from editable text-entry surfaces.

### TC-17B — macOS preview print chooser

**Lane:** A, G
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode on macOS and open a loaded Timeline split preview for `Example: Rich HTML rendering showcase`.
2. Press `p`, confirm the compact chooser offers `1 Original Visual`, `2 Markdown Swiss`, `3 Markdown GitHub`, `4 Markdown Manuscript`, `5 Markdown Academic`, and `Esc cancel`.
3. Press `Esc`, confirm the chooser closes without changing the selected message, scroll offset, preview copy mode, or remote-image reveal state.
4. Reopen the chooser, press `1`, and verify the standard macOS print dialog opens for the original visual document; cancel the dialog.
5. Reopen the chooser, press each Markdown theme key (`2` through `5`) and verify the standard macOS print dialog opens for the rendered Markdown document with the selected theme; cancel each dialog.
6. Repeat chooser open/cancel in Timeline full-screen preview and Contacts inline preview.
7. In an SSH session or unsupported build, press `p` from a loaded preview and confirm Herald reports printing is unsupported instead of opening host-local UI.
8. Type literal `p` in Compose body, Timeline search, Contacts search, Settings fields, prompt editor, and rule editor fields.

**Expect:**
- The chooser appears only when a read-only preview body is loaded and remains discoverable through `?` help and bottom hints when room allows.
- Original Visual mode uses sender HTML/plain content; Rendered Markdown modes use Herald's Markdown-derived reading representation with the selected print theme.
- Remote image URLs are not fetched by printing, and remote `<img src=http...>` resources are not emitted into the printable document.
- Local CID inline images with bytes can appear in Original Visual and Rendered Markdown printable documents as embedded data URIs.
- Markdown image syntax from remote-image newsletters, including the demo v0.5 newsletter, appears as blocked-image placeholders with sanitized source links rather than empty image tags or remote loads.
- Non-macOS, non-cgo, and SSH surfaces return bounded unsupported status without mutating preview or mailbox state.
- `p` remains literal text in editable text-entry surfaces.

### TC-18 — Logs and chat resilience

**Lane:** A, B, C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Toggle chat with `g`.
2. Toggle logs with `L`.
3. Cycle focus while both are present where allowed.

**Expect:**
- Focus normalization stays correct.
- Borders remain exclusive.
- Key hints match the visible/focused overlay.
- Logs can be opened while visible startup data is already on screen and the active folder is still syncing.

### TC-18A — Context-sensitive shortcut help overlay

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Press `?` from Timeline list, Timeline preview, Cleanup summary, Cleanup preview, Contacts list, chat, logs, and a confirmation prompt.
2. Scroll the help overlay with `j/k` or arrow keys when content is taller than the viewport.
3. Close the overlay with `Esc`, `?`, and `q` in separate passes.
4. In editable Compose fields, type `?` in To, Subject, Body, attachment path, and AI prompt inputs.
5. In Contacts, press `/`, type `? budget risk`, and confirm semantic results still work through the search input.

**Expect:**
- Plain `?` opens shortcut help, not semantic search, in Herald-owned browse and non-text contexts.
- Editable Compose fields preserve literal `?` as message text or path/prompt text and do not open shortcut help.
- At `220x50`, shortcut help appears as a compact centered modal over the current view, not a full-screen replacement.
- At `80x24`, shortcut help shrinks to fit without horizontal overflow.
- The overlay title names the current context and the body lists global, tab, pane, overlay, and mode-specific shortcuts.
- Compose key hints do not advertise `?: help` while editing text, and preservation mode still lists `Ctrl+O` only when reply/forward context exists.
- Overlay scroll state is bounded and resets when reopened from a different context.
- Closing help returns to the same tab/pane/overlay state without triggering the underlying key action.

### TC-18B — Settings compact overlay

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. From Timeline, press `S` to open settings.
2. Repeat from Compose, Cleanup, and Contacts to confirm the current screen remains visible behind the panel.
3. At `220x50`, capture the settings menu, confirm it lists `Accounts`, `AI`, `MCP access`, `Sync & Cleanup`, `Memories`, `Calendar`, `Keyboard`, `Theme Selection`, `Theme Editor`, and `Signature`, then close it with `Esc`.
4. At `80x24`, reopen settings and confirm the modal footer says `enter open` and `esc exit`, while the bottom hint bar says `enter: open category`, `/: filter`, and `esc: exit settings`.
5. Reopen settings, enter `Signature`, edit the multiline field, save, and confirm the menu returns without requiring account or AI fields.
6. Reopen settings, enter `Signature`, press `Esc`, and confirm Settings returns to the top-level menu before a second `Esc` exits.
7. Reopen settings, press `/`, confirm the filter prompt advertises `esc exit filter`, press `Esc`, and confirm the settings menu remains open.
8. Filter for `signature`, press `Esc` once to apply the filter, press `Esc` again to clear it, then press `Esc` a final time to close settings.
9. Resize to `50x15` while settings is open, then resize back to `80x24`.

**Expect:**
- At `220x50`, settings appears as a compact centered modal over the current view, not a full-screen replacement.
- The first panel state is the top-level settings menu, not the first account/source form field.
- Category selection opens only the chosen settings area.
- Menu-level hints describe `enter` as opening a category and `Esc` as exiting Settings; bottom screen hints switch away from the underlying tab while Settings is open.
- Saving a category writes settings, applies supported runtime updates, and returns to the top-level settings menu.
- At `80x24`, settings leaves a margin, fits without horizontal or vertical overflow, and the form scrolls inside the modal.
- At `50x15`, Herald shows the standard minimum-size guard instead of a clipped settings form.
- Returning from `50x15` to `80x24` restores the settings modal over the current screen without stale or clipped content.
- `Esc` exits or clears an active settings-menu filter before it exits Settings; from a category, `Esc` returns to the top-level menu without saving unsaved edits, and the next menu-level `Esc` exits Settings.
- First-run setup remains a linear fullscreen wizard and does not show the top-level settings menu.
- First-run setup's Theme step shows only the current theme picker with all available themes; local YAML install stays exclusive to in-app Theme Selection, while semantic theme roles, foreground/background fields, live preview, reset controls, and save-as-new-theme stay exclusive to in-app Theme Editor.

### TC-18C — Settings Accounts source manager

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald with a deterministic multi-source config containing at least one mail source and one calendar source.
2. Press `S`, open `Accounts`, and capture the account/source list.
3. Select a mail account, press `Enter`, and capture the account detail form.
4. Return to `Accounts`, select a calendar-only account, press `Enter`, and capture the calendar detail form.
5. Return to `Accounts` and confirm the list includes both `Add account` and `Add calendar only` without an intermediate add-type submenu.
6. Choose `Add account`, confirm the provider-first form shows Gmail OAuth with paired Google Calendar enabled by default, and confirm the Gmail address plus connect/save action live in the same add flow without an early account-name prompt.
7. Choose `Add calendar only`, confirm the provider picker includes Google Calendar when experimental Google services are enabled, plus Fastmail, iCloud, Yahoo, and Custom CalDAV; confirm Fastmail/iCloud/Yahoo show short clickable app-password guidance near the CalDAV fields.
7. On a mail provider that supports calendar pairing, confirm the mail form includes `Also add calendar`; repeat on a mail-only provider and confirm the option is absent.
8. Attempt to delete a calendar-only account with `d` or `\` and confirm Herald asks for disconnect confirmation that says local cached mail/calendar data is removed while provider mail/calendars are not deleted.
9. Attempt fast delete with `D` or `|` on a non-final account and confirm Herald immediately removes the selected account from config and purges only that account's local cache.
10. Attempt to delete the final remaining mail account and confirm the operation is blocked with a bounded message.
10. Attempt to save an iCloud CalDAV source against a deterministic 401/403 fixture and capture the validation error modal.
11. Resize the open Accounts list or detail view to `50x15`, then resize back to `80x24`.

**Expect:**
- The Settings top-level menu uses `Accounts` instead of `Account setup`.
- `Settings > Accounts` groups configured sources by `account_id`, shows display name/provider/identity, and uses compact capability badges such as `Mail`, `Calendar`, or `Mail + Calendar`.
- The final Accounts rows are `Add account` and `Add calendar only`.
- Mail-capable account detail preserves the existing account setup fields and validates IMAP plus SMTP before saving.
- Calendar-capable account detail shows Google Calendar OAuth or CalDAV configuration fields and validates by listing calendars before saving.
- `Add account` creates a mail source and offers paired calendar setup only for supported providers; Gmail OAuth defaults Google Calendar on and validates both sources through one OAuth flow.
- `Add calendar only` creates a standalone Google Calendar OAuth or CalDAV source.
- Google Calendar setup starts Herald's OAuth flow instead of asking for Google's CalDAV endpoint, and missing Google OAuth client credentials produce a bounded OAuth configuration error without saving settings.
- CalDAV presets cover Fastmail, iCloud, and Yahoo with provider URL placeholders and app-password guidance links; Proton Calendar and Microsoft Calendar are documented but not shown as basic CalDAV presets.
- iCloud CalDAV Unauthorized validation failures keep the previous config active and explain Apple Account email, Apple app-specific password, password-reset regeneration, and two-factor authentication without exposing saved passwords.
- Disconnecting an account removes Herald config sources and local cache rows for that account only; it does not delete provider mail, provider calendars, or other accounts' cached data.
- Herald blocks deletion of the last configured mail source.
- At `50x15`, the standard minimum-size guard appears and resizing larger restores the same Accounts state cleanly.

- [x] With two synthetic mail accounts sharing a contact, disconnect one and reopen the cache. Verify its topics and vectors are gone and the other account's messages and contact survive.
- [x] With a stub Google provider, remove Calendar while keeping Gmail, then disconnect the final linked service offline. Verify no shared grant was revoked, no removed source continues polling, and restart retries pending revocation unless the identity has reconnected.

### TC-18D — Gollem-only chat-agent runtime

**Lane:** A, C
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Open Chat in demo without a runner. Check the unavailable state and setup path before typing. Repeat with a configured runner and verify provider, folder, Timeline and selection counts before sending.
2. In an automated app harness, omit an injected runner and submit a chat message; confirm the app returns a typed `ChatAgentResponseMsg` error and never calls the legacy classifier chat path.
3. In the same harness, set `ai.provider: disabled` and confirm `SetConfig` clears the runner; set `ai.provider: ollama` and confirm `SetConfig` installs the default Gollem runner without needing a separate agent opt-in.
4. In the app harness, return `TimelineIntent{mode: explicit_ids}` with valid and invalid message IDs, then enter `/matches` and confirm only validated messages appear in Timeline, preserving returned order and using the agent label.
5. In the app harness, return `TimelineIntent{mode: keyword}`, enter `/matches` and confirm the existing Timeline search pipeline opens with the hidden keyword-only prefix, returns local search results, and ignores stale tokens.
6. In the app harness, return an `EmailSummary` with people, action items, open questions, and cited message IDs; confirm the chat message displays all source-backed sections.
7. In Compose, return a `ComposeIntent` and confirm the existing AI review/accept panel opens without mutating subject or body; repeat outside Compose and confirm a visible `Open Compose` notice.
8. In agent tests, run provider-contract fake-mail cases for provider factory construction, tool calls, search-plus-summary, typed Timeline intent, typed Compose intent, malformed tool args, and provider failure.
9. Submit an assistant reply that contains literal `<filter>...</filter>` text and confirm it renders as ordinary assistant text instead of mutating Timeline.
10. In deterministic mail fixtures, search through chat for a multi-word mailbox phrase whose words are separated in the actual subject, such as `Herald newsletter` matching `Herald Mail App Newsletter`, and confirm the result comes from shared retrieval rather than a chat-only shortcut.
11. In agent/tool-policy tests, submit a plain greeting and confirm no mailbox tools are exposed or called; submit an explicit retrieval request and confirm `find_emails` is the only forced first tool before returning to normal tool choice.
12. Delay a synthetic response, type the next draft and press Enter twice. Close Chat before the result returns and reopen it.
13. Ask a second question and return a multiline summary with four long Unicode source IDs. Check Home, Page Up, Page Down, End and `/sources` followed by Esc at `220x50` and `120x40`.
14. Resize through `86x24`, `87x24`, `80x24` and `50x15`, then restore `220x50` with a draft.

**Expect:**
- Gollem is the only chat runtime; default configured AI routes chat through Gollem, while explicit `ai.provider: disabled` disables chat.
- A configured runner receives bounded UI context including current folder, active tab, visible message IDs, selected message IDs, optional Compose draft snapshot, and bounded chat history.
- Agent replies append to chat history and clear the waiting state. The next draft stays visible and unsent until the user sends it after the reply.
- Only `/matches` opens proposed results. Closing Chat during a request never switches tabs or changes a filter.
- Home reaches the first question and End reaches the last source. Scrolling, inspecting sources and resizing preserve the draft and reading position. Width warnings clear when the drawer fits.
- Typed Timeline intents are locally validated before mutation; keyword, semantic, and hybrid modes reuse the existing search pipeline.
- Typed Compose intents route through the existing Compose AI review state and never silently change a draft.
- The legacy direct Ollama chat loop, chat tool registry, and `<filter>` parser are absent from the chat panel path.
- Chat, Timeline, MCP, daemon, and SSH search consumers share deterministic retrieval semantics for tokenized keyword matching, result capping, scope, and match metadata.
- Gollem tool policy keeps unrelated tools out of simple turns and exposes only request-relevant tools when future capabilities are added.
- At `50x15`, the minimum-size guard appears instead of clipped chat chrome, and resizing larger restores the chat layout.

### TC-18E — Herald Memories chat and Compose Radar

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start demo or virtual-lab data that includes a job-search thread with Inbox and Sent messages.
2. Open chat and ask what should be remembered before replying to the job-search contact.
3. Confirm the answer cites memory evidence from email or Obsidian paths and does not claim facts without sources.
4. Open a reply Compose screen for the same thread.
5. Capture the Compose screen before typing, type body text, and capture again.
6. Change the recipient or subject, then type more body text before the first refresh can complete.
7. At `50x15`, confirm the minimum-size guard or compact recovery path appears rather than an overlapping Radar panel.
8. For both an empty and a nonempty reply, inspect the highlighted Radar phrase and its source, press Alt+I, then Ctrl+Z. Confirm the previous text is restored exactly.

**Expect:**
- Memory chat tools are read-only and cannot send, delete, archive, mutate calendar events, or write Obsidian notes.
- Chat distinguishes email-backed memory, Obsidian-backed memory, research-backed memory, and inference when those sources are present.
- Research Mode actions are explicit, construct public-identifier-only queries by default, save sourced research notes with URLs and freshness, and leave local dossiers usable when external research is unavailable.
- Compose Radar shows at most three source-backed nudges and stays hidden or quiet when there is no high-confidence memory.
- Compose Radar nudges carry typed conflict, callback, open-loop, relationship-context, research-update, and draft-risk metadata plus source evidence, action-state, and configured dismissal scope for later explicit actions.
- Compose Radar exposes explicit local actions for source inspection, inserting a bounded phrase, dismissal, marking resolved, saving for review, and recording research intent without sending mail, writing Obsidian, or calling external research.
- Compose Radar re-ranks after recipient, subject, or body changes with a short debounce, and stale refreshes never replace the latest draft context.
- Compose Radar does not change To, Subject, Body, attachments, preserved reply context, or AI review state without an explicit user action; the insert action is the only local draft mutation in v1.
- Low-confidence memories may appear in chat/search results but do not become Compose Radar warnings.
- Missing local AI, no Sent cache, no memory directory, or missing source evidence leaves Compose usable and shows a bounded unavailable or empty state.

### TC-18F — Obsidian-friendly memory settings and preview

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Launch with a config that omits `memories`.
2. Open `Settings > Memories` and inspect the effective defaults.
3. Confirm the setup group asks only for memory enablement, local storage, source folders, and optional Obsidian output; then confirm the task group uses checkboxes for allowed memory tasks rather than a prompt-template selector.
4. Change the memory directory, included folders, Obsidian vault path, memory task toggles, frontmatter mode, YAML header toggle, link mode, tag mode, automatic extraction trigger, and confidence thresholds, then save.
5. Reopen `Settings > Memories` and confirm the saved values round-trip without losing unrelated settings.
6. Inspect the prompt-template summary in the advanced prompt-template group and confirm exposed prompts are named/versioned while privacy and no-mutation guardrails are not editable in the onboarding-level task group.
7. Configure a temp vault path with existing People and Job search notes that include user-authored text outside Herald markers.
8. Generate an Obsidian sync preview for memory records.
9. Toggle frontmatter mode between minimal YAML and no visible YAML, then regenerate the preview.

**Expect:**
- The Settings top-level menu includes `Memories`, and that category does not show unrelated account, AI, keyboard, theme, or signature fields.
- `Settings > Memories` summarizes enabled state, immutable local store, current directory, vault path, source folders, allowed memory tasks, prompt-template count, safe external research state, and read-only total/stale/review-needed memory counts without dumping threshold numbers into the setup group.
- Onboarding-level Memories setup stays neutral and sparse: enablement, local storage, source folders, Obsidian output, and allowed memory tasks are shown before advanced destinations, extraction triggers, prompt-template inventory, and numeric thresholds.
- Empty, missing, or unreadable memory stores do not block Settings; the status line shows zero counts or a bounded unavailable state.
- Effective memory storage defaults to `~/.herald/memories` and remains append-only.
- Defaults target `People/`, `Job search/`, `Scheduled Task Artifacts/`, and a configurable memory inbox with minimal Obsidian frontmatter plus conservative links/tags, but destination fields live in the Obsidian output group instead of the setup group.
- `Automatic extraction trigger` explains that the single-select mode controls record extraction, while Compose, chat, and dossiers may still read existing memories.
- The Obsidian-friendly toggle can hide YAML headers while preserving generated-section metadata inside Herald markers.
- Saving from `Settings > Memories` persists only the `memories` config subtree and returns to the Settings menu.
- Sync preview shows the destination path, generated section, frontmatter/link/tag mode, and source evidence before any write.
- Applying a generated-section update requires an explicit approved write flow, writes only within the configured vault, and preserves user-authored content outside stable Herald markers.
- `Settings > Memories` shows Obsidian write state: pending writes, last applied writes, failed writes, last run, and whether the latest flow was approved or still needs preview approval.

### TC-18G — Herald Memories dossier views

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start demo or virtual-lab data that includes a contact with source-backed memories.
2. Open Contacts and select that contact.
3. Press Enter to open the contact detail.
4. Return to Timeline, select a message from a remembered thread, and open the email preview.
5. Capture the contact detail and email preview at `220x50` and `80x24`.
6. At `50x15`, confirm the minimum-size guard appears instead of clipped dossier chrome.

**Expect:**
- The contact detail includes a bounded `Herald Memories` section with relationship summary, active track status, open loop, vault link, and source evidence labels when matching memories exist.
- When the contact has company or domain-backed job-search memories, the detail also includes a bounded company dossier line with company track status, Obsidian job-search path, and source evidence.
- The email preview includes a bounded thread dossier for the selected subject with thread summary, active track, open loop, canonical vault link, and source evidence when matching memories exist.
- Thread dossier output uses note links or vault paths instead of copying long generated summaries across multiple files or surfaces.
- The dossier is read-only and does not write memory records, Obsidian notes, drafts, calendar events, or contact enrichment fields.
- Recent email navigation and inline preview still work after the dossier appears.
- Contacts without matching memories keep the existing detail layout without a noisy empty dossier block.

### TC-18G2 — Herald Memories exploration workspace

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start demo mode or virtual-lab data that includes source-backed memories, tracks, review-needed records, stale records, and conflicts.
2. Press `4` or `F5` to open the Memories workspace.
3. Use `Tab` and `Shift+Tab` to cycle filter rail, memory list, detail pane, and source pane focus.
4. Press `/`, type a query such as `Cobalt`, press Enter, and inspect the filtered list. Repeat using shifted uppercase letters, literal q and a pasted name. Verify q is absent from the active search hints. Confirm Tab, F6 and reverse Tab move the focus marker.
5. Move through lifecycle filters for all memories, open loops, waiting, review, stale, and conflicts.
6. Select a memory with evidence, move to the source pane, and press Enter to inspect the source pointer.
7. Capture the workspace at `220x50` and `80x24`.
8. At `50x15`, confirm the minimum-size guard appears instead of clipped workspace chrome.

**Expect:**
- The title bar includes `4 Memories`, and `4`, `Alt+4`, and `F5` open the workspace without breaking existing Timeline, Contacts, Calendar, or Compose navigation.
- The workspace resembles the approved reference: filter rail, search/list pane, detail dossier, source/action lane, status bar, and shortcut hints.
- Search and filters are read-only and deterministic; result rows disclose status, source, confidence, and date without wrapping past the terminal edge.
- The detail pane includes claim, summary, kind, status, confidence, freshness, people, company/domain, topic, Obsidian target, prompt version, review reason, and evidence labels when available.
- Source inspection shows compact email, sent-email, Obsidian, calendar, attachment, or research pointers without copying full private bodies.
- No action in the workspace writes memory records, writes Obsidian notes, sends mail, mutates calendar events, runs external research, or changes existing Compose Radar/dossier behavior.

### TC-18H — Herald Memories track lifecycle assembly

**Lane:** G
**Sizes:** code-focused

**Steps:**
1. Build deterministic memory records for active, waiting, stale, resolved, backlog, and done job/work threads.
2. Run the focused memory lifecycle tests.
3. Confirm generated track views remain read-only and do not append or rewrite memory records.

**Expect:**
- Tracks group memories by topic plus company/domain and preserve people, claims, commitments, open loops, memory IDs, latest activity, and compact source evidence.
- Waiting tracks prefer unresolved open loops, stale tracks are derived from stale records or configured age, and backlog/done tracks can be inferred from configured Obsidian job-search paths.
- Resolved, backlog, and done tracks remain available for dossiers and daily diffs instead of disappearing.

### TC-18I — Herald Memories evidence validation

**Lane:** G
**Sizes:** code-focused

**Steps:**
1. Build memory records with email, sent-email, Obsidian note, calendar event, attachment, and research URL evidence.
2. Build invalid records missing the required stable pointer for each evidence source type.
3. Run the focused memory evidence validation tests.

**Expect:**
- Valid evidence pointers append successfully for every supported source type without requiring raw private content.
- Invalid evidence is rejected with source-type-specific errors before an immutable memory record is written.
- Evidence snippets are normalized and bounded so memory records remain compact source pointers, not a second raw-mail or attachment archive.

### TC-18J — Herald Memories cache-source enrichment

**Lane:** G
**Sizes:** code-focused

**Steps:**
1. Seed cached Inbox and Sent messages with scoped thread headers, cached body text, AI classifications, contact enrichment fields, and embedding rows.
2. Read memory source snapshots from the local cache.
3. Run focused backend and memory extraction tests.

**Expect:**
- Memory source snapshots include bounded cached body text, direction, message scope, classification category, contact display name, contact company/topics, body-cache presence, and embedding-cache presence.
- Extracted memories prefer contact-enriched people/company values over raw sender-domain guesses when available.
- Classification and embedding/cache signals adjust tags, review metadata, and confidence without copying full private email bodies into immutable memory records.
- The refresh path reuses cached bodies and embedding metadata before fetching any additional message body from IMAP.

### TC-18K — Herald Memories daily briefing diff

**Lane:** G
**Sizes:** code-focused

**Steps:**
1. Seed immutable memories for a changed job-search track, an unchanged older track, a newly resolved open loop, a track that becomes stale within the briefing window, a review-needed memory, and a source-missing memory.
2. Seed Obsidian sync state with a recent failed write.
3. Run the focused daily briefing tests.
4. Render the Markdown briefing.

**Expect:**
- The briefing target path uses the configured daily destination, defaulting to `Scheduled Task Artifacts/Herald Memory Briefing <date>.md`.
- The output is a diff: changed tracks, newly resolved loops, newly stale loops, failed syncs, and review-needed items appear, while unchanged older tracks are omitted.
- Canonical Obsidian note links are used when memory targets exist instead of copying long dossier summaries into the briefing.
- Evidence appears as compact source labels only; raw body snippets and attachment contents do not appear in the briefing.
- Building the briefing reads immutable memory records and mutable sync state but does not append memory records, write Obsidian notes, send mail, or replace the existing scheduled-task system.

### TC-18L — Herald Memories hardening and privacy controls

**Lane:** G
**Sizes:** code-focused

**Steps:**
1. Seed immutable memories with source-backed job-search evidence plus a high-confidence Compose Radar candidate.
2. Append control events for correction, pin, forget, source-missing evidence, and nudge dismissal at draft, thread, person, and permanent scopes.
3. Validate prompt templates with allowed bounded variables, reset an edited prompt to the shipped default, and run a prompt test against a bounded fixture snapshot.
4. Simulate cache deletion for a referenced message through `LocalBackend.DeleteCachedEmail`.
5. Run focused memory and backend hardening tests.

**Expect:**
- Corrections override generated claim text in effective memory views while audit history preserves the original memory ID, source evidence, editor note, and timestamp.
- Forget controls remove a memory from effective retrieval without deleting the immutable record from disk; pin controls remain visible in audit state.
- Source-missing controls mark dependent memories stale/source-missing and prevent them from becoming high-confidence Compose Radar nudges.
- Dismissed nudges do not reappear within the configured scope unless source evidence changes materially.
- Prompt validation accepts only bounded snapshot variables, warns on private-data export or weakened evidence/no-mutation language, supports reset to defaults, and uses demo/source snapshots for tests.
- Retention and update-rule audits are inspectable without mutating email, Obsidian, calendar, draft, or external research surfaces.

### TC-24A — Theme selection and custom theme editing

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Press `S`, open `Theme Selection`, and capture the Theme Selection category.
3. Switch between `Inherited`, `Herald dark`, `Herald light`, `Jade Signal`, `Amber Furnace`, `Solar Paper`, and `Tokyo Dusk`; save each and confirm the visible chrome changes without leaving Settings.
4. Launch `env -u NO_COLOR TERM=xterm-256color COLORTERM=truecolor /tmp/herald --demo -theme jade-signal` and the same command shape with `-theme <valid-theme-file.yaml>`; confirm both start in the requested theme without writing config.
5. In `Theme Selection`, enter a valid local theme YAML path, save, reopen Theme Selection, and confirm the installed theme appears in the selector.
6. Open `Theme Editor`, edit one semantic role foreground with a hex value and one background with an `xterm:N` value, then use the foreground/background color pickers to try an xterm-grid value and an RGB value with instant preview, observe swatches/live preview, save as a new theme, then reopen Theme Editor.
7. Repeat with an invalid install path and invalid `-theme` value and confirm the bounded error stays inside Settings or fails launch loudly for the explicit CLI override.
8. Resize to `50x15` while Theme Selection is open, repeat while Theme Editor is open, then resize back to `80x24`.

**Expect:**
- Missing or inherited config keeps terminal-default foreground/background behavior.
- `Herald dark`, `Herald light`, and the diverse built-in themes visibly differ while preserving readable focused panel, status bar, hint bar, selection contrast, and full-screen background contrast.
- `scripts/regenerate-theme-screenshots.sh` refreshes both Timeline and Preview docs theme screenshots from `--demo -theme <name>` launches with `NO_COLOR` unset; `HERALD_THEME_SCREENSHOT_VIEW=preview scripts/regenerate-theme-screenshots.sh` remains available for a preview-only refresh, and both PNG sets are visually inspected rather than assumed good.
- Theme role text fields preserve literal `#`, `:`, digits, and letters; no browse shortcut fires while editing theme values.
- Theme color pickers update the same foreground/background values immediately: `/` from a manual color field opens that field's picker, xterm-grid moves emit `xterm:N`, RGB edits emit `#RRGGBB`, `m` switches picker mode, `i` restores `inherit`, and the selected swatch is marked with a contrasting in-cell marker without leaking ANSI text.
- Invalid installed themes and invalid install paths do not crash, overwrite config, or close Settings.
- At `50x15`, the standard minimum-size guard appears; returning to `80x24` restores the Theme Selection or Theme Editor modal.

### TC-19 — Multi-attachment navigation and save

**Lane:** B, C  
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open an email with 2+ attachments.
2. Move between attachments with `[` and `]`.
3. Press `s` to save.
4. Cancel once with `Esc`, then save again.
5. Create a file at the prompted save path, press `s` again, and press `Enter` without editing the colliding path.

**Expect:**
- Selected attachment visibly changes.
- Save targets the currently selected attachment.
- Save prompt belongs to preview-local state and unwinds with `Esc`.
- Attachment hints appear only when attachments are present.
- If the default save path already exists, the prompt is pre-filled with the next available filename such as `report (1).pdf` and shows a warning.
- Pressing `Enter` on any existing save path keeps the prompt open, changes the input to a non-conflicting suggestion, warns about the existing file, and does not overwrite file contents.

### TC-20 — Quick replies success and degrade

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open a message with body text.
2. Trigger quick replies.
3. Repeat with Ollama unavailable or misconfigured.

**Expect:**
- Success path shows reply options without freezing the UI.
- Failure path stays responsive and shows concise bounded feedback.

### TC-21 — Semantic search success and degrade

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Run semantic search with a known-good embedding backend.
2. Repeat with embeddings unavailable, wrong model, or unsupported endpoint.

**Expect:**
- Success path returns sensible results.
- Semantic expansion is bounded and respects the configured similarity threshold instead of returning the whole folder.
- Degraded path reports AI unavailability or embedding deferral clearly.
- No silent failure and no runaway retries.
- Changing the configured embedding model invalidates stale embeddings and triggers clean re-embedding instead of mixing vector generations.

### TC-22 — Contact enrichment under Ollama failure

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open Contacts.
2. Trigger enrichment with Ollama healthy.
3. Repeat with Ollama stopped, invalid embedding endpoint, or invalid model.

**Expect:**
- Success path updates the contact.
- Failure path is concise, deduplicated, and does not flood the log viewer.
- Contacts remain navigable throughout.

### TC-23 — Image description behavior

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open an email with inline images.
2. Validate vision-capable backend behavior.
3. Repeat with non-vision model or unavailable AI backend.

**Expect:**
- Success path produces image descriptions or image placeholders as designed.
- Degraded path does not overflow or wedge the preview.
- Failure is surfaced cleanly.

### TC-23A — Split and full-screen inline image rendering and fallback links

**Lane:** A, B, C
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open Timeline and search for `Step 5: View inline images in full screen`.
2. Open the split preview and capture the image hint plus bounded inline image output, local open-image links, or placeholders for the selected protocol.
3. For a message with remote HTML image URLs, confirm the visible placeholder reads `image: <label> (press o to reveal)` and the raw output keeps the original URL only inside the OSC 8 target.
4. Press `o` and confirm the remote images are fetched only after that keypress.
5. Press `z` to enter full-screen and capture the top of the document.
6. Scroll with app keys (`j`, `k`, `PgDn`, `PgUp`) until each inline image has appeared in the document flow.
7. In iTerm2 or Kitty raster mode, press `m` to release mouse capture, then use terminal-native scrollback to inspect whether image raster output displaced header/body text.
8. Capture raster-mode screenshots with images visibly rendered at the initial full-screen image block, after several scroll steps, farther down the message, and after scrolling back upward; inspect those screenshots before reporting.
9. At a constrained split-preview height, scroll or position Step 5 so a tall image is only partly visible and confirm the raster image is clipped to the top or bottom preview border rather than hidden completely or painted into the footer/status area.
10. Repeat with the repo custom ttyd harness: `env -u NO_COLOR COLORTERM=truecolor PORT=7682 EVIDENCE_DIR=reports/ttyd-custom-image-preview tools/ttyd-image-harness/probe.sh`.
11. Repeat the custom ttyd harness with a full-screen app theme: `env -u NO_COLOR COLORTERM=truecolor HERALD_THEME=jade-signal PORT=7684 EVIDENCE_DIR=reports/ttyd-themed-image-preview tools/ttyd-image-harness/probe.sh`.
12. Repeat with stock ttyd smoke when comparing against the manual ttyd frontend: `env -u NO_COLOR COLORTERM=truecolor TTYD_MODE=stock PORT=7683 EVIDENCE_DIR=reports/ttyd-stock-image-preview tools/ttyd-image-harness/probe.sh`.
13. Repeat with `--demo -image-protocol=kitty` and confirm ANSI capture includes Kitty graphics `ESC_G` output in the split preview and full-screen preview.
14. In Kitty or Ghostty raster mode, scroll back and forth across multiple inline images and confirm old image placements are cleared before the current viewport is redrawn.
15. Repeat in Ghostty or a terminal with `TERM=xterm-ghostty` if available, a non-raster terminal, an iTerm2-compatible terminal if available, and SSH mode.
16. Run the standard resize cycle while full-screen preview is open.

**Expect:**
- The Creative Commons sampler fixture exposes four embedded inline images with different dimensions and HTML `cid:` placement.
- Split preview renders bounded inline images when raster output is enabled, local open-image links in links mode, and compact placeholders when no raster/link path is available.
- Split preview stays bounded inside the side panel and does not promise unavailable image viewing when no image path is available.
- Native raster images that are only partially visible are cropped to the preview boundary; undecodable images keep the safe hide-on-overlap fallback.
- Full-screen preview renders text and inline images as one scrollable document below the pinned header.
- Raster images appear near their authored positions and do not push the header/title out of the visible app viewport or terminal scrollback.
- iTerm2-compatible terminals render bounded inline images using OSC 1337 when selected or auto-detected.
- Kitty-compatible terminals, including Ghostty, render bounded inline images using Kitty graphics protocol when selected or auto-detected.
- Kitty/Ghostty scrolling does not leave stale image placements over text or unrelated images.
- Custom ttyd + xterm image-addon mode reproduces browser-visible iTerm2 OSC 1337 image behavior more strictly and records screenshot plus pixel metrics for color-chart evidence and large raster image area.
- Custom ttyd with `HERALD_THEME=jade-signal` and `NO_COLOR` unset preserves real raster images while the app-level theme background is active; native image overlay escape tails are not styled, padded, or split by theme rendering.
- Stock ttyd smoke records screenshot plus pixel metrics for color-chart cells and at least one large photo region; its placement is not authoritative for acceptance.
- Non-raster local TUI shows OSC 8 `open image` links to localhost-served MIME inline image bytes.
- SSH auto mode avoids misleading localhost links and shows bounded placeholders unless the original email contains remote image URLs; forced `-image-protocol=iterm2` or `-image-protocol=kitty` emits the selected raster protocol.
- Remote HTML image URLs appear as readable OSC 8 placeholders and Herald does not fetch them automatically.
- Pressing `o` reveals only the current message's remote images; `r` and `R` remain reply shortcuts.
- Remote image fetching uses no cookies, no auth headers, no referrer, bounded response size/time, image content-type checks, and private/local/link-local destination blocking.
- Acceptance evidence includes screenshots with raster images actually rendered at multiple scroll positions, plus a checked scroll-back screenshot proving no stale or overlapping image artifacts after moving through the message.
- At `50x15`, the minimum-size guard appears and resizing back restores a clean full-screen preview.
- Test reports include terminal app/version, ttyd/frontend mode, selected app theme, selected image protocol mode, screenshots for raster modes, and ANSI captures where possible.

### TC-24 — Local AI backlog and responsiveness

**Lane:** C  
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Trigger background embedding/classification/enrichment work.
2. While it runs, issue an interactive local AI action such as quick reply or semantic query.
3. Observe Herald and the rest of the machine.

**Expect:**
- Interactive work is prioritized.
- UI remains responsive to navigation and `Esc`.
- Low-priority work is deferred or paused instead of creating a connection storm.
- Browser and unrelated network activity remain usable.

### TC-25 — SSH render smoke

**Lane:** D  
**Sizes:** `120x40`, `80x24`

**Steps:**
1. Build and run `/tmp/herald ssh`.
2. Connect with `ssh -p 2222 localhost`.
3. Load the app, switch tabs, open one preview, and exit.

**Expect:**
- TUI renders over SSH.
- No startup panic.
- Focus, borders, and key hints remain sane at `80x24`.

### TC-26 — MCP read smoke after TUI changes

**Lane:** E

**Steps:**
1. Build and run `/tmp/herald mcp`.
2. Call `tools/list`.
3. Call one read tool such as `list_recent_emails`.

**Expect:**
- MCP starts successfully.
- Tool listing succeeds.
- One read operation succeeds and does not regress after TUI-affecting work.

### TC-45 — Demo mode AI and semantic search smoke

**Lane:** A
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Press `a` on Timeline and wait for classification to finish.
3. Press `/`, type `? infrastructure budget risk`, press `Enter`, and open the first result.
4. Open quick replies from the preview with `Ctrl+Q`, then close the picker.

**Expect:**
- Classification tags appear without a real Ollama backend.
- `/` plus `? query` opens semantic search and returns deterministic demo results.
- Search results are meaningful for the query and can be opened.
- Quick replies show deterministic suggestions without blocking navigation.

### TC-46 — Demo fixtures cover onboarding and public UI context

**Lane:** A
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start `/tmp/herald --demo`.
2. Confirm a centered `Welcome to Herald Demo` overlay appears over the Timeline, explains the mailbox is synthetic, and points the user at the first onboarding email.
3. Press `j` and confirm the Timeline cursor does not move while the overlay remains visible.
4. Press `Enter`, `Space`, or `Esc` and confirm the overlay closes without opening the first email or toggling selection.
5. Confirm the top Timeline messages are `✉ Welcome to Herald` followed by `Step 1:` through `Step 9:` from Herald senders.
6. Open the welcome email and confirm the body explains what Herald is and that demo mode is synthetic.
7. Open Step 1 and confirm the body teaches `j/k` or up/down movement, `h/l`, arrows, `Tab`, and `Shift+Tab` between folders/Timeline/preview, preview opening with `Enter`, right arrow, `l`, or `Tab`, and mouse scrolling/clicking.
8. Open Step 2 and confirm the body explains reply, Markdown preview, preserved original formatting, rendered HTML, and plain-text fallback.
9. Open Step 3 and confirm at least two attachments are available and selection hints appear.
10. Open Step 4 and confirm the body explains text selection, full-screen preview, and `m` to release/restore mouse capture.
11. Open Step 5 and confirm inline image/full-screen instructions are present.
12. Open Step 7 and confirm cleanup rules, automation rules, custom prompts, and dry-run previews are explained.
13. Confirm the sanitized `[PREVIEW] Herald v0.5.0` newsletter appears immediately below the onboarding course, then supporting demo fixtures below it use `Example:` subjects and avoid repetitive filler.
14. Switch to Cleanup, open sender details, and preview one message.
15. Switch to Contacts, open one contact detail, and open a recent email inline.

**Expect:**
- Demo startup shows a compact welcome overlay only in `--demo`, and dismissing it does not route the dismiss key to the underlying Timeline.
- Timeline starts with a Herald welcome message followed by explicit onboarding messages ordered Step 1 through Step 9.
- The sanitized v0.5 preview newsletter appears below the onboarding course, and the remaining supporting demo messages are labeled as `Example:` fixtures so the mailbox remains focused.
- Preview bodies are specific instructional docs rather than generic lorem ipsum.
- Attachment, unsubscribe, HTML, inline image, cleanup, AI, semantic search, contacts, and MCP demo coverage remains represented in the fixture set.
- Contacts are populated from demo data and their recent emails open inline.

### TC-47 — MCP demo mode smoke

**Lane:** E

**Steps:**
1. Build `/tmp/herald`.
2. Run `echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | /tmp/herald mcp --demo`.
3. Run `list_recent_emails` against `INBOX`.
4. Run one search or sender-stat tool against the demo data.

**Expect:**
- `--demo` does not load or create user config/cache files.
- Tool listing succeeds.
- Read tools return fictional demo mailbox data.
- Output is deterministic enough for VHS recording.

### TC-48 — Canonical demo GIF generation

**Lane:** A, E

**Steps:**
1. Build `bin/herald` and the compatibility `bin/herald-mcp-server`.
2. Run every tape in `demos/*.tape` with `vhs`.
3. Inspect the generated GIF durations and final paths.

**Expect:**
- GIFs are written to `assets/demo/`.
- Each GIF is between 5 and 30 seconds.
- No GIF shows a panic, unavailable AI state, missing private config, or empty demo data.
- The canonical scope is the five tapes under `demos/`; `demos/legacy/demo.tape` remains legacy.

### TC-27 — Virtual `All Mail only` inspector

**Lane:** B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Start with a live config that exposes `All Mail`.
2. Open the sidebar.
3. Select the virtual item `All Mail only`.
4. Wait for the diagnostic set to load.
5. Open one message preview and then full-screen it.

**Expect:**
- The sidebar shows `All Mail only` as a non-server diagnostic item.
- The Timeline opens a derived read-only view rather than a real IMAP folder.
- The status line and key hints explicitly indicate a diagnostic/read-only context.
- Preview and full-screen preview work normally.
- No destructive or mutating actions are advertised from this view.

### TC-28 — `All Mail only` unsupported state

**Lane:** B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Run against an account/server that does not expose `All Mail`, or use a stubbed unsupported backend.
2. Select `All Mail only`.

**Expect:**
- The view shows a clear explanation that the provider does not expose `All Mail`.
- Herald does not show an empty ambiguous Timeline.
- No destructive actions are available.

### TC-29 — `All Mail only` read-only enforcement

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Select `All Mail only`.
2. Try `D`, `a`/`e`, `r`/`R`, `f`/`F`, `T`/`A`, `u`, `ctrl+q`, and star toggle.
3. Use `/` search inside the view.

**Expect:**
- Mutating actions are ignored or blocked with clear diagnostic-safe behavior.
- Key hints do not advertise delete/archive/reply/forward/re-classify/unsubscribe/quick-reply/star actions.
- Local search works within the derived set.
- `Esc` and preview navigation still behave normally.

### TC-30 — Active-folder bundle settles together

**Lane:** B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Start Herald against the real config.
2. Capture the first render with visible rows.
3. Watch the active folder for up to 5 seconds.
4. Capture again when the sync strip disappears or the counts settle.

**Expect:**
- The active folder becomes usable before secondary background work completes.
- Visible rows, folder counts, current folder label, and folder tree settle into one coherent state within a 2-5 second bundled window under normal conditions.
- The UI never shows `synced` while counts are still unsettled or while the visible folder tree is still incomplete.

### TC-31 — No count drift between sync hydration and live counts

**Lane:** B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start Herald with a folder that already has cached rows.
2. Capture sidebar counts, status-bar counts, and visible active-folder counts while sync is still running.
3. Capture again after sync settles.

**Expect:**
- Sidebar and status-bar counts reflect live IMAP folder status, not the number of hydrated visible rows.
- Hydrated cache slices do not temporarily rewrite the active folder to a smaller or contradictory count.
- Cleanup grouping counts for the active folder match the same authoritative live folder count model.

### TC-32 — Cleanup selection persistence and checkmarks

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`

**Steps:**
1. Open Cleanup in sender mode.
2. Select multiple rows with `space`.
3. Resort or refresh if available, switch tabs, then return.
4. Resize the terminal once and capture again.
5. Repeat in domain mode.

**Expect:**
- Selected rows keep visible checkmarks.
- The summary text such as `4 senders selected` or `4 domains selected` matches the visible checkmarks exactly.
- Selection survives refreshes, reordering, tab switches, and resizes because it is tied to logical sender/domain identity rather than row index.

### TC-32A — Cleanup delete/archive propagates to Timeline

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode.
2. Open Cleanup, focus a sender with visible messages, and capture the sender/details state.
3. Delete or archive one visible Cleanup message, confirming the prompt when using `d` or `Backspace`; reserve `D` and `Shift+Backspace` for approved immediate-delete checks.
4. Switch immediately to Timeline and search or navigate to the same sender/subject.
5. Repeat for a Cleanup sender/domain batch when demo data makes a safe target obvious.
6. Resize to `50x15`, then recover to `80x24` and Timeline.

**Expect:**
- The deleted or archived Cleanup message disappears from Timeline on the next render, without waiting for a later refresh.
- Stale Timeline search results, chat-filtered rows, selections, and open previews for the affected message are cleared.
- Cleanup details, Timeline rows, and folder/status counts settle coherently after the follow-up reload.
- `50x15` shows the minimum-size guard and resizing back restores a clean Timeline without stale deleted rows.

### TC-33 — Cleanup responsive column layout

**Lane:** A, B
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Open Cleanup with a wide terminal.
2. Resize down through every required size.
3. Capture after each resize.

**Expect:**
- Cleanup summary columns are exactly `✓`, `Sender/Domain`, `Count`, and `Date Range`.
- `Avg KB` and `Attach` do not appear.
- The sender/domain column reclaims freed width first.
- The first selection column remains visible and aligned at every supported size.
- At `220x50`, the date-range column expands enough to show a more specific day-level first/last range instead of being capped to the narrow fallback width.

### TC-34 — Folder tree completeness during startup

**Lane:** B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start Herald against the real config.
2. Observe the sidebar during the first visible render and during the next few seconds.
3. Capture once during active sync and once after settling.

**Expect:**
- The folder tree appears early and stays stable while the active folder sync continues.
- If a previous cache contains a last-known folder list, the sidebar may show that complete cached tree immediately while live IMAP status is still unsettled.
- Starting a heavy `INBOX` sync does not temporarily collapse the sidebar to only the active folder and virtual entries.

### TC-35 — Sync strip honesty and disappearance

**Lane:** B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Start Herald and observe the top sync strip.
2. Wait until the active folder settles.
3. Switch folders and repeat once.

**Expect:**
- The strip describes only real active-folder unsettled work such as opening, fetching, or refreshing counts.
- It does not advertise unrelated background reconcile or sender-stat work as the main story.
- It disappears once the active folder bundle is settled.
- It never shows a spinner glyph.

### TC-36 — Cleanup narrow controls and overlay fit

**Lane:** A, B
**Sizes:** `80x24`

**Steps:**
1. Open Timeline sender grouping with `G`.
2. Verify the hint bar, then move focus to the sidebar, select another folder, and return to Timeline.
3. Open `Settings > Sync & Cleanup`.
4. Launch the automation rule editor, prompt editor, and cleanup rules manager from that Settings category.
5. From the rule editor, complete a rule far enough to open dry-run preview; from Cleanup manager, open dry-run preview for cleanup rules.
6. Capture each state.

**Expect:**
- Timeline grouped rows remain keyboard-navigable after selecting a folder from the sidebar.
- The narrow hint bar points cleanup managers to Settings rather than `W`, `C`, or `P`.
- Rule and prompt overlays appear as compact centered modals launched from Settings and stay fully inside the viewport instead of clipping off the top or bottom.
- Rule, cleanup, and prompt overlays explain what they do, what saving or running them changes, and where the user can come back to review saved items or results.
- Dry-run preview overlays appear as compact centered modals, stay fully inside the viewport, show `[DRY RUN]`, and keep planned action/message rows readable.

### TC-37 — Cleanup overlays explain saved-item discovery

**Lane:** A, B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open `Settings > Sync & Cleanup`.
2. Launch the automation rule overlay.
3. Launch the prompt overlay.
4. Launch the cleanup rules manager.
5. Capture each overlay.

**Expect:**
- The automation rule editor explains that it creates future-mail automations rather than immediate cleanup.
- The automation rule editor appears as a compact centered modal, not a full-screen replacement.
- The automation rule editor shows a visible inventory or summary of saved automation rules in the same screen.
- `P` explains that prompts are reusable AI instructions and do nothing until used.
- `P` appears as a compact centered modal, not a full-screen replacement.
- `P` uses otherwise empty space for practical guidance: example prompt ideas, supported template variables, and a clear next step.
- `P` tells users to attach a prompt from Settings for automation or run one manually through MCP `classify_email_custom`.
- `P` tells users that prompt results are stored per email in custom category storage/MCP results.
- `P` shows a visible inventory or summary of saved prompts in the same screen.
- `C` explains that cleanup rules run on demand or on schedule and that saved cleanup rules live in that manager.
- `C` appears as a compact centered modal, not a full-screen replacement.

### TC-37A — Rules dry-run previews gate live actions

**Lane:** A, B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Start Herald in demo mode and open `Settings > Sync & Cleanup`.
2. Open the automation rule overlay from Settings, create or use a prefilled rule, and open the dry-run preview.
3. Verify the preview rows, then save disabled with `s` or enable with `E` only after reading the confirmation.
4. Open the cleanup rules manager from `Settings > Sync & Cleanup`.
5. Press `p` to preview the selected cleanup rule and `r` to preview all enabled cleanup rules.
6. In normal mode, press `R` from the cleanup dry-run preview and stop at the live-run confirmation.
7. Repeat with `--dry-run`; press `R` and confirm the UI refuses live execution.

**Expect:**
- Automation and cleanup dry-run previews show matched messages, count, sender/domain/category, folder, and planned action.
- Automation and cleanup dry-run previews use the same compact centered modal treatment as Settings and Help.
- Dry-run previews never mutate mail, update `last_run`, write rule action logs, or call external actions.
- Cleanup archive/delete/move execution is unavailable until a preview is visible and the user explicitly confirms.
- In global `--dry-run` mode, the preview remains available but live cleanup run is blocked with relaunch guidance.
- At `50x15`, the minimum-size guard appears and resizing larger restores the dry-run preview cleanly.

### TC-38 — All Mail only stays folder-unassigned

**Lane:** B
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open the `All Mail only` virtual folder.
2. Inspect several messages that are known to exist in `Sent`, `Archive`, or nested folders.
3. Compare the visible rows against live folder membership when possible.

**Expect:**
- `All Mail only` contains only mail that has no other real folder assignment.
- Mail that also belongs to `Sent`, `Archive`, or any nested subfolder is excluded.
- If live membership inspection is incomplete, the view fails closed with a visible unsupported/error explanation rather than showing a partial result.

### TC-38A — Multi-account active switching

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic multi-account demo mode.
2. Capture the Timeline with the sidebar visible.
3. Expand/collapse the Favorites rows for `All Inboxes`, `All Drafts`, and `All Sent`.
4. Move into a per-account child folder such as an account Inbox or Drafts row, press `Enter`, and capture the reloaded account-scoped folder.
5. Press `A` to open the account switcher overlay.
6. Move to another account, press `Enter`, and capture the reloaded account folder tree.
7. Repeat in normal single-account demo mode.

**Expect:**
- Multi-account demo shows a `Favorites` section with aggregate rows plus account children, followed by per-account folder sections.
- Account rows and favorite child rows render as `Name (email)` when the source address is known, truncating without losing the display name first.
- Favorites, per-account sections, and custom folder groups are collapsible, and navigating up/down never leaves the cursor on an unhighlighted header row.
- Per-account child folder rows switch to that concrete source and mailbox; same-named folders remain isolated by account.
- `All Inboxes` selects the existing All Accounts `INBOX` scope; ambiguous aggregate parents such as `All Drafts` and `All Sent` expand/collapse unless they can safely map to one concrete path.
- The switcher overlay names each source, shows status/error state, and `Esc` closes it without changing accounts.
- `Enter` switches the active account, restores that account's selected folder, and keeps same-named folders isolated.
- Stale async folder, status, and Timeline responses from a previous All Accounts or concrete-account scope cannot repaint the newly selected scope.
- Single-account demo keeps the existing sidebar/status chrome and does not advertise account switching.
- At `50x15`, the minimum-size guard appears and resizing larger restores the multi-account sidebar or switcher state cleanly.

### TC-38B — Unified inbox/search and account badges

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic multi-account demo mode.
2. Select `All Accounts` from the account rail or account switcher overlay.
3. Capture the unified Timeline and open a preview for messages from at least two accounts.
4. Run a search while `All Accounts` is selected and capture the search results.
5. Repeat in normal single-account demo mode.

**Expect:**
- [x] Multi-account demo shows an `All Accounts` entry; selecting it loads a unified inbox without changing single-account chrome.
- [x] Unified Timeline and search rows show a compact account badge or `Acct` column at `220x50` and `80x24`, and collapse cleanly at `50x15`.
- [x] Same-named folders and duplicate Message-IDs from different accounts remain distinct for selection, preview, reply/forward body loading, star/read/archive/delete routing, and stale-result filtering.
- [x] Search in the unified scope aggregates the visible account set and preserves account identity on results.
- [x] Single-account demo does not render account badges, all-account chrome, or changed key hints.

### TC-38C — Multi-account Compose From selection

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic multi-account demo mode.
2. Open blank Compose from an individual account and capture the `From` picker.
3. Switch to `All Accounts`, open a message from each account, and start reply/forward Compose from those messages.
4. Focus the `From` picker, change accounts, type literal `A`/`a` in the `To`, `Subject`, and body fields, and capture the result.
5. Repeat blank Compose in normal single-account demo mode.

**Expect:**
- [x] Multi-account Compose renders a compact `From` row with the selected account name/address.
- [x] Blank Compose defaults to the active real account; when browsing `All Accounts`, replies and forwards default to the selected message's source account.
- [x] Changing `From` routes send and draft operations through that selected source without changing the active browse account.
- [x] Literal `A`/`a` typed in Compose text fields remains text and does not open account switching or change the sending account.
- [x] Single-account Compose keeps the existing header layout and does not render account picker chrome.

### TC-38D — Calendar agenda read-only foundation

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar.
3. Capture the Agenda List with the selected event detail visible.
4. Move through events with `j/k` or arrow keys.
5. Press `Enter` to open the full Event Detail view, then `Esc` to return to the agenda without losing position.
6. Press `S` from Calendar, confirm Settings opens as the same compact overlay used elsewhere, press `Esc`, and confirm Calendar returns to the same view and selection.
7. Switch back to Timeline and Contacts, then repeat in a mail-only session with no calendar agenda backend.

**Expect:**
- Calendar appears as a durable title-row destination only when an agenda backend is available; mail-only sessions keep the existing Timeline/Contacts title row and `1-2: tabs` hints.
- The Agenda List is sorted by start time, shows each event's calendar/source label, and never exposes provider event IDs, CalDAV URLs, sync tokens, ETags, or OAuth details.
- The Agenda List uses a deliberate local calendar-month range, such as `May 1 - May 31`, falls back to the nearest valid event's calendar month when the current month is empty, and never renders malformed, zero-time, or absurdly long stale provider spans as historical rows such as `Dec 31` or `1950`.
- The Agenda List hides events that ended before the current local day by default; when hidden rows exist, it shows a compact `past events hidden` notice with a `[p] Show past` affordance, and pressing `p` reveals those rows until `p` hides them again.
- Google and CalDAV date-only/all-day provider events appear on their intended local calendar date, and exclusive all-day end dates do not duplicate the event on the following day.
- Switching from Agenda to Day, Week, or 3-Day anchors on the selected/current date instead of jumping to the first cached event; returning to Agenda uses the anchor's calendar month.
- The selected event detail shows title, time range, location, status, calendar/source, and notes in a structured read-only surface.
- `Enter` opens a full Event Detail view and `Esc` returns to the same selected agenda row.
- `S` opens Settings from Calendar, Settings hints replace the Calendar hints while the overlay is open, and closing Settings preserves the active Calendar view and selected event.
- Calendar hints are context-aware: `Tab`/`Shift+Tab` cycle panes, arrows label range movement before legacy `h`/`l` aliases, and provider-backed actions appear only where they are available.
- Timeline, Contacts, Compose, account switching, chat, settings, SSH, and MCP behavior remain unchanged.
- At `50x15`, the minimum-size guard appears instead of clipped calendar chrome, and resizing larger restores the agenda or detail state cleanly.

### TC-38D-SYNC — External calendar edits during a running session

Verify that periodic calendar reads update an already-open session without disrupting navigation or unsaved edits. Use the virtual Google Calendar lab for deterministic provider/cache checks; a live Google test requires a disposable event.

- [ ] Open Calendar, select a test event, and change its title and start time through another provider client. After the existing five-minute provider sync interval plus up to one minute for the UI tick, verify the updated agenda and open detail without restarting or pressing refresh.
- [ ] Repeat in Agenda, Day, Week, and 3-Day; retain the selected event when it remains visible after reordering, plus the current range and calendar visibility filters.
- [ ] Leave Timeline open and verify calendar sync continues without switching the active tab.
- [ ] Keep an event edit or delete confirmation open across a tick; preserve the draft/confirmation and resume refresh after it closes.
- [ ] Verify failed refreshes retain cached events and retry on subsequent ticks; a late cache-first result must not overwrite a completed provider load or permanently block polling.
- [ ] Exercise Calendar at `220x50`, `80x24`, and `50x15`, including resize recovery, plus demo SSH Calendar and MCP calendar reads.

### TC-38E — Calendar day agenda drawer

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar, then press `d` to switch from Agenda List to Day Agenda.
3. Capture the Day Agenda with the selected event drawer visible.
4. Move through events on the current day with `j/k` or arrow keys, then move to the previous/next day with `h/l` or left/right arrows.
5. Press `a` to return to Agenda List, then press `d` again to confirm the selected event's day is restored.
6. Press `Enter` from Day Agenda to open the full Event Detail view, then `Esc` to return to the Day Agenda without losing position.

**Expect:**
- `d` switches to a read-only Day Agenda and `a` returns to Agenda List without changing the Calendar destination.
- Day Agenda shows only events for the selected day using the shared calendar time-grid foundation, preserves source/calendar labels through the selected-event drawer, and never exposes provider event IDs, CalDAV URLs, sync tokens, ETags, or OAuth details.
- On tall terminals, Day Agenda shows explicit `:30` rows using the same density rule as Week Time-Grid; standard-height terminals can keep hourly density when the half-hour grid would crowd the schedule.
- Long timed events render as continuous blocks across their occupied slots; all-day and multi-day events stay separate from the timed grid so they do not paint every hour of the day.
- The drawer shows title, local time, event timezone, location, status, calendar/source, mode, and notes for the selected event.
- `h/l` and left/right move between days without invoking mail navigation or mutation behavior.
- `Enter` opens the existing full Event Detail reader and `Esc` returns to the Day Agenda state.
- Hints advertise `d: Day`, `a: Agenda`, and `←/→: day` only in Calendar contexts; `h`/`l` still work as aliases and pane cycling stays on `Tab`/`Shift+Tab`.
- At `50x15`, the minimum-size guard appears instead of clipped Day Agenda chrome, and resizing larger restores the Day Agenda or detail state cleanly.

### TC-38F — Calendar week time-grid

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar, then press `w` to switch from Agenda List to Week Time-Grid.
3. Capture the Week Time-Grid with the selected event inspector visible.
4. Move through visible week events with `j/k` or arrow keys, then move to the previous/next week with `h/l` or left/right arrows.
5. Press `d` to switch to Day Agenda for the selected event, then press `w` again to return to the selected event's week.
6. Press `Enter` from Week Time-Grid to open the full Event Detail view, then `Esc` to return to the Week Time-Grid without losing position.

**Expect:**
- `w` switches to a read-only Week Time-Grid and `a` returns to Agenda List without changing the Calendar destination.
- Week Time-Grid shows weekday columns or compact day bands with visible time labels, selected event state, and source/calendar labels without exposing provider event IDs, CalDAV URLs, sync tokens, ETags, or OAuth details.
- On tall terminals, Week Time-Grid shows explicit `:30` rows; standard-height terminals can keep hourly density when the half-hour grid would crowd the schedule.
- Long timed events render as continuous blocks across their occupied slots; guide dots remain visible in empty cells but do not cut through active event cells.
- Week Time-Grid shows a current-time marker with the local `HH:MM` only when the visible week contains today; past and future weeks, including deterministic demo weeks outside today, do not show a fake marker.
- Week Time-Grid uses Monday-Sunday calendar-week windows, such as `Mon May 25 - Sun May 31`, rather than a rolling seven-day range from the selected day.
- Settings can switch Week Time-Grid to Sunday-Saturday windows while Monday-Sunday remains the default.
- All-day and multi-day events render in a compact top row or summary, not as repeated hourly blocks across every day.
- The inspector shows title, local time, event timezone, location, status, calendar/source, mode, and notes for the selected event.
- `h/l` and left/right move between weeks without invoking mail navigation or mutation behavior.
- `Enter` opens the existing full Event Detail reader and `Esc` returns to the Week Time-Grid state.
- Hints advertise `w: Week`, `d: Day`, `a: Agenda`, and `←/→: week` only in Calendar contexts; `h`/`l` still work as aliases and pane cycling stays on `Tab`/`Shift+Tab`.
- At `50x15`, the minimum-size guard appears instead of clipped Week Time-Grid chrome, and resizing larger restores the Week Time-Grid or detail state cleanly.

### TC-38G — Calendar 3-Day Command view

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar, then press `t` to switch from Agenda List to 3-Day Command.
3. Capture the 3-Day Command view with the right command panel visible.
4. Move through visible events with `j/k` or arrow keys, then slide the three-day window with `h/l` or left/right arrows.
5. Press `w`, `d`, and `a` to confirm Week Time-Grid, Day Agenda, and Agenda List are still reachable, then press `t` to return to 3-Day Command.
6. Press `Enter` from 3-Day Command to open the full Event Detail view, then `Esc` to return without losing position.

**Expect:**
- `t` switches to a read-only 3-Day Command view and `a` returns to Agenda List without changing the Calendar destination.
- 3-Day Command shows today, tomorrow, and the next day with the same shared calendar time-grid foundation used by Day and Week, including visible time labels, selected event state, continuous long-event blocks, and source/calendar labels without exposing provider event IDs, CalDAV URLs, sync tokens, ETags, or OAuth details.
- On tall terminals, 3-Day Command shows explicit `:30` rows using the same density rule as Week Time-Grid; standard-height terminals can keep hourly density when the half-hour grid would crowd the schedule.
- The command panel shows the selected event, next-up event, open-slot summary, conflict summary, mode, and notes where available.
- `h/l` and left/right slide the three-day window without invoking mail navigation or mutation behavior.
- `Enter` opens the existing full Event Detail reader and `Esc` returns to the 3-Day Command state.
- Hints advertise `t: 3-Day`, `w: Week`, `d: Day`, `a: Agenda`, and `←/→: 3-Day` only in Calendar contexts; `h`/`l` still work as aliases and pane cycling stays on `Tab`/`Shift+Tab`.
- At `50x15`, the minimum-size guard appears instead of clipped 3-Day chrome, and resizing larger restores the 3-Day Command or detail state cleanly.

### TC-38H — Calendar full Event Detail and timezone foundation

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar, then press `Enter` from Agenda, Day, Week, or 3-Day to open full Event Detail.
3. Capture the full Event Detail at wide and standard sizes.
4. Move back with `Esc`, switch to another Calendar spatial view, and open the same selected event again.
5. Repeat with a mail-only session and confirm Calendar remains hidden.

**Expect:**
- Full Event Detail is read-only and shows event title, local time, canonical event timezone, at least one alternate timezone, location, status, calendar/source, organizer, attendees with RSVP state, recurrence, attachments, and notes where data is available.
- The detail view summarizes recurrence and attachment metadata without exposing provider event IDs, CalDAV URLs, raw sync tokens, raw ETags, OAuth details, or RSVP/create/provider-mutation actions.
- Event detail opened from Agenda, Day, Week, or 3-Day returns to the originating view without losing the selected event.
- Timezone rows make local time and event timezone distinct when they differ, and the alternate timezone row makes date-crossing cases visible.
- At `50x15`, the minimum-size guard appears instead of clipped Event Detail chrome, and resizing larger restores the full detail state cleanly.

### TC-38I — Calendar Search foundation

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode and dismiss the welcome overlay.
2. Press `3` or `F4` to open Calendar, then press `/` to switch to Calendar Search.
3. Type a query that matches an event title, location, attendee, organizer, notes, or recurrence text.
4. Capture the Search view with filtered results and the selected-event detail visible.
5. Move through results with `j/k`, press `Enter` to open full Event Detail, then `Esc` to return to the same Search result.
6. Press `Esc` again to clear Search and confirm Agenda List returns without losing the calendar destination.
7. Repeat in a mail-only session and confirm Calendar Search is not advertised.

**Expect:**
- Calendar Search is read-only, cache-backed, and source-scoped; it searches cached/demo calendar event metadata without direct provider fetches.
- Search results include matching event title, time, calendar/source label, and a compact matched-field hint without exposing provider event IDs, CalDAV URLs, sync tokens, raw ETags, OAuth details, or mutation controls.
- Searches match title, location, notes, organizer, attendee email/name, recurrence summary, attachment title, and calendar/source labels.
- `Enter` opens the existing full Event Detail reader and `Esc` returns to Search first, then clears Search back to Agenda List.
- Hints advertise `/ search`, `esc: clear search`, and read-only Calendar navigation only in Calendar contexts; literal `/`, query text, and `s` typed in Compose/search/editor text-entry surfaces remain text.
- At `50x15`, the minimum-size guard appears instead of clipped Search chrome, and resizing larger restores the Search state cleanly.

### TC-38J — Cross-source Search foundation

**Lane:** A, B when mail and calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode or a deterministic multi-source fixture with at least one cached email and one cached calendar event sharing a search term.
2. Press `3` or `F4` to open Calendar, then press `x` to open Cross-Source Search.
3. Type a query that matches both a mail row and an event row.
4. Capture the Cross-Source Search view with blended results and the selected-result detail visible.
5. Move through results with `j/k`; confirm the detail pane switches between mail metadata and event metadata without exposing provider IDs.
6. Press `/` from the normal Calendar view and confirm Calendar Search remains event-only.
7. Repeat in a mail-only session and confirm the Calendar tab and cross-source search entry point are not advertised.

**Expect:**
- Cross-Source Search is read-only and cache-backed; it searches cached/demo mail and calendar metadata without direct IMAP, Google Calendar, or CalDAV provider fetches.
- Results include both `mail` and `event` typed rows when both caches match, with source/account context preserved.
- Event results keep the existing Event Detail reader pattern; mail results show sender, subject, folder, account/source, time, and match context without provider UIDs, raw event IDs, CalDAV URLs, sync tokens, raw ETags, OAuth details, or mutation controls.
- Stale search responses cannot repaint a newer query.
- Existing Timeline `/`, `/*`, `/b`, `?`, and Calendar `/` search behavior remains unchanged.
- At `50x15`, the minimum-size guard appears instead of clipped cross-source search chrome, and resizing larger restores the search state cleanly.

### TC-38K — Calendar Event Edit timezone foundation

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode or a cache-backed calendar fixture.
2. Press `3` or `F4` to open Calendar, then press `Enter` to open full Event Detail.
3. Press `e` to open Event Edit, change title, location, start/end, and event timezone fields, then capture the edit view.
4. Confirm the preview shows local time, event timezone, at least one alternate timezone, and a visible date-crossing note when applicable.
5. Type shortcut-looking text such as `1234 hjkl` into the title/location fields, move the cursor with left/right arrows, insert text in the middle, and confirm the editor keeps focus without switching tabs or moving calendar ranges.
6. Open the timezone picker from Start TZ, End TZ, and Display TZs; search, scroll with up/down, apply one endpoint timezone, and toggle at least one display timezone.
7. Press `Esc` to cancel once, then reopen Event Edit and press `Ctrl+S` to save.
8. Confirm the updated cached event appears in the Calendar list/detail without requiring a provider fetch.
9. In a fresh demo, select Lunch in Week and press n. Type 1, q and Space, then Tab to Attendees. At 80×24 and 220×50, check that the conflict is visible alongside the field. Only the All day field advertises Space as a toggle. Cancel and confirm no event was added.

**Expect:**
- Event Edit uses Herald's form/settings pattern with focused fields, validation rows, compact controls, and a live timezone preview.
- Focused text fields show cursor-aware editing; printable digits, letters, arrows, and `h/j/k/l` stay inside the active field unless a picker is open.
- Picker-backed fields show a visible contextual hint such as `enter: open timezone picker`, so the Enter action is discoverable before the user tries it.
- Timezone picker rows are searchable and selectable for Start TZ, End TZ, and Display TZs while manual timezone text remains accepted.
- The primary event timezone field is near the start/end fields and saving a timezone is explicit; alternate display timezones are preview-only.
- Unsaved changes, validation errors, cancel, and cache-backed save success are visible to the user.
- The edit boundary writes through the configured mutation backend when available, keeps provider/cache state scoped by EventRef, and does not expose provider IDs, raw ETags, CalDAV URLs, OAuth details, or daemon/MCP internals in the TUI.
- Literal `e` typed in Compose, search prompts, and editor-like text fields remains text instead of opening Event Edit.
- At `50x15`, the minimum-size guard appears instead of clipped Event Edit chrome, and resizing larger restores the edit state cleanly.

### TC-38L — Calendar provider save and RSVP foundation

This case covers the first provider-backed mutation slice after the local/cache Event Edit model is stable. It proves edited events and RSVP responses write through the selected calendar provider before updating Herald's cache, while keeping failure and recurrence scope visible.

**Lane:** A, B when calendar provider fixtures are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode and a deterministic provider-backed calendar fixture using the local Google Calendar and CalDAV test harnesses.
2. Press `3` or `F4` to open Calendar, then press `Enter` to open full Event Detail.
3. Press `e`, change title/location/timezone fields, and press `Ctrl+S`.
4. Confirm the provider mutation succeeds before the cached event detail/list/search rows update.
5. Repeat with a fixture that forces a provider failure; confirm Event Edit stays open, the unsaved changes remain visible, and cached event rows do not change.
6. From Event Detail, press the RSVP response key and confirm the selected attendee response updates through the provider and then the cache.
7. Repeat text-entry checks in Compose, search prompts, and editor-like fields to confirm literal RSVP/edit shortcut keys remain text there.

**Expect:**
- Successful Event Edit saves call the provider mutation boundary first, refresh the cached scoped event only after success, and show a compact success status.
- Provider failures are explicit to the user, keep the edit open with unsaved values intact, and do not overwrite cached event rows.
- RSVP changes update attendee response state through the provider, then repaint Event Detail and source-scoped search rows from the saved event.
- Recurring events show an explicit `this event` recurrence-scope label for the first mutation slice; broader recurrence editing remains unavailable.
- Event Detail and Event Edit still hide provider event IDs, CalDAV URLs, raw sync tokens, raw ETags, OAuth details, and daemon/MCP mutation APIs.
- Literal `e` and the RSVP response shortcut typed in Compose, search prompts, and editor-like text fields remain text instead of firing calendar mutations.

### TC-38U — Calendar event create, update, delete, and Screen 06 edit parity

This case covers the provider-backed event creation and deletion slice plus the Screen 06 edit/create surface. It proves users can create, edit, and delete events from Calendar while a color side-by-side comparison shows the implemented Event Edit UI beside the proposed reference mockup.

**Lane:** A, B when calendar provider fixtures are available
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic provider-backed calendar fixture with at least one writable calendar collection and one read-only subscribed Google calendar such as `Holidays in United States`.
2. Press `3` or `F4` to open Calendar, select the read-only calendar in the rail, then press `Ctrl+N` or `n` in the default profile; confirm Create Event opens on an available writable calendar rather than targeting the read-only collection. Repeat in the Emacs profile and confirm `n` opens Create Event while `Ctrl+N` keeps moving down.
3. Repeat with a fixture that has no writable calendar collections; press `n` and confirm Create Event does not open and the status explains that a writable calendar source is required.
4. Confirm Create Event shows Calendar, Title, Location, Start, End, Start TZ, End TZ, Display TZs, All day, Attendees, Recurrence, Reminders, Notes, Preview, Timezone preview, Conflict check, and Recurrence preview.
5. Focus the Calendar field, press `Enter`, and confirm the writable-calendar picker opens with the active account's calendars listed before calendars from other configured accounts; select a non-current-account writable calendar and confirm the draft preview updates to that calendar.
6. Confirm explicitly read-only calendars such as subscribed holidays remain visible for browsing/filtering but do not appear as create targets in the form picker.
7. Fill title/start/end fields, move the cursor within the fields, and verify digits, arrows, and `h/j/k/l` do not switch tabs or move the calendar range while Create Event is active.
8. Use the timezone picker, attendee contact autocomplete, recurrence dropdown, reminder multi-select, and mini calendar picker; confirm each selection updates the draft while manual text entry still works.
9. Press `Ctrl+S`; confirm the event appears in Agenda, Detail, Search, and Cross-Source Search only after provider success and carries the selected calendar's source-scoped ref.
10. Open the created event, press `e`, edit a visible field, set different start/end timezones such as `America/Los_Angeles` and `Asia/Tokyo`, press `Ctrl+S`, and confirm the provider/cache update path preserves the event's source-scoped ref and both endpoint timezones.
11. Force a Google Calendar authorization or missing-write-scope error, press `Ctrl+S`, and confirm Event Create/Edit stays open with unsaved values plus an `r: reconnect` action.
12. Press `Delete` or `D` from Calendar browse/detail, confirm the Delete Event screen names the event and shows `y: delete` plus `esc: cancel`, then press `y`.
13. Confirm the event disappears from Agenda, Detail, Search, and Cross-Source Search only after provider success; repeat a forced provider failure and confirm the cached row remains.
14. Enter notes containing HTML or Markdown, then confirm the edit preview renders readable note text instead of raw tags or formatting markers.
15. Capture the implemented Create/Edit Event screen in color with `env -u NO_COLOR TERM=xterm-256color COLORTERM=truecolor HERALD_THEME=sonokai-signal`.
16. Produce a color side-by-side image with `docs/superpowers/specs/2026-05-23-calendar-tui-roadmap-assets/06-event-edit-timezones.png` on the left and the implemented Herald UI on the right.

**Expect:**
- Create, update, and delete use provider-backed mutation boundaries first and update or invalidate cached rows only after success.
- Read-only calendar collections remain visible for browsing/filtering; Create Event automatically uses an available writable calendar, and update/delete/RSVP mutations still reject known read-only targets.
- Google Calendar authorization or missing-write-scope failures keep the draft open and expose a reconnect action without leaking raw provider details.
- Delete always requires confirmation in the Calendar TUI and never runs from a text-entry surface.
- Default Calendar hints advertise `Ctrl+N/n` for create, Emacs Calendar hints advertise `n` for create while preserving `Ctrl+N` movement, and pane cycling remains `Tab`/`Shift+Tab`.
- Event Edit/Create follows the Screen 06 structure closely enough that the color side-by-side comparison can be reviewed without relying on prose.
- Event Edit/Create owns text input modally: tab switching, calendar range movement, and browse navigation do not fire while editing fields or picker search.
- Event Create shows a contextual Enter hint for the Calendar field, lists only writable create targets, orders current-account calendars first, and allows choosing writable calendars from other accounts.
- Event Edit/Create shows contextual Enter hints for calendar, date, timezone, recurrence, reminder, and contact-selection fields.
- Calendar, timezone, attendee, recurrence, reminder, and mini calendar pickers are keyboard-selectable, searchable where relevant, and reversible with `Esc`; text fallbacks remain parseable for advanced values.
- Start and end timezones can differ for travel events; Google Calendar, CalDAV, cache, daemon, and MCP preserve those endpoint-specific zones.
- HTML and Markdown notes render in the edit preview with readable paragraphs/lists/links rather than raw provider markup.
- Daemon and MCP create/update/delete tools route through the same scoped mutation semantics as the TUI.
- At `50x15`, the minimum-size guard appears instead of clipped create/edit/delete chrome, and resizing larger restores the same modal state.

### TC-38U.1 — Selection after calendar deletion (#99)

Deletion must leave the visible schedule, drawer and next mutation target on the same event. This guards against a hidden event elsewhere in the loaded date range becoming the next edit/delete target.

- [ ] In Day, Week and 3-Day, delete the second of two visible events with an unrelated later event also loaded; confirm the remaining visible event owns the drawer and next Edit/Delete.
- [ ] Delete the last visible event; confirm the drawer clears and Enter/Edit/Delete do not target the unrelated event.
- [ ] Delete an earlier event while another event is selected; preserve the selected identity despite list index shifts.
- [ ] Preserve search-result selection, read-only checks, provider-failure behavior and confirmation requirements.
- [ ] Verify demo TUI and SSH at 220×50, 80×24 and 50×15; verify MCP mutation regression coverage.

### TC-38M — Calendar mutation conflict and recurrence-scope safety

This case covers the next provider-backed mutation hardening slice. It proves stale provider revisions and unsupported recurrence scopes fail visibly without rewriting cached calendar state or silently applying a broader recurrence edit than the user requested.

**Lane:** A, B when calendar provider fixtures are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode and a deterministic provider-backed calendar fixture whose cached event ETag is stale relative to the provider.
2. Press `3` or `F4` to open Calendar, press `Enter` for Event Detail, then press `e` to open Event Edit.
3. Change any editable field and press `Ctrl+S`.
4. Confirm Event Edit stays open, the unsaved values remain visible, the status names a provider conflict, and the cached event row remains unchanged.
5. Repeat the conflict path for RSVP from Event Detail.
6. Exercise a recurring event and confirm the only available mutation scope is explicitly labeled `this event`; unsupported wider scopes are rejected instead of being silently downgraded.

**Expect:**
- Provider `409 Conflict` or `412 Precondition Failed` responses map to a typed calendar mutation conflict that callers can detect without exposing raw provider URLs, ETags, sync tokens, or OAuth details.
- Conflict failures keep Event Edit open with unsaved values intact and leave cached agenda/detail/search rows unchanged.
- RSVP conflict failures show a compact conflict status and leave cached attendee response state unchanged.
- Unsupported recurrence scopes fail before provider mutation and do not update cache.
- `this event` remains the only advertised recurring-event mutation scope until broader recurrence editing is deliberately implemented.
- At `50x15`, the minimum-size guard appears instead of clipped conflict or recurrence-scope chrome, and resizing larger restores the edit state cleanly.

### TC-38N — Calendar selected attendee and recurrence edits

This case covers the selected calendar mutation slice that extends Event Edit beyond title, time, timezone, location, and notes. It proves attendee-list and this-event recurrence-rule edits stay visible, provider-backed, cache-safe, and bounded.

**Lane:** A, B when calendar provider fixtures are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic provider-backed calendar fixture with at least one event that has attendees and an `RRULE`.
2. Press `3` or `F4` to open Calendar, press `Enter` for Event Detail, then press `e` to open Event Edit.
3. Confirm Event Edit shows editable `Attendees` and `Recurrence` fields without exposing provider IDs, ETags, CalDAV URLs, raw sync tokens, OAuth details, or daemon/MCP mutation APIs.
4. Change the attendees field using semicolon-separated entries such as `Mina Park <mina@example.com> accepted; ops@example.com tentative optional`.
5. Change the recurrence field using provider-style recurrence lines such as `RRULE:FREQ=WEEKLY;BYDAY=TU,TH`, then press `Ctrl+S`.
6. Confirm the saved Event Detail, Calendar list/search rows, and provider-backed cache state reflect the edited attendee list and recurrence summary only after provider success.
7. Repeat with provider failure or stale revision and confirm unsaved attendee/recurrence edits remain visible while cached rows stay unchanged.

**Expect:**
- Event Edit renders attendee and recurrence fields in the same compact form language as the existing title/time/timezone fields.
- Attendee edits preserve name, email, RSVP state, and optional markers in a keyboard-editable text format.
- Recurrence edits are limited to this-event recurrence rules; broader recurrence-scope edits and create-event flows remain deferred.
- Save success, provider failure, recurrence scope, and timezone preview remain explicit to the user.
- Literal attendee/recurrence text typed in Compose, search prompts, and editor-like text fields remains text instead of firing calendar edit actions.
- At `50x15`, the minimum-size guard appears instead of clipped selected-mutation chrome, and resizing larger restores the edit state cleanly.

### TC-38O — Calendar selected reminder edits

This case covers the selected reminder mutation slice in Event Edit. It proves reminder override edits use the same provider-backed, cache-after-success path as other calendar mutations without introducing create-event UI or broader recurrence editing.

**Lane:** A, B when calendar provider fixtures are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic provider-backed calendar fixture with at least one event that has reminder overrides.
2. Press `3` or `F4` to open Calendar, press `Enter` for Event Detail, then press `e` to open Event Edit.
3. Confirm Event Edit shows an editable `Reminders` field without exposing provider IDs, ETags, CalDAV URLs, raw sync tokens, OAuth details, or daemon/MCP mutation APIs.
4. Change the reminders field using semicolon-separated entries such as `popup 10m; email 1h`, then press `Ctrl+S`.
5. Confirm the saved Event Detail, Calendar list/search rows, and provider-backed cache state reflect the edited reminder overrides only after provider success.
6. Repeat with provider failure or stale revision and confirm unsaved reminder edits remain visible while cached rows stay unchanged.

**Expect:**
- Event Edit renders reminder overrides in the same compact form language as title/time/timezone/attendee/recurrence fields.
- Reminder edits preserve method and minutes-before-event in a keyboard-editable text format.
- Reminder editing stays scoped to existing events; create-event flows and broader recurrence-scope edits remain deferred.
- Save success, provider failure, recurrence scope, and timezone preview remain explicit to the user.
- Literal reminder text typed in Compose, search prompts, and editor-like text fields remains text instead of firing calendar edit actions.
- At `50x15`, the minimum-size guard appears instead of clipped reminder-edit chrome, and resizing larger restores the edit state cleanly.

### TC-38P — Calendar Meeting Prep command-center foundation

This case covers the first read-only command-center slice after Cross-Source Search. It proves Event Detail can open a Meeting Prep view that blends selected-event context with related cached mail and nearby cached events without direct provider reads or mutations.

**Lane:** A, B when mail and calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic fixture with a calendar event and at least one cached email sharing the event title, organizer, attendee, or location.
2. Press `3` or `F4` to open Calendar, then press `Enter` for Event Detail.
3. Press `p` to open Meeting Prep and capture the view.
4. Confirm the view lists the selected event, related cached mail, nearby cached events, and the visible query terms used for matching.
5. Press `Esc` and confirm Herald returns to Event Detail without losing the selected event.
6. Type literal `p` in Compose, Calendar Search, and editor-like prompts and confirm it stays text.

**Expect:**
- Meeting Prep is read-only and cache-backed; it does not directly call IMAP, Google Calendar, or CalDAV providers.
- Related mail shows sender, subject, folder/account context, and time without exposing provider UIDs, raw event IDs, CalDAV URLs, sync tokens, raw ETags, OAuth details, or mutation controls.
- Nearby events show event title, time, and calendar/source labels without exposing provider internals.
- `Esc` returns to Event Detail, and `r` refreshes Meeting Prep context for the same selected event.
- Literal `p` typed in Compose, search prompts, and editor-like text fields remains text instead of firing Meeting Prep.
- At `50x15`, the minimum-size guard appears instead of clipped Meeting Prep chrome, and resizing larger restores the prep state cleanly.

### TC-38Q — Calendar Travel Buffer command-center foundation

This case covers the next read-only command-center slice after Meeting Prep. It proves Event Detail can open a Travel Buffer view that blends selected-event context with cached travel-related mail and nearby event gaps without direct provider reads or calendar mutations.

**Lane:** A, B when mail and calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic fixture with a calendar event that has a real location plus cached travel mail such as itinerary, train, hotel, airport, or rideshare context.
2. Press `3` or `F4` to open Calendar, then press `Enter` for Event Detail.
3. Press `b` to open Travel Buffer and capture the view.
4. Confirm the view lists the selected event, buffer suggestions, travel-related cached mail, nearby event gaps, and the visible query terms used for matching.
5. Press `Esc` and confirm Herald returns to Event Detail without losing the selected event.
6. Type literal `b` in Compose, Calendar Search, and editor-like prompts and confirm it stays text.

**Expect:**
- Travel Buffer is read-only and cache-backed; it does not directly call IMAP, Google Calendar, or CalDAV providers.
- Buffer suggestions name the reason for extra time, such as travel mail signals or tight nearby-event gaps, without silently changing the calendar.
- Related mail shows sender, subject, folder/account context, and time without exposing provider UIDs, raw event IDs, CalDAV URLs, sync tokens, raw ETags, OAuth details, or mutation controls.
- Nearby events show event title, time, and calendar/source labels without exposing provider internals.
- `Esc` returns to Event Detail, and `r` refreshes Travel Buffer context for the same selected event.
- Literal `b` typed in Compose, search prompts, and editor-like text fields remains text instead of firing Travel Buffer.
- At `50x15`, the minimum-size guard appears instead of clipped Travel Buffer chrome, and resizing larger restores the buffer state cleanly.

### TC-38R — Calendar AI Summary command-center foundation

This case covers the final read-only command-center slice after Travel Buffer. It proves Event Detail can open an AI Summary view that blends selected-event context with cached related mail and nearby cached events without direct provider reads or calendar mutations.

**Lane:** A, B when mail and calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic fixture with a calendar event, cached related mail, and nearby cached events.
2. Press `3` or `F4` to open Calendar, then press `Enter` for Event Detail.
3. Press `s` to open AI Summary and capture the view.
4. Confirm the view lists the selected event, summary bullets, action items, source counts, and the visible query terms used for matching.
5. Press `Esc` and confirm Herald returns to Event Detail without losing the selected event.
6. Type literal `s` in Compose, Calendar Search, and editor-like prompts and confirm it stays text.

**Expect:**
- AI Summary is read-only and cache-backed; it may use the configured AI client to summarize cached context, but it does not directly call IMAP, Google Calendar, or CalDAV providers.
- When AI is unavailable or errors, the deterministic cached fallback still renders bounded summary bullets instead of leaving the view blank.
- Summary bullets and action items reference cached mail/event context without exposing provider UIDs, raw event IDs, CalDAV URLs, sync tokens, raw ETags, OAuth details, or mutation controls.
- `Esc` returns to Event Detail, and `r` refreshes AI Summary context for the same selected event.
- Literal `s` typed in Compose, search prompts, and editor-like text fields remains text instead of firing AI Summary.
- At `50x15`, the minimum-size guard appears instead of clipped AI Summary chrome, and resizing larger restores the summary state cleanly.

### TC-38S — Calendar design parity rail, range headers, and screen comparisons

This case covers the design-parity pass for the Calendar reference screens `01` through `04`. It proves the real Herald app visually tracks the reference mockups closely enough to compare side-by-side while preserving Herald terminal constraints and source-platform redaction.

**Lane:** A, B when calendar cache rows are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in deterministic demo mode with `HERALD_THEME=sonokai-signal`.
2. Press `3` or `F4` to open Calendar, then capture Agenda List, Week Time-Grid, Day Agenda, and 3-Day Command.
3. For each screen, capture a real app PNG and place it beside the corresponding reference mockup from `docs/superpowers/specs/2026-05-23-calendar-tui-roadmap-assets/`.
4. In each view, confirm the left calendar rail groups calendars by account/provider, shows colored calendar markers, and allows toggling visible calendars without exposing provider internals.
5. In each view, confirm the mini month bolds days with visible events while empty days stay regular weight and the selected day remains readable.
6. In each view, confirm the top range header states the active day, week, 3-day window, or agenda range and advertises `h/l` plus left/right movement.
7. Press `h/l`, left/right, `tab`, `shift+tab`, `ctrl+u`, and `ctrl+d` in the main schedule and inspector/drawer panels.
8. Resize to `50x15`, then back to `80x24` and `220x50`.

**Expect:**
- Side-by-side report evidence shows the real Sonokai Signal app is visually close to the reference mock in layout, density, panel proportions, source rail, range header, and color-marker treatment.
- Intentional differences are limited to terminal constraints, Herald navigation conventions, available provider data, and accessibility/readability requirements.
- Calendar rails never expose provider event IDs, CalDAV URLs, sync tokens, ETags, OAuth details, or raw scoped refs.
- The mini month bolds event-bearing days, keeps no-event days at regular weight, and hidden calendar filters remove their event-day emphasis.
- `up/down` and `j/k` traverse visible events across day boundaries where the active screen shows multiple days; Day Agenda can move to the next or previous day with visible events from the boundary row.
- `ctrl+u/ctrl+d` page the focused panel, and optional PageUp/PageDown aliases behave the same when the terminal reports them.
- `q`, `ctrl+c`, settings, logs, chat, help, and tab switching keep the global Herald behavior from Calendar focus.
- At `50x15`, the minimum-size guard or compact fallback appears instead of clipped calendar chrome, and resizing larger restores the same Calendar view.

### TC-38T — Calendar notes, RSVP, and invitation actions

This case covers the interaction polish required after the design-parity screens are visible. It proves HTML notes are readable, RSVP is explicit, pending events are highlighted, and email invitations can be routed into a chosen writable calendar.

**Lane:** A, B when calendar cache rows and invitation mail fixtures are available
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch demo mode or a deterministic fixture with HTML calendar notes, Markdown notes, a pending RSVP event, and an email containing `text/calendar` or an `.ics` attachment.
2. Open Calendar and navigate through Week, Day, 3-Day, Agenda, full Event Detail, Search, and Cross-Source Search.
3. Confirm the event with attendee RSVP `needs-action` is visibly marked in every calendar list/detail surface.
4. Open the RSVP action picker and choose accept, tentative, and decline against the deterministic provider or demo mutation boundary.
5. Open the event with HTML notes and confirm notes render as readable terminal text with paragraphs, lists, links, meeting URLs, dial-in numbers, and emphasis.
6. Return to Timeline, open the invitation email, and confirm the preview header action row advertises `i create calendar event` beside the existing unsubscribe, attachment, and hide-future-mail affordances.
7. Trigger Create Calendar Event, choose a configured writable calendar from the picker when more than one exists, and confirm duplicate ICS UIDs offer update or skip instead of silently duplicating events.

**Expect:**
- Raw HTML tags do not appear in completed calendar notes surfaces.
- RSVP actions are explicit, provider-backed where available, and update cached state only after provider/demo success.
- Read-only calendars show RSVP state but disable response actions with a visible reason.
- Invitation emails expose Create Calendar Event only when a parseable invitation exists, and mail-only or no-writable-calendar sessions explain why the action is unavailable.
- ICS parsing preserves summary, description, location, start/end, timezone, organizer, attendees, recurrence, attachments, reminders, UID, and sequence/revision where present.
- Literal RSVP and invitation shortcut characters typed in Compose, search prompts, and editor-like text fields remain text instead of firing calendar actions.
- At `50x15`, RSVP and invitation modals or pickers show the minimum-size guard or compact fallback instead of clipped controls.

### TC-39 — First-run wizard chrome and size guard

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald with a missing temp config path.
2. Capture the account-selection step at each size.
3. Resize down to `50x15`.

**Expect:**
- Wizard uses Herald-branded chrome rather than raw unframed form output.
- Copy clearly distinguishes browser-based Google setup from credential-based mail providers.
- Default account choices include Gmail OAuth, Standard IMAP, Gmail IMAP App Password, ProtonMail Bridge, Fastmail, iCloud, and Outlook, without experimental labels on IMAP-based presets.
- At `220x50` and `80x24`, the form is centered and fully readable.
- At `50x15`, Herald shows the minimum-size resize message instead of clipped fields.

### TC-40 — Standard IMAP credentials stay labeled and navigable

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. From the first-run wizard, choose `Standard IMAP`.
2. Advance to the credentials step.
3. Capture before and after moving focus through the first three inputs.
4. Press `Esc` from the empty credentials step and capture the result.
5. Return to the credentials step, press `Shift+Tab` from the first control, and capture the result.

**Expect:**
- The active top input still has visible context; the user can tell it is the email field.
- `Password`, `IMAP Host`, `IMAP Port`, `SMTP Host`, and `SMTP Port` remain readable.
- Hints match the current control.
- `Esc` returns to the previous wizard screen without showing required-field validation errors for the empty credentials form.
- `Shift+Tab` can cross back to the previous wizard screen without showing required-field validation errors for the empty credentials form.
- At `50x15`, Herald falls back to the minimum-size guard rather than clipping later fields off-screen.

### TC-40A — IMAP presets are pre-populated

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. From the first-run wizard, choose `ProtonMail Bridge`.
2. Capture the credentials step.
3. Repeat for Fastmail, iCloud, Outlook, and Gmail advanced server settings.

**Expect:**
- ProtonMail Bridge shows `127.0.0.1`, IMAP port `1143`, and SMTP port `1025` in editable fields before the user types.
- Fastmail, iCloud, Outlook, and Gmail advanced fields show their known IMAP/SMTP host and port defaults before the user types.
- Editing any preset field keeps the user's manual value unless the field is blank or still matches the previous preset.

### TC-41 — Gmail OAuth express path and IMAP guidance

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald with a missing temp config path.
2. Capture the account-selection step and confirm Gmail OAuth is visible alongside IMAP provider choices.
3. Choose `Gmail (IMAP + App Password)`.
4. Capture the Gmail IMAP guidance step.
5. Toggle advanced server editing and capture again.
6. Return to Account Type, choose `Gmail OAuth`, and capture the compact Google account guidance and wait screen.
8. Simulate or perform Google consent cancellation and capture the resulting setup error state.
9. Simulate an OAuth wait timeout and capture the guidance state.

**Expect:**
- Gmail OAuth is visible in default first-run onboarding.
- The Gmail OAuth provider step shows Mail enabled, Google Calendar enabled by default, optional Google identity, and no IMAP/SMTP host/port fields.
- The Gmail OAuth provider step does not add a separate `Connect Google` button; completing the step starts the access verification flow.
- The OAuth wait screen remains centered and shows an unboxed browser-auth prompt: `Click: [here] or copy this link to the browser:`, where `[here]` is an OSC 8 terminal hyperlink and a short `http://localhost:<port>/authorize` URL remains visible for copying.
- OAuth wait hints include local cancel behavior, and `Esc`/`q` cancellation returns a clear "settings were not saved" result.
- Google consent cancellation reports authorization cancelled, does not write the config file, and returns to the populated Google account setup so the email can be corrected.
- OAuth timeout mentions that Google test-app screens require choosing `Continue` and that `Back to safety` does not authorize Herald.
- Gmail IMAP guidance includes Gmail server defaults and links or copy for IMAP/App Password setup.
- Gmail IMAP is described as the fallback app-password setup path, with a note that Workspace may require OAuth.
- Advanced server fields are hidden until explicitly requested.

### TC-41G — Gmail API OAuth core source

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

This case covers the Gmail API mail source behind Gmail OAuth. It proves the transport swap remains invisible to normal mail workflows while preserving Gmail IMAP app-password setup as a compatibility path.

**Steps:**
1. Configure a Gmail OAuth source that normalizes to a Gmail mail source with `provider: gmail` and Google token metadata. Older `provider: gmail_api` configs remain a compatibility alias.
2. Launch Herald and open Timeline on `INBOX`.
3. Open a message preview, mark it read/unread, star/unstar it, archive or trash a test message, and send a harmless self-addressed test message.
4. Repeat setup with Gmail IMAP App Password, and verify older `provider: gmail_api` configs still open through the Gmail API compatibility alias.

**Expect:**
- Gmail API OAuth uses narrower Gmail API mail access for core sync, body reads, mutations, and send.
- Gmail API OAuth draft autosave, list, edit, discard, and direct send use Gmail API draft endpoints without exposing raw draft IDs.
- Gmail API OAuth repeats Timeline sync using Gmail history polling when a cursor exists, falls back cleanly when Gmail reports the cursor is too old, and reflects smoke-created read/star/trash changes without exposing provider cursor IDs.
- Gmail API OAuth handles paginated list/draft/history responses, bounded provider retry for 429/5xx, and CC/BCC plus attachment MIME sends without changing visible Compose behavior.
- Timeline, preview, search, compose send, and scoped refs behave the same as other mail sources and do not expose raw Gmail message IDs, label IDs, OAuth tokens, or provider URLs.
- Delete moves the message to Gmail Trash rather than permanently deleting it.
- Gmail App Password still routes through the IMAP adapter; `provider: gmail_api` remains accepted only as a compatibility alias for the Gmail API adapter.

### TC-41A — First-run validates account before preferences

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch first-run setup with a missing temp config path.
2. Configure a provider with intentionally failing IMAP credentials and valid-looking SMTP fields.
3. Attempt to connect the account and capture the validation result before any AI, sync, theme, keyboard, or signature steps appear.
4. Repeat with valid-looking IMAP fields and intentionally failing SMTP credentials.
5. Repeat with mock or live valid IMAP and SMTP credentials.

**Expect:**
- The wizard shows a validation-in-progress state immediately after the account details step.
- Validation progress and failure states render inside the Herald setup box, not as unstyled terminal text.
- If IMAP fails, the config path remains missing or empty, the user sees a clear IMAP failure, and Enter returns to the populated credential step.
- If SMTP fails, the config path remains missing or empty, the user sees a clear SMTP failure, and Enter returns to the populated credential step.
- If both pass, Herald advances to optional preferences; the final save writes the validated config and proceeds to the inbox.
- At `50x15`, validation and error states use the minimum-size guard rather than clipped modal content.

### TC-41B — First-run AI defaults and advanced preference scoping

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Complete or mock a successful account validation so the first-run preferences step opens.
2. Capture the compact Advanced settings review with Theme, AI, Keyboard, Offline Cache, Signature, `Enter Herald`, and `Customize setup`.
3. Choose `Customize setup`, capture the compact `AI Setup` preset chooser, then select `Ollama local default` and capture the generated chat and embedding defaults.
4. Select `Advanced manual config`, capture separate `Chat Role` and `Embedding Role` selectors plus the Ollama and OpenAI-compatible vendor fields.
5. In advanced manual config, configure OpenAI-compatible chat while switching embeddings between `OpenAI / compatible` and `Ollama local` without re-entering the OpenAI key/base URL.
6. Attempt to save Ollama settings with one missing chat model and one missing embedding model.
7. Repeat with both models installed or mocked as installed.
8. Continue through customized first-run preferences and capture the offline-cache, keyboard, theme, and signature steps.
9. Launch the in-app Settings panel and open `AI` and `Sync & Cleanup`.
10. Simulate an existing saved Ollama config whose model is no longer installed.

**Expect:**
- The compact AI setup chooser offers `Ollama local default`, `OpenAI default`, `Claude API default`, `OpenAI-compatible endpoint`, `AI disabled`, and `Advanced manual config` without forcing one provider through a serial wizard.
- Presets populate sensible chat and embedding assignments, while advanced manual config lets users configure vendors separately from the roles that use them.
- The default Ollama preset names `gemma3:4b` and `nomic-embed-text-v2-moe`, warns that the recommended defaults are comfortable with at least 16GB RAM, and says 8GB can work more slowly.
- Custom Ollama setup offers curated chat options including `gemma3:4b`, `qwen3.5:0.8b`, `llama3.2:1b`, `llama3.2:3b`, and a freeform custom model name, with downgrade guidance that flags `llama3.x` as weaker for translation.
- Custom Ollama setup offers curated embedding options including `nomic-embed-text-v2-moe`, `nomic-embed-text`, `all-minilm`, `mxbai-embed-large`, `bge-m3`, and a freeform custom model name.
- OpenAI-compatible setup defaults the chat model to `gpt-5.6-terra`, preserves explicit model names and custom base URLs, exposes an `OpenAI Embedding Model` default of `text-embedding-3-small`, and lets the user choose external OpenAI-compatible or local Ollama embeddings.
- Save appears on the last useful AI configuration screen when the terminal has room, rather than as a standalone AI-only screen.
- Missing first-run Ollama models block the final save, leave the config path missing or unchanged, and show exact `ollama pull <model>` commands in the setup chrome.
- Installed or mocked-installed Ollama models allow first-run setup to continue and save normally.
- A previously saved but now unavailable Ollama config does not block cached/offline startup; the status chip shows `AI down`, AI actions are disabled, Settings > AI shows install commands, and Save Disabled writes AI-off config.
- First-run preferences do not show `Poll Interval`, `Enable IMAP IDLE`, `Reclaim offline cache storage`, or `Auto-Cleanup Schedule`.
- In-app Settings still exposes those advanced controls under `Sync & Cleanup`.

### TC-41C — In-app account settings keep the previous account on validation failure

**Lane:** F
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald with a working demo or test config and open Settings with `S`.
2. Open `Accounts`, change the account to failing IMAP or SMTP values, and save.
3. Capture the error modal and then dismiss it.
4. Confirm the previous account view remains active and the original config file contents are unchanged.

**Expect:**
- Account settings show a validation-in-progress state before replacing runtime account state.
- Failed validation shows a compact centered error modal over the current Herald screen.
- The previous config/backend/SMTP client remain active after failure.
- Non-account settings categories still save normally without account validation.

### TC-42 — Missing, empty, and malformed config startup behavior

**Lane:** F
**Sizes:** `220x50`

**Steps:**
1. Launch Herald with a missing temp config file.
2. Launch Herald with an empty temp config file.
3. Launch Herald with a non-empty malformed temp config file such as `credentials:`.

**Expect:**
- Missing config launches onboarding.
- Empty or whitespace-only config also launches onboarding.
- Non-empty malformed config fails with a direct validation/load error and does not overwrite the file with onboarding output.

### TC-43 — Timeline preview exposes unsubscribe and Hide Future Mail in context

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open Timeline and select an email whose loaded body exposes `List-Unsubscribe`.
2. Open the email preview and capture the preview plus the bottom hint bar.
3. Open a second Timeline preview whose loaded body does not expose `List-Unsubscribe`.
4. Capture the preview plus the bottom hint bar again.
5. In automated virtual-lab coverage, use `ScenarioUnsubscribeHeaders` and assert the `one-click`, `mailto`, and `no-header` fixture variants.

**Expect:**
- The preview header includes `Tags:` and `Actions:` rows.
- With `List-Unsubscribe`, the preview metadata and hint bar both advertise `u: unsubscribe` and `H: hide future mail`.
- Without `List-Unsubscribe`, the preview metadata and hint bar do not advertise `u`, but still advertise `H: hide future mail`.
- End-user copy does not use `hard unsubscribe` or `soft unsubscribe`.
- Virtual-lab assertions do not contact live or external unsubscribe endpoints; they only prove parsed-header availability and visible affordances.
- A first-time user can identify the available list/sender action from the preview itself without prior knowledge.

### TC-44 — Timeline sender/domain groups preserve cleanup actions

**Lane:** A, B, G
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Open Timeline and press `G` until sender grouping is active.
2. Capture the grouped list and hint bar.
3. Press `G` again until domain grouping is active and capture the grouped list.
4. Open a grouped row preview for an email whose loaded body exposes `List-Unsubscribe` and capture the preview plus the hint bar.
5. Open a grouped row preview for an email whose loaded body does not expose `List-Unsubscribe` and capture again.
6. In automated virtual-lab coverage, use `ScenarioUnsubscribeHeaders` and assert the same `one-click`, `mailto`, and `no-header` availability rules as normal Timeline.

**Expect:**
- Sender and domain grouped rows are visible in Timeline without a Cleanup tab.
- Grouped Timeline previews include `Tags:` and `Actions:` rows in the preview header.
- Grouped Timeline previews use the same availability rules as normal Timeline preview: `u` appears only when `List-Unsubscribe` exists, while `H` remains visible when a sender exists.
- Delete/archive confirmations describe sender/domain groups instead of threads.
- End-user copy does not use `hard unsubscribe` or `soft unsubscribe`.
- Virtual-lab assertions do not contact live or external unsubscribe endpoints; daemon/MCP one-click execution is covered separately with a local test server.

### TC-49 — Email preview hides long link destinations behind OSC 8 labels

**Lane:** A
**Sizes:** `220x50`, `80x24`

**Steps:**
1. Launch Herald in demo mode.
2. Open Timeline and search for `Example: Link rendering stress preview`.
3. Open the Taskpad demo email preview.
4. Capture plain text and ANSI output at `220x50`.
5. With mouse capture enabled, click the visible `Display in your browser` link label, then repeat with Ctrl held.
6. Hover over the visible `Display in your browser` label and capture the hover-active status bar and ANSI output.
7. Resize to `80x24`, scroll to the link section, hover the same visible label, and capture plain text and ANSI output again.

**Expect:**
- Visible preview text shows readable labels such as `Display in your browser` and `Taskpad logo`.
- Long destination fragments such as `eyJmaXJ`, `_next/static/media`, and `abcdefghijklmnopqrstuvwxyz0123456789` do not appear in visible preview text.
- ANSI captures include OSC 8 hyperlink sequences for the hidden destination URLs.
- Hovering a visible OSC 8 label applies a width-preserving highlight to that label and shows a short sanitized `Link:` destination preview in the status bar.
- Clicking or Ctrl-clicking the visible link opens the OSC 8 target through the terminal or the local fallback without first pressing `m`, and ordinary mouse navigation remains enabled afterward.
- The preview panel and hint bar still fit at both sizes, with no link text bleeding past panel borders or layout shift when hover enters or leaves.

### TC-49A — Shared HTML Markdown previews across surfaces

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode.
2. Open Timeline and search for `Example: Rich HTML rendering showcase`.
3. Open the split preview, capture it, then press `z` and capture full-screen mode.
4. Press `G` to cycle sender/domain grouping, locate the same sender/message, and capture the grouped Timeline preview.
5. Open Contacts, select `Preview Lab`, open the `Example: Rich HTML rendering showcase` email inline, and capture the preview.
6. Resize to `80x24` and `50x15`, then back to `220x50`, capturing the affected preview surface at each size.

**Expect:**
- Timeline, grouped Timeline, Contacts, and full-screen previews all show the HTML-derived body rather than stale plain-text fallback.
- Visible preview text preserves readable structure: `HTML preview quality`, list bullets, `Open dashboard`, and `Remote status chart`.
- Long tracking URL fragments such as `abcdefghijklmnopqrstuvwxyz0123456789` and `utm_source=email` do not appear in visible preview text.
- `50x15` shows the minimum-size guard and resizing back restores a clean preview.

### TC-50 — Mouse navigation parity

**Lane:** A
**Sizes:** `220x50`, `120x40`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode with mouse capture enabled.
2. Click each top tab and confirm the active tab changes without typing into Compose fields.
3. Confirm the top tab row contains Timeline and Contacts in mail-only sessions, and adds Calendar only in calendar-enabled sessions.
3. In Timeline, click a visible single-message row to open preview, then wheel over the list and the preview.
4. In Timeline, click a collapsed thread root whose top email is not selected; confirm the preview opens for the top email and the thread stays collapsed. Click the same selected root again; confirm the thread expands.
5. In Timeline, click an expanded thread root whose top email is not selected; confirm the preview opens for the top email and the thread stays expanded. Click the same selected root again; confirm the thread folds.
6. In Timeline sender/domain grouping, click a grouped row and wheel over the list and preview regions.
7. Open Calendar, click a mini-month day, click an agenda/day/week/3-day event, then double-click the same selected event to open detail.
8. Click a Calendar rail checkbox to hide a calendar, restart with the same config, and confirm the visible-calendar selection is restored from `calendar.selected_calendars`.
9. Drag-select visible text in Timeline preview, Contacts detail/inline email preview, and full-screen preview; then click/wheel outside the selected preview text and confirm normal mouse navigation still works.
10. Click the sidebar when visible, then press `m` in Timeline, Contacts browse/preview, and Calendar to release mouse capture and press `m` again to restore it.
11. Resize to `50x15`, capture the minimum-size guard, then recover to a larger size.

**Expect:**
- Mouse click and wheel behavior matches the equivalent keyboard actions and never changes hidden state outside the clicked region.
- Timeline thread-root mouse clicks use two-step semantics: select/update preview first, then fold/unfold only when the top thread email is already selected.
- Preview wheel events scroll the body without moving the underlying list cursor.
- List wheel events move the focused list cursor and refresh an open preview when applicable.
- Preview drag selection is confined to visible read-only preview text and does not steal list clicks, wheel scrolling, Contacts search input, or Compose text entry.
- Calendar mouse clicks match keyboard parity: mini-month clicks move the active date/range, event clicks select rows without leaking provider IDs, double-clicking the same selected event opens detail, and rail checkbox clicks show/hide calendars.
- Calendar rail visibility persists in YAML as selected calendar keys and does not expose provider URLs, OAuth tokens, sync tokens, ETags, or event IDs.
- The `m` toggle releases and restores TUI mouse capture while keeping visual/copy modes coherent.
- The minimum-size guard still appears at `50x15` and recovery restores normal mouse-capable layouts.

### TC-51 — Themed VHS demo media and keypress overlay

**Lane:** A
**Sizes:** `220x50`, `80x24`, `50x15`, plus VHS `1920x1080`

**Steps:**
1. Build Herald and launch `./bin/herald --demo`; confirm no `Keys:` overlay is visible.
2. Launch `./bin/herald --demo --demo-keys`, then press `S`, `?`, `/` in help, `2`, `G`, `c`, `V`, down-arrow range extension, real shifted down-arrow when the terminal can send it, right arrow, left arrow, and `z` across the Timeline and grouped cleanup flows.
3. Confirm Compose text, Timeline search text, and rule/prompt editor text do not appear in the key overlay.
4. Run the focused media set with `HERALD_DOC_MEDIA_ONLY=showcase-settings-dark-pastel,showcase-help-dark-pastel,showcase-cleanup-manager-red-alert,showcase-cleanup-rule-editor-red-alert,showcase-range-selection-pastel-dark,showcase-large-preview-pastel-dark demos/generate-doc-media.sh`.
5. Run `vhs demos/guided-tour-dark-pastel.tape` and `vhs demos/cleanup-rules-red-alert.tape`.
6. Run `scripts/regenerate-theme-screenshots.sh jade-signal amber-furnace solar-paper tokyo-dusk` after visual theme changes; use `HERALD_THEME_SCREENSHOT_VIEW=timeline` or `HERALD_THEME_SCREENSHOT_VIEW=preview` only when refreshing one gallery lane, then inspect the generated PNGs before publishing docs.

**Expect:**
- The overlay is opt-in and appears only when demo media explicitly requests `--demo-keys`.
- Key labels are compact and normalized, including `S`, `?`, `/`, `2`, `G`, `c`, `Shift+Down`, `Right`, `Left`, and `z`.
- Text-entry surfaces preserve literal text and do not leak draft/search/editor contents into the overlay.
- The selected screenshots render with `Dark Pastel`, `Red Alert`, and `Builtin Pastel Dark`; the two GIFs render at high resolution without replacing every existing docs asset.
- Theme gallery screenshots render through Herald's own `-theme` flag and show readable Timeline and Preview chrome for each refreshed palette.
- Existing docs media instructions use `1` Timeline, `2` Contacts, `G` Timeline grouping, Settings Sync & Cleanup launchers, and `c` to open Compose.

### TC-52 — Preview load telemetry and offline cache policy

**Lane:** A/F
**Sizes:** `120x40`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode, dismiss onboarding, and open a Timeline preview.
2. Capture the split preview at `120x40` and `80x24`.
3. Press `G` to cycle sender/domain grouping and capture the grouped Timeline preview.
4. Open Settings, enter `Sync & Cleanup`, and inspect the `Offline Cache` selector. Confirm the selector uses compact policy labels without the longer helper paragraph and shows cleanup manager launchers.
5. Save each policy in turn: `Lightweight previews`, `Message bodies without attachments`, and `Full offline archive`.
6. In `Sync & Cleanup`, enable `Reclaim offline cache storage`, save, and confirm the reclaim prompt shows before/after byte estimates plus the preserved-data explanation.
7. Press `n`, repeat the action, then press `y` and confirm the status bar reports the reclaimed bytes and compaction result.
8. With debug logging enabled and without `-unsafe-logs`, wait for the active Timeline folder to finish loading and confirm the log records preview prewarming progress with private values masked, such as `Preview cache: 0/50 warming folder=?????????` followed by a completion summary. Use `-unsafe-logs` only when explicitly collecting local unredacted diagnostics.
9. Switch folders during prewarming and confirm stale prewarm progress does not continue warming the old folder.
10. Open a message with an attachment, then save the selected attachment.
11. Resize to `50x15`, then recover to `80x24`.

**Expect:**
- Timeline preview headers include a compact `Load:` row such as `Load: 42ms imap` or `Load: 2ms cache`.
- The `Load:` row never wraps or pushes body text outside the preview border at supported sizes.
- Setup wizard and Settings show the compact policy choices `Lightweight previews`, `Message bodies without attachments`, and `Full offline archive` without redundant explanatory copy inside the selector.
- Setup wizard keeps reclaim, poll interval, IMAP IDLE, and auto-cleanup out of onboarding; those advanced controls remain in Settings.
- Settings defaults to `Message bodies without attachments` for new configs and preserves the selected policy after saving.
- The reclaim action does not run silently: it estimates removable cached preview bytes, explains that preview text, headers, and attachment metadata stay cached, and waits for `y` before pruning and compacting.
- Reclaim under `lightweight` removes inline image and attachment bytes; reclaim under `no_attachments` removes only attachment bytes; reclaim under `preserve_all` reports no removable policy bytes.
- Lightweight cached previews render body text from cache without downloading attachment bytes.
- The preview prewarmer warms active-folder preview misses conservatively, one message at a time, skips already cached messages, and stops scheduling additional old-folder work after a folder switch.
- Attachment save fetches bytes on demand when preview only has metadata.
- `50x15` shows the minimum-size guard and resizing back restores a clean preview.

### TC-53 — macOS notifications and Herald deep-link activation

**Lane:** A/B
**Sizes:** `220x50`, `80x24`, `50x15`

**Steps:**
1. Launch Herald in demo mode with `--open 'herald://mail/message?folder=INBOX&message_id=<demo-message-id>'`.
2. Capture the activated Timeline preview at `220x50` and `80x24`.
3. Launch demo mode with `--open 'herald://mail/folder?folder=Newsletters'` and capture the selected folder.
4. Launch demo mode with `--open 'herald://mail/search?folder=INBOX&q=invoice'` and capture the populated Timeline search state.
5. Launch demo mode with `--open 'herald://mail/compose?to=friend%40example.com&subject=Hello'` and capture the Compose fields.
6. Resize the active deep-link state to `50x15`, then recover to `80x24`.
7. On macOS, trigger a fake notifier-backed new-mail event and click the delivered notification when Notification Center allows it.
8. On non-macOS, run the same notifier tests and confirm notification delivery degrades without changing TUI state or surfacing misleading click-through affordances.

**Expect:**
- Message deep links switch to Timeline, select the target folder, highlight the target message, and open its preview when the message exists.
- Folder deep links switch to Timeline and load the target folder without opening a stale preview.
- Search deep links switch to Timeline, populate the search prompt, run the search, and keep normal search escape behavior.
- Compose deep links open Compose with recipient and subject prefilled while preserving normal text-entry routing.
- New-mail notifications link to the message for a single new message and to the folder for multiple new messages.
- Sync-failure notifications link to the affected folder and do not replace the visible sync error status.
- Delete/archive, classification, and chat-result notifications are supported by config but remain disabled by default.
- `50x15` shows the minimum-size guard and resizing back restores the activated state cleanly.
- Non-macOS builds compile and either deliver platform-supported notifications without activation or no-op cleanly.

---

## Recommendations

Run the lanes in this order for bug-fix or refactor work:

1. Lane A at `220x50` and `80x24`
2. Lane B at `220x50` and `80x24`
3. Lane C with a healthy Ollama instance
4. Lane C with Ollama degraded or unavailable
5. Lane D SSH smoke
6. Lane E MCP smoke
7. Lane F onboarding when the change touches setup or config discovery

For UI-only changes, Lane A plus the relevant focused cases may be enough during iteration, but the post-completion report still needs at least one pass each of TUI, SSH, and MCP.

## TC-MOVE-68 — Move selected mail

Verify Timeline can move highlighted or selected messages into an existing folder without crossing account boundaries or losing failed selections. Use demo or the virtual mail lab rather than private mail.

- [x] Select messages with Space, press M, filter destinations, then Enter; the messages disappear from the source and appear in the destination.
- [x] Escape cancels without mutations; typing folder names does not trigger browse shortcuts.
- [x] Partial failure removes only successful selections and reports the failure; a retry targets remaining messages.
- [x] Mixed-account selections and drafts explain why they cannot be moved together; read-only inspection cannot mutate.
- [x] All keyboard profiles resolve mail.move; custom remaps appear in help and hints; Compose, search, and prompt editors preserve literal M.
- [x] Verify picker at 220×50 and 80×24, the minimum-size guard at 50×15, resize recovery, SSH, and MCP smoke.

## TC-IDENTITY-74: Account sending identities

Configured aliases let users choose a sender without changing the mailbox connection. Verify defaults, explicit selection, and draft recovery while keeping existing Compose content intact.

- [x] Configure two identities and a default in a single account; new Compose shows the default From identity.
- [x] Focus From with Shift+Tab from To; type part of a name/address to search and use arrows to select. Recipients, subject, body, and attachments stay intact.
- [x] Reply and forward retain the source account; reply uses a configured identity matching the original recipient when available.
- [x] Save and reopen a draft; its configured From identity survives, including an explicit choice of the primary account address.
- [x] Multi-account selection sends via the selected identity's source, with no cross-account alias leakage.
- [x] Existing configurations keep their prior sender and From-field behavior; invalid/duplicate aliases and unknown defaults produce config errors.
- [x] Check Compose at 220×50, 80×24 and 50×15, then recover; exercise an identity in demo and SSH without sending real mail.
- [x] At 80×24, open AI review with a configured From identity, then enable CC and BCC; headers, suggestion, changes, and Accept/Discard footer remain visible. Ctrl-modified hints say accept during review.

## TC-IDENTITY-SETTINGS-74: Manage sending identities

Account settings expose sending identities so aliases can be managed without editing YAML. Changes remain staged until explicitly saved, and preserve authentication, calendar sources, signatures, and other accounts.

- [x] Open Settings → Accounts → a mail account; Edit sending identities follows Include Google Calendar, without a top-level edit/identities selector. Calendar-only accounts do not offer mail identities.
- [x] Add and edit a name/address, reject malformed or duplicate addresses, choose the default, and remove an alias with confirmation. The primary sender cannot be removed.
- [x] Save and reopen; identities persist and are immediately available in Compose. Editing/removing a default updates it predictably.
- [x] Escape cancels an editor or discards the manager's unsaved changes without altering configuration; write errors retain edits for retry.
- [x] Verify literal input, long lists, 220×50, 80×24, 50×15 guard/recovery, and SSH/MCP smoke.

## TC-CRT-75: Amber CRT presentation

Amber CRT and Burnt Amber CRT pair readable warm terminal palettes with optional local static phosphor image effects. Presentation never changes source attachments, clipboard image bytes, remote-image consent, or transport fallbacks.

- [x] Select amber-crt or burnt-amber-crt in Theme Selection; verify foreground, selection, warnings and destructive confirmation remain readable.
- [x] Choose Image style: Follow theme, Original, Amber CRT, or Burnt Amber CRT; save/reopen and verify persistence. Original disables effects even with an amber theme; explicit styles work with other themes.
- [x] Open demo Step 5 image sampler in split and full-screen preview; static grain, scanlines and tracking distortion render without repeated processing on scroll.
- [x] Change styles while previewing, navigate between messages and resize; stale async results do not replace the current style. Originals remain available to copy/save/open links; SSH placeholders and image-off stay unchanged.
- [x] Reject invalid image styles; cap decoded pixels, output size and cache memory. Unsupported or oversized images safely retain original rendering behavior.
- [x] Verify 220×50, 80×24, 50×15 guard/recovery, browser raster pixels, SSH and MCP smoke.

## TC-CRT-76: Green CRT palettes and split preview evidence

Vault Green and Dark Olive CRT extend the same local effect pipeline without changing Amber or Original behavior. Evidence must show the email list alongside the rendered image, in addition to the full-screen reader.

- [x] Select vault-green-crt or dark-olive-crt as a theme and as an independent image style; Follow theme resolves both correctly and Original overrides either.
- [x] Verify deterministic green phosphor pixels, bounded output, and preserved originals through the shared tests.
- [x] Capture actual Vault Green and Dark Olive split previews with visible Timeline list and inline raster images; capture full-screen variants as well.

## TC-CRT-77: Gloom CRT preserves source colors

Gloom CRT darkens color images with static grain, scanlines and tracking distortion while retaining their source hues. It uses the existing bounded background cache and is independent of the UI theme.

- [x] Select Gloom CRT in Image style, save/reopen, and verify CLI/config selection.
- [x] Verify red, green and blue remain distinct, neutral grays stay neutral, and images become darker without losing transparency or modifying originals.
- [x] Capture split preview and full-screen images; check tmux at 220×50, 80×24 and 50×15 with wide recovery.
- [x] Existing amber/green styles and Original/Jade image gates remain unchanged.

## TC-CRT-78: Analog TV and videotape styles

Three independent image styles provide distinct static analog treatments while retaining the existing bounded background cache. The Original, Gloom and phosphor presets must remain unchanged.

- [x] Old Color TV retains colors with softer edges and a subtle RGB mask; Worn VHS fades colors and adds horizontal bleed and bottom-edge tracking noise; Haunted Broadcast adds dark ghosting and localized interference.
- [x] All three persist through Settings/config and work through local/SSH style selection.
- [x] Verify deterministic output, preserved source bytes/alpha, bounded dimensions and cached processing.
- [x] Capture each in split preview; verify terminal size recovery and Original/Jade image gates.

## Google security and sharing consent

These controls protect Google account credentials and make private-data sharing explicit across desktop and headless entry points.

- [x] OAuth uses a fresh S256 PKCE challenge per flow and supplies its verifier only at exchange.
- [x] OAuth tokens migrate from YAML into secure storage; failed writes leave the original config intact.
- [x] Simulate a multiline Google `invalid_grant` during startup with cached mail. Check that the sync strip, status and Accounts panel give sign-in instructions without a JSON dump. Open Accounts and press `r` on the affected account. A connection timeout must still show a network error.
- [x] AI sharing and background processing require separate affirmative consent; changing destinations or accounts invalidates consent.
- [x] MCP refuses access without explicit consent; demo remains available.
- [x] Cycle Embed provider with Left and Right while retaining the chat connection. Edit the embedding model, URL and masked OpenAI key, undo or review, save and reload. Verify separate hosts receive only their role’s requests, old grants expire, and per-host Ollama checks and cache invalidation work.
- [x] Use Left and Right on Chat model and Embeddings. Verify separate staged connections, cached cycling in both directions, cancellation, manual entry on failure and one combined save.
- [x] Press Enter on Chat model and Embeddings, type while loading, filter all provider IDs, scroll and resize, cancel without changing the draft, then choose both models and save once. Verify Space for manual entry.
- [x] In AI, stage separate endpoints, keys and models, then press Enter on Test connection. Verify independent results, cancellation, retry, stale result rejection and masked errors. Check that only synthetic input is sent and nothing changes on disk until Ctrl+S.
- [x] Press t on Chat model and Embeddings independently. Check that only the selected service receives a request, its elapsed time appears by the model and the other result survives retry or cancellation. Check both timings after a combined test and invalidate a result by browsing a new model.
- [x] In each model dropdown use Ctrl+T on two filtered results, then move and filter while requests run. Verify timings follow the IDs, plain t searches, Esc cancels pending checks, connections stay isolated and Enter stages only the chosen model.
- [x] Filter the chat and embedding dropdowns, press Ctrl+B and confirm the match count. Verify bounded requests include off-screen matches, exclude other IDs and keep the original set while filtering. Check fastest successes first, failures last, stable focus, cancellation and no automatic selection.
- [x] Check that Signature shows the saved multiline text, distinguishes mail account overrides and opens the editor with the actual default.
- [x] Change Provider with Left and Right. Verify the model, endpoint and masked key rows follow the provider. Stage related edits, review and save once. Check invalid URLs, cancellation, mixed providers, key isolation and renewed consent when recipients change.
- [x] Edit Chat model and Embeddings in place alongside a switch. Verify cursor movement, paste, resize, empty input rejection, per-field cancellation, provider isolation, validation failure recovery and a single save from the active input. Check memory paths and folder lists.
- [x] Stage two preferences, change sections, filter, resize and return. Check the unsaved count, row undo and discard confirmation. Save once from either pane, reload and verify all choices. Confirm permissions together and retry a simulated write failure without losing the draft.
- [x] In Settings, focus a row with Tab. Use Left for Off, Right for On, Space to toggle and arrows to adjust choices. Verify Esc discards, Enter saves in place, permissions show scope before approval and a resize preserves the draft. Verify the detailed editors remain available.
- [x] Browse current values in the Settings sidebar. AI shows the saved provider, models and separate colored On/Off values. Move into the right pane and edit an individual model or permission without changing unrelated settings. Check cancellation and return focus.
- [x] Open Memories with a delayed store. The editor responds immediately, displays loading then counts or an unavailable message and ignores late results after leaving.
- [x] When `herald mcp` is blocked, follow its instructions to `S` → `MCP access`. Verify that the scope, Allow/No choice and Save are visible at 80×24 without opening AI Setup.
- [x] With AI disabled, allow MCP and save. Verify that the same config now works with `herald mcp`. Check that Esc discards changes, Keep on preserves existing access, Turn off plus Save revokes access, and both operations preserve existing AI and background permissions.
- [x] Open Settings at 220×50 and 80×24. Move through the category list with arrows, see the preview follow, and use Enter to edit. Verify that the sidebar marks the active category on wide terminals, Esc returns to that category and smaller screens can scroll to every item.
- [x] Filter by `mcp`, `cache`, `rules`, `identities` and `embeddings`. Check that the results open the matching categories and that an empty result gives a recovery hint. Verify the 50×15 guard and resize recovery.
- [x] Run `herald settings` with a test config. Verify explicit Yes, No and Keep choices for AI, background processing and MCP, plus sync, offline cache and keyboard preferences. Check invalid input, cancellation, EOF, the review before saving and a reload of the saved choices.
- [x] Compare Sync & Cleanup with the CLI. Both display the active IMAP IDLE and poll settings. A minute value updates the runtime interval in seconds, zero resets it to 60 seconds and leaving an existing 90-second interval unchanged preserves it.
- [x] Run `herald settings mcp` without an AI provider. Verify approval, refusal and revocation against `herald mcp` using the same config. MCP stdio must never prompt.
- [x] Consent controls render at 220×50, 80×24 and recover from 50×15.

- [x] Settings > AI presents independent AI, background and MCP choices on one scrollable permission page, with no stray wrapped words at 80×24.
- [x] Saving newly granted AI permission activates chat and classification immediately; revoking it blocks subsequent requests without restarting.
- [x] Mail setup and account editing expose a masked Password command; saving preserves existing argv commands and never executes them.

### SEC-05 and SEC-07 — provider review and untrusted content

Use invented fixtures and fake providers to exercise the Google review hold and the local content checks.

- [x] Google and mixed-account profiles cannot use unreviewed inference, background jobs, MCP or external automation; ordinary local mail and non-Google profiles continue working.
- [x] A matching, unexpired review decision and separate consent are required; changing models, credentials, endpoints or accounts invalidates the decision, including after reload and revocation.
- [x] Suspicious retrieved headers, body text and tool results are withheld or explicitly flagged before inference or MCP return; original mail remains readable.
- [x] Benign newsletters, multilingual text and ordinary drafts remain usable. Model output cannot expand permitted account or tool scope.

### Issue #83 — Gmail arrivals and reconciliation

Verify that Gmail history polling delivers new mail promptly and that reconciliation cannot hide a fresh arrival or hold up a user-requested load. Use deterministic provider fixtures for cursor and cancellation checks; demo captures only verify the surrounding TUI.

- [ ] With Gmail polling active, complete another sync of the same folder before the interval elapses; the existing polling timer and listener continue without resetting.
- [ ] Deliver mail with an older Date header; the next history poll adds it to Timeline, without listing/fetching the entire folder.
- [ ] Expire the history cursor; polling recovers through a bounded fetch and delivers new arrivals once.
- [ ] Cache new mail during sync or reconciliation; it remains visible immediately while previously identified stale rows stay hidden.
- [ ] Request another folder load while Gmail reconciliation is pending; cancellation releases the load worker promptly.
- [ ] Switch folders/accounts; polling follows the active folder/source.

## TC-Account-Reauthentication — expired sessions

Expired credentials must remain visible while cached mail and other accounts stay usable. Recovery must target only the selected account.

- [x] A sync authentication failure marks the affected account `🚨 sign in` in the sidebar and account switcher, including failures from an inactive account.
- [x] A persistent status warning directs the user to Accounts; network errors show `! error` instead of claiming a login expired.
- [x] Open Accounts, select the affected account, and use the displayed sign-in shortcut; Google opens the existing browser authorization flow and password accounts open their own settings.
- [x] Cancellation preserves credentials and the warning; successful sync clears the warning. Single-account setups can also open Accounts.
- [x] Verify at 220×50, 80×24 and 50×15; other accounts, cached mail, and keyboard profiles remain usable.

- [x] Expired-account alarms use contrasting text on the theme alarm background in Favorites account rows, account headers, the Accounts overlay, and the status bar; selected rows retain the alarm and a cursor marker, and healthy rows/counts keep their normal appearance.

## TC-Account-Auth-Isolation — mixed Google and password accounts

A Google token reference must never change another account's authentication method. Recovery and settings saves must preserve each source's own credential identity.

- [x] With Gmail OAuth first and ProtonMail Bridge second, ProtonMail uses its Bridge credentials and does not report a missing Google refresh token.
- [x] A second Google account retains its own token reference; account validation and settings/OAuth projection do not inherit the first account's reference.

### Multi-account Inbox polling

- [ ] Open a profile with Gmail and IMAP accounts. Deliver one message to each Inbox after startup and verify both appear in All Inboxes without a refresh.
- [ ] Browse one account or the All Mail only diagnostic while mail arrives for another account. Return to All Inboxes and verify its new mail has already been cached.
- [ ] Switch accounts and folders repeatedly. Confirm Inbox polling continues on its original schedule, with no duplicate workers or arrivals.
- [ ] Simulate an error on one account and confirm the other account can still receive mail.

### TC-DRAFT-104 — One logical draft across repeated saves

Draft autosave and resume must retain identity so revisions do not accumulate as new drafts. Provider failures must preserve the last good draft and communicate any incomplete cleanup.

- [ ] Save a Gmail API draft, reopen it from DRAFT, modify and save twice; exactly one provider draft remains with latest recipients/content.
- [ ] Gmail updates reuse the provider draft ID; refreshed message UID changes remain mapped to that same draft.
- [ ] Generic replacement saves retain the old draft until save succeeds; failed cleanup is visible and retried without creating another version.
- [ ] Account switching never updates/deletes a different account's draft; Inbox thread grafts are not used as destructive replacement targets.
- [ ] Reopen after refresh/restart and verify recipients, Bcc and attachments survive revisions.

### TC-DRAFT-100 — Sending retires the original draft

A confirmed send must immediately remove the source draft's edit/send actions and leave a valid timeline selection. Saving, validation and sending must not race into duplicate delivery or discard an unsent message.

- [ ] Send a reopened draft from Compose; remove the original timeline/search row and preview on success, retain unrelated drafts and reconcile cached source identity.
- [ ] Send a draft directly from Timeline; repeated keys during the request dispatch only one provider send, and failure retains the draft.
- [ ] Send while autosave is pending; wait for the save result, send once, and delete the newest saved identity afterward.
- [ ] Missing To or Subject retains compose content and reports a validation failure.

### TC-UI-101 — Relevant, optional context and transient status

Message previews must prioritize the message and show only context evidenced by the selected account/thread. Transient operation feedback must not linger into unrelated work.

- [ ] Open a generic Test subject; unrelated subject matches and another account's evidence do not appear.
- [ ] Open a message with evidence from itself or a referenced thread message; context starts collapsed and a profile-resolved shortcut expands/collapses it.
- [ ] A late memory result for another account or preview cannot replace the displayed context.
- [ ] Completed operation statuses expire without clearing newer feedback or persistent account warnings.

### TC-UI-97 — Return to Today

Calendar navigation needs an explicit way back to the current local date. Today changes the visible range without changing provider data or repurposing refresh.

- [ ] From Agenda, Day, Week, 3-Day, Search and event detail, Alt+T returns to the current date/range; t still opens 3-Day.
- [ ] The visible Today control works with the mouse and mini-month/collection click targets remain aligned.
- [ ] Today uses the current local date across midnight/timezone boundaries and clears stale event detail when the new range is empty.
- [ ] Refresh preserves a deliberately browsed date; editing and confirmation modals do not respond to Today.
- [ ] Check 220×50, 80×24, 50×15, SSH, MCP and both theme/image gates.

### TC-UI-96 — Trustworthy calendar context

The calendar must distinguish its visible range, selected event/date and today. Synchronization feedback must describe a real refresh, and navigation must follow visible events.

- [ ] Agenda Up/Down skips hidden and out-of-range events; empty ranges never expose an unrelated detail or mutation target.
- [ ] One primary view/range heading replaces repeated grid titles; today and selected date remain explicitly labelled.
- [ ] Agenda arrows say month, Week arrows say week and Day/3-Day arrows say day; event navigation is distinct.
- [ ] Empty Day, Week, 3-Day and Agenda views visibly explain date range, calendar filters and last successful refresh, even at narrow sizes.
- [ ] Cache loads and failed/stale refreshes cannot advance the successful refresh time; event UpdatedAt is never presented as sync time.
- [ ] Mouse hit targets remain aligned with rendered grid rows, including status, all-day summary and now-marker rows.

### TC-UI-89 — Resume draft as the primary action

A focused draft should open directly for editing without first requiring discovery of a secondary shortcut. Preview remains available without changing the saved draft.

- [ ] Enter resumes a single focused draft from Timeline, draft preview and search results across default/Vim/Emacs profiles; Right remains preview.
- [ ] List and preview prioritize Resume draft, with accurate resolver-backed hints and shortcut help.
- [ ] Preserve recipients, Bcc, attachments, body and provider draft identity on resume.
- [ ] Preserve thread expansion for ambiguous grouped drafts, ordinary message preview, sidebar activation, search input, quick replies and read-only diagnostic behavior.

### TC-UI-92 — Shared mail/calendar browse commands

Mail and Calendar should expose the same primary New, Edit, Delete, Refresh, Next panel and Back actions within each keyboard profile. Existing aliases and literal editor/search input retain their behavior.

- [ ] Default/Vim/Emacs and custom bindings route shared actions to the active browse surface; Calendar refresh never refreshes mail and F6 cycles calendar panels.
- [ ] Enter/Right draft activation remains intact; Calendar n/e/D, Day d, and Emacs Ctrl+N navigation remain available without conflicts.
- [ ] Footer, detail action labels and shortcut help use resolver keys; old custom command IDs continue to work.
- [ ] Editor text, modal confirmation and search input are not intercepted by browse actions.

### TC-UI-95 — Complete modifier footer

Modifier hints must expose the active commands without losing navigation or silently hiding overflow. Protocol-aware modifier state must recover after release or legacy timeout without invoking actions.

- [ ] Ctrl Calendar advertises the active profile's New binding; existing-event editor advertises Ctrl+D and Create omits it.
- [ ] Ctrl/Alt/Shift combinations are labelled together and filtered against active bindings, including custom keys and profile conflicts.
- [ ] Help and Back remain accessible; editor Help uses a non-text key and preserves typed question marks.
- [ ] Two-row footer explicitly counts hidden actions at 80×24; 220×50 and minimum-size guard/recovery remain correct.
- [ ] Kitty press/release and legacy modified-key timeout recover correctly; stale tokens and left/right modifier releases cannot clear newer/remaining state.

## TC-UI-94 — Calendar timezone defaults

New events must follow the selected calendar's timezone without unsolicited comparisons. Existing events retain their explicit timezone choices, including different start and end zones.

- [ ] Provider calendar timezone survives Google/CalDAV discovery, cache write/read, and account-scoped collection listing, including existing cache migration.
- [ ] New event uses the selected calendar's valid timezone; missing/invalid metadata falls back to clearly named local time without using another account's zone.
- [ ] New events start with no alternate comparison zones; the editor presents one primary range and offers optional comparisons.
- [ ] Editing preserves explicit start/end zones and user-selected comparison zones, all-day dates, recurrence and DST behavior.
- [ ] Verify editor/detail at 220×50, 80×24 and 50×15 through demo tmux and SSH; run MCP and default/Jade image gates.

## TC-UI-93 — Calendar selection and keyboard focus

Calendar category color, selected event and keyboard focus must remain distinguishable even with one event and without color. Moving focus must not change the selected event or hide its category marker.

- [ ] A single selected event has a textual cue in day/week/3-day grids; unselected events retain a narrow calendar-color marker rather than a full category-color background.
- [ ] Selected event and continuation styling becomes subdued when focus moves to rail/detail, preserving event identity and category marker.
- [ ] Exactly one pane has the distinct focused-border shape; agenda/search selection follows focus and mini-month date selection does not appear as a second active pane.
- [ ] Preserve grid geometry, overlap placement, keyboard/mouse navigation and provider operations; check one/multiple events through focus and resize at 220×50, 80×24, 50×15 in TUI/SSH and required image gates.

## TC-UI-91 — Calendar window use and hierarchy

The schedule should receive the majority of available width instead of competing with a permanently oversized detail pane. Calendar and detail panes must remain reachable through existing keyboard commands when compact layouts collapse them.

- [ ] At 220×50 and 140×42, the default schedule occupies at least 60% of the window; inline detail is bounded or collapsed.
- [ ] At 80×24, the main schedule is readable without an obligatory three-pane split. F6/Shift+F6 can reveal rail and detail, with one visible focused pane after each resize; Enter/full-screen detail and Back preserve navigation.
- [ ] Long event titles, calendar identities and time ranges use available height for wrapping in detail instead of being silently truncated.
- [ ] Rendering and mouse hit testing share one pane-width calculation; verify grid targets after panel changes and resize.
- [ ] Preserve calendar filtering, search, command-panel information, provider actions and sparse empty states; verify TUI/SSH/MCP and image gates at 220×50, 80×24 and the 50×15 guard.

## TC-UI-102 — Calendar permissions and plain action language

Calendar actions must reflect known access permissions and explain save/delete effects without storage terminology. Existing provider mutation safeguards, reconnect flows, keyboard profiles and draft contents must remain intact.

- [ ] A reader/free-busy calendar shows “Read-only calendar”, omits Edit/Delete in detail and modifier hints, and explains direct edit/delete attempts without opening a form or mutating data.
- [ ] Owner/writer calendars retain edit/delete; missing collection metadata still defers permission enforcement to the backend.
- [ ] Save/delete recheck known permissions if access changes while a form is open; retain unsaved contents on failure.
- [ ] Editor and confirmation show plain save/delete labels; Google guest email updates are described as disabled beside Save, while other calendar servers own notification behavior.
- [ ] Save success identifies Google when configured; failure remains actionable. Verify TUI/SSH/MCP and rendering gates with synthetic data.

## TC-UI-98 — Readable calendar forms and theme surfaces

Calendar essentials should be prominent and optional groups should reveal their fields as focus reaches them. Every editor field and picker must remain visible at standard terminal sizes, with consistent semantic focus across inherited, Herald Dark and Herald Light.

- [ ] At 80×24, Tab/Shift+Tab reaches every field with its label and editable value visible; focused picker options remain visible, including timezone and recurrence controls.
- [ ] Calendar/title/date/time/all-day are grouped first; optional timezone, people/rules and notes groups disclose on focus without discarding hidden values.
- [ ] Field boundaries and colored bold section headings distinguish inputs and hierarchy in all three themes; selection remains identifiable without relying only on color.
- [ ] Herald Dark/Light paint their own contrasting screen surfaces; inherited preserves terminal foreground/background and uses semantic accents in the editor. Compare colored tmux/browser screenshots before changing defaults.
- [ ] Preserve Save effects, draft contents, provider operations and literal text entry; verify repeated resize recovery, TUI/SSH/MCP and image gates.

## TC-UI-103 — Stable stars and optional mail symbols

Starred state needs a stable marker and a textual cue even when decorative glyphs are disabled. Mail symbols are enabled by default, with a saved plain-text fallback that does not alter message content or provider state.

- [ ] Star/read-state changes do not shift sender text; starred rows use a colored bold star or explicit [S] marker, and details say Starred.
- [ ] Theme Selection offers a default-on Mail symbols and emoji toggle; off persists through reload and palette changes and replaces decorative mail markers with ASCII text.
- [ ] Attachment/thread markers and subject truncation honor terminal-cell width and grapheme boundaries; verify both modes at narrow widths with selection and starring unchanged.
- [ ] Verify TUI/SSH/MCP, repeated resize recovery and image gates. Do not claim font support based on an unreliable automatic guess; the user's toggle is authoritative.

## TC-UI-90 — Provider labels without moving mail
Provider labels must be distinct from AI classification and support multiple memberships without changing Inbox state. Unsupported backends must explain the limitation instead of offering a misleading move operation.

- [x] Open Labels for a Gmail message; show existing user labels and checked memberships, separately from AI tags.
- [x] Toggle multiple user labels, save once, and verify only the selected label additions/removals reach Gmail; Inbox, read/star state and unrelated labels stay unchanged.
- [x] Cancel without mutations; show loading, empty, error and retry states; reject system-label mutation and mixed-account ambiguity.
- [x] Use stable mail.labels command routing and help in every keyboard profile; label-filter text remains literal.
- [x] Verify demo at 220×50, 80×24 and 50×15 with resize recovery, plus provider HTTP fixtures and SSH/MCP regression checks.

## TC-UI-117 — Settings navigation after cancel
Returning from a settings category or account must keep form bindings on the active Settings instance. Repeated cancellation must discard unsaved edits without changing which highlighted entry opens next.

- [x] Cancel Theme Selection, choose Keyboard, and open Keyboard; repeat category changes without closing Settings.
- [x] Cancel account editing, choose a different account or Add account, and open the highlighted entry.
- [x] Confirm saved preferences survive cancellation and subsequent saves use the currently edited values.
- [x] Verify at 220×50 and 80×24, through the 50×15 guard and recovery, with TUI/SSH/MCP checks.

## TC-SEC-133 — Sharing, profile changes and client access

Use two sessions and a synthetic profile. Confirm that access stays within the reviewed account set through restart, token refresh and background work.

- [ ] At 220×50 and 80×24 review all account labels, AI destinations and separate background, MCP read and action prompts. Check the minimum-size guard at 50×15.
- [ ] Grant interactive AI and MCP reads. Verify an ordinary read succeeds while background work and send, delete and file writes remain blocked.
- [ ] Revoke in one session while the other saves unrelated settings. Reload both, retry a follow-up and check that revocation survives. A stale consent form must ask for reload.
- [ ] Add a second account or change the provider URL. Verify earlier approvals no longer cover the new scope. Remove one service and verify the retained account still works.
- [ ] Enable MCP actions with a private synthetic reviewer. Check denial, one successful approved operation and revocation while waiting.
- [ ] Use the same profile for the daemon, SSH and MCP. Confirm unauthenticated status, events and writes fail and approved clients work over the private socket.

## TC-SEC-STORAGE — Read-only deployment check

Use a disposable profile and simulated volume results. Verify deployment coverage independently from the permission to accept unverified storage during normal launch.

- [x] Run `herald storage-check -config profile.yaml` and verify protected, mixed and unknown destinations yield exit codes 0, 1 and 1. Confirm the normal risk exception cannot turn a failing check into a pass.
- [x] Check generated and explicit SQLite destinations including sidecars, memory, daemon credentials, temporary storage and logs. Verify profile bytes and directory contents stay unchanged, with no credential commands or private values in output.

## TC-SEC-MIG — First launch and profile recovery

Use synthetic profiles from older releases, temporary credential storage and a local mail fixture. Validate that the first real startup can finish an upgrade without silently expanding access.

- [x] Compare the entire profile before and after `herald migrate --check` and `--dry-run`. Neither command writes files, starts a provider or prints secret values.
- [x] Start a real profile using the TUI, SSH, daemon or MCP. Confirm that migration precedes credential and cache writes, that persisted mail survives and that subsequent starts do not repeat migration.
- [x] Interrupt migration before and after the configuration change. Restart and check that a single recoverable original remains and credentials work.
- [x] Exercise explicit rollback, including a changed or damaged backup and later consent changes. Verify no later changes are silently lost and no sharing grant is resurrected.
- [x] Keep new-profile setup, demo, version, help and the minimum-size guard working without migration side effects.

## TC-UI-148 — Return to work with the keyboard

Use demo mail at 80×24 and 220×50 and repeat at 260×65 where panes compete. Check the displayed key against its action on the default profile and a remapped profile. Preserve existing aliases, message state, draft safety, read-only modes and cancellation safeguards.

- [ ] #148 Open Settings with S and move between sections. Press and release a modifier. In each modal verify the footer belongs to the current action. Try q and Ctrl+C separately, time out, cancel, then confirm with Ctrl+C.
- [ ] #149 Search Help for reply, forward, save attachment, switch folder and group by sender. Verify local actions come first, routes explain prerequisites, and closing Help restores the same row.
- [ ] #150 Compare read, unread, starred, attached and selected rows in both symbol modes. Verify width, cursor and selection with and without color.
- [ ] #151 Open a message with files, move to the reader, expand, scroll, save or cancel and return to the same item. At 80, 220 and 260 columns check the file count and focus hint above the list, the selected row and the line separating the files or save prompt from the first sentence. Repeat without color and with no files.
- [ ] #152 Type a query matching zero, two and many messages. Check footer position, query, account and scope through result navigation. Group a second demo account by domain, request deletion, then cancel and compare row and selection.
- [ ] #153 Check new mail, reply, forward, draft exit and a long attachment path. Change field and picker focus and check which actions the footer advertises.
- [ ] #154 Inspect evidence on similar and conflicting memories, compare missing values with zero, hide and undo a row. Verify empty index, no hits and failed load independently.
- [ ] #155 Open unavailable and configured chat. Check input guidance, scope, working and completion states without sending real mail.
- [ ] #156 Read older turns while output arrives, return to latest, and verify an explicit action is needed to view matched mail.
- [ ] #158 Inspect setup, account switching and theme selection, including Escape and the visible active row at both widths.

## TC-UI-Compact — Short terminals and remembered layout

Check both height and width with demo mail. Start with an isolated configuration, resize without changing the stored choices, then quit and relaunch with the same file.

- [x] Compare 80×24 and 220×24 with 220×50, 260×65 and 50×15. Confirm Auto responds to height and the minimum-size guard still recovers the original focus and message.
- [x] In compact mode reclaim vertical space from the footer and header details. Keep visible controls for search, text entry, confirmation, undo and errors. Match viewport, pointer and image coordinates to the actual rows.
- [x] Fold files into a single labeled row with a count and an expand key in split and full screen. Select the second file, check the save prompt and cancel without writing. Check read-only and text-entry contexts, keyboard remaps, and a message without files.
- [x] Pin compact or comfortable mode and a folded or expanded file list. Confirm explicit choices survive crossing the height threshold and restarting. Restore Auto in Settings. A failed save must be visible.
- [x] In Settings compare short and tall terminals, verify filtering, cancel and category selection, save and reopen the layout controls. In the account filter, typing an edit or delete key must only edit the query.

## Bridge trust and authenticated calendar discovery

Use the virtual mail lab and synthetic CalDAV responses to check upgrades without real account credentials. A failed trust decision must leave the account recoverable.

- [x] Open an existing Proton Mail Bridge profile without a trusted certificate. Check IMAP and SMTP stop before login with instructions for importing a certificate. Import the public certificate and retry both protocols.
- [x] Reject invalid imports and unapproved replacements, retain the previous certificate after failure, then explicitly rotate and reconnect. Confirm other providers and remote hosts never inherit Bridge trust.
- [x] Check same-origin and supported Apple discovery redirects and reject disallowed changes before forwarding authenticated requests. Review scanner exceptions for the service label and calendar password hints.
- [x] Verify a non-demo lab session with system Contacts disabled never invokes the native importer or writes contacts. Exercise the enabled behavior with a fake importer.

## Medium security alert regression checks

Use a synthetic mailbox and a temporary vault. The controls must preserve ordinary compose, search, notification and note workflows while keeping each operation within its approved scope.

- [x] Select a local image through Compose and reference it from Markdown. Verify only the selected bytes are embedded, with no duplicate file attachment. Verify a Markdown reference alone cannot read local files in SMTP or Gmail.
- [x] Verify ordinary vault imports and approved sync, then reject files and parent links that leave the vault. Verify a memory record and its control log cannot be redirected outside the store.
- [x] Test private profile, daemon, editor, log and fixture paths with ordinary files and unsafe entries. Check notifications preserve text and SQL treats input as values.

## TC-UI-Target — Keep the visible account, message, edit and contact in sync

Use synthetic accounts, a scripted Chat reply, and two contacts in one company. Check the target before every action and after cancellation, delayed results and terminal resizes. Use a fake backend for immediate or destructive commands.

- [x] At 80×18, 80×24 and 120×40, filter Accounts from Personal to Work and back. After leaving text entry compare Enter, edit, disconnect and immediate removal with the visible row. Cancel and check the query. With no matches, no hidden account may be affected.
- [x] From Timeline and Memories, open a Chat result through /matches, inspect the message and back out. Repeat with a preview already open. Compare the visible sender with Reply, Forward, Archive and Delete targets. Deliver a late body response and check that it cannot replace the current message. Change the highlighted message, account or bulk selection during a delete prompt. Confirming must cancel the stale request.
- [x] At 80, 120 and 220 columns, type abcd one character at a time into a suggestion, paste text, toggle Original, edit mid-word, backspace and resize across 18, 24 and 25 rows. Check the caret, diff, Accept and Discard controls, accepted text and Undo.
- [x] Select two coworkers with similar names. Reverse message recency and include a mention without participation. Check the personal summary, question, source and path against the selected address. Keep company activity separate even when no personal evidence exists.

## TC-UI-Relearn — Find a command, search across folders and reply from the reader

Use synthetic accounts and disposable drafts. Check how someone discovers each action from the focused screen, then interrupt the action and compare the return location.

- [x] At 80×24 and 120×40, look up download, downlaod, show files, send later, get back, undo, change account and all folders from the list, a reader, an empty result, a confirmation and the editor. Check the first three answers for useful routes, prerequisites and unavailable actions. Confirm the displayed Help key follows the profile, punctuation stays literal in text fields, and leaving Help preserves the selection, pending question and draft.
- [x] Seed two Inbox hits and an archived reply. Open Timeline search and follow its on-screen example to search all cached folders. Compare with the local keyword form and a server search. Check the scope before and after Enter, the result folders, and the original cursor and thread expansion after clearing.
- [x] From Inbox and a search result, open a full-screen reader, scroll and start Reply, Reply All and Forward. Check the visible Compose screen, intended recipients and subject. Cancel the exit prompt, discard the draft and check the same mail, scroll position and result row. Include a message with files.

## TC-UI-Ownership — Check selection, Chat focus and Print Help

Use disposable demo messages and two virtual accounts. Interrupt each workflow and verify that the next key affects the visible target. Keep print checks in the chooser and use a fake printer for submission tests.

- [x] Compare message and row totals in grouped search. Select a two-message thread plus a message from a second account. Check the per-account counts before bulk actions, the one-message label rule, the cross-account Move block, cancellation, and what happens to the selection on clearing or leaving the mailbox.
- [x] Type in Chat on Timeline and Memories. Twice shrink from 120×40 to 80×24 and 50×15 and grow back, with and without navigation while narrow. Verify that edits affect the draft on automatic return and that deliberate navigation requires a visible resume action. Read the entire sharing notice at 87×18.
- [x] In Contacts open a recent message and the print chooser at 120×40, 80×24 and 80×18. Open Help, search for print, type digits and press Enter. Confirm no job starts. Back out through the visible layers to the original reader with the remote image choice intact. Verify explicit print intent with a fake printer.

## TC-UI-Evidence — Inspect long events, verify sources and recover edits

Use synthetic calendar events, mail and Chat references. Preserve the original selection through resizing, viewing evidence and reversing an edit. Check both ordinary terminal input and extended keys without sending mail.

- [x] Open Design Review from Calendar search (fixed Sunday fixture and the long demo event) at 80×18, 80×24, 120×40, 220×24 and 220×50. Reach the attachment and last note with paging and Home/End. Check time zones, conflict text, Help and position through two guard cycles. Esc returns to the selected search hit.
- [x] From Memories and Chat, open a known citation and return to the same claim and evidence index. Verify account and message identity, missing or ambiguous sources, wrong-link reporting, a long excerpt at 80×18 and cancellation. Compare demo evidence with the actual mail.
- [x] Review an AI suggestion with numbers and Tab comparison. Check Help and the visible Accept command. Try a plain terminal alternative and encoded Ctrl+Enter. Verify one acceptance and no delivery. After adding a sentence, Undo and Redo must preserve it or present an explicit reversible choice. Check a second draft and Radar insertion.

## TC-UI-Routes — Reader shortcuts, contact attachments and subscription scope

Use demo mail and isolated fixtures to check whether the focused controls make the action and the way back clear. Check Help, modifiers and resizing while a picker or confirmation owns input.

- [x] With Default and a custom profile at 80×18 and 80×24, focus the Step 3 reader and expand attachments. Verify Help, Close, full view and the file toggle remain visible and work. Check F7 Help, F11 files, selection and Save. Move must keep its own controls while modifiers are held.
- [x] Filter Contacts and open both Northstar recent messages. Compare identity, date, zone and file count with Timeline. Inspect attachments and cancel Save without writing a file. Return to the same person, recent row, scroll and query after Help, resizing and workspace switches.
- [x] Open Packet Press from /unsubscribe at 120×40 and 80×18. Confirm the receiving account, sender, list or unknown scope, method and destination domain are visible without private URL parameters. Check known, unknown, mailto and unavailable fixtures. Search Help for why, cancel each layer and verify no request. Distinguish hiding mail from leaving a list.

## TC-UI-Recovery — Forward drafts, filtered lists and Chat recovery

Use a disposable demo, the virtual mail lab and a controlled Chat runner. Confirm keystrokes act on the visible task and keep drafts safe through errors, Help and resizing.

- [x] Forward Step 3, type x in text fields and exclude only the marked file from the attachment list. Verify the kept count and recipient before saving. Reopen from Drafts and compare sender identity, recipient, body and remaining CSV. Distinguish demo session persistence and simulated file saves from the virtual mail lab.
- [x] In Contacts at 80×18 and 80×24 try /ZZZXX, /?cloud and /Park?. Show mode, query and count before and after Help. Empty results have no stale actions. Esc clears the filter. In Settings find spacing, compact, attachments and show files by name, reach the correct Layout control, and recover from zero matches.
- [x] After a cited answer, keep an unfinished question while opening Sources and returning. Check the active profile and an alternative key. Reserve local commands when evidence is unavailable. With a spy runner, fail a follow-up, reopen earlier evidence, preview Retry, cancel and submit it deliberately. Stop once without closing the drawer. Preserve the sharing notice, scope units, original draft and no-queue behavior across Help, resizing and recovery.

## TC-UI-Fit — Attachment recovery, vertical space and stable columns

Use synthetic mail and a disposable Downloads folder. Compare tmux with two terminal width tables, and resize twice through the small-terminal guard without resetting the active task.

- [x] At 80×18 in both keyboard profiles, select the second Step 3 file and save under a regular file. Show the cause before the path, identify the component and make details available. Try a missing folder, a target already on disk, cancel and a valid retry. Keep the path, caret, file selection and numbered alternative without overwriting data.
- [x] Save the second attachment to an existing 512-character CSV path. Check the numbered alternative ends in ` (1).csv` before and after resizing. Repeat with a file created during the write. Accept the suggestion and check the extension in the success message, the original bytes and the new file at the exact displayed destination.
- [x] Grow the same inbox from 18 to 26 rows at 80, 120 and 220 columns. Never lose a visible message on growth. Preserve short hints, active reading position, selected file and pinned layout after resizing or restart. Check long paragraphs, code and tables at wide sizes.
- [x] Mix CJK, emoji, plain text, stars, unread, selection and attachment markers in light, dark and unstyled views. Compare borders on redraw, resize and focus change in two width modes and a native terminal where available. Check the accessible focus label and optional symbols.
- [x] In Auto, compare an 80×24 split message and a 120×40 wrapped Save path on Unicode 6 and 11. Check one right edge and no extra dash through edits, Help and resizing. Keep literal copy, links, saved names, full-screen mail and Wide mode. Verify Help identifies each emoji by its Unicode value and preserves repeated spaces. Select and edit joined characters as a unit in Timeline and Contacts.
- [x] In Timeline and Contacts, open Save Help on an edited path that exceeds the row by one letter. At 80, 120 and 220 columns keep the whole filename together when it fits, including emoji codes, double spaces and numbered extensions. Check a name wider than one line and return through the small-window guard with the same path and caret.

## TC-UI-Interruptions — Resume a file save or Chat after an interruption

Use synthetic mail and a controlled Chat runner. Pause a local attachment write so the error arrives during Help, and check that returning from a temporary match list preserves the original workspace.

- [x] From Timeline and Contacts, submit a valid file destination, open Help with F12 and make the parent directory unavailable. Leave Help focused until it closes. Restore the failure, editable path and caret for the original file, then correct the destination and retry. Ignore a stale result after a change of target.
- [x] Open Chat from a selected Timeline search result. Follow a different keyword query with `/matches`, then back out through the search field and Chat. Restore the previous query, results and selected message. Reject late match results. Leave the original search and return to the inbox.
- [x] Open Chat matches at 120×40, shrink to 80×24 and press Esc. Explain how to reveal Chat. Resize through 50×15 and widen again. Restore the conversation and input focus unless the user navigated in the exposed workspace, in which case show the active profile’s Resume Chat shortcut.

### TC-MCP-159 — Scoped cache discovery and search

Use a synthetic two-mail-source profile with an INBOX in each, a known empty folder, and distinct senders/subjects. Verify the real stdio MCP entrypoint with only the five read tools enabled.

- [x] Discovery names both source/account IDs and known empty folders; selecting a source or account narrows results.
- [x] Unqualified folder searches cover all configured sources explicitly; an unknown selector errors.
- [x] Positive and zero-match keyword/sender results identify cache scope, last successful sync and unknown/stale/partial/offline coverage.
- [x] Discovery and search do not connect to mail providers, trigger sync, or bypass profile consent/revocation.

## Remote MCP transport regression

- Verify Settings > MCP access and the CLI manage the account-bound read grant for local and remote MCP. Verify Settings > AI independently manages the action grant, and that Remote HTTP requires its own policy file and OAuth authorization.
- Revoking MCP access prevents subsequent remote private-data calls.
- From Settings > MCP access, open the value list and select Enroll passkey. Verify the issuer entry, browser handoff, cancellation and result status at 220×50, 80×24 and minimum supported size. Enrollment must leave the existing account and sharing grants untouched.

## Remote draft workflow regression

- Open an existing draft in Compose and preserve the existing edit/save behavior. Verify remote editing only accepts a matched standalone plain-text draft and preserves the original on a failed replacement.

## TC-SEC07 — Local attachment inspection and scoped mail

Use synthetic accounts with colliding IDs and a recording model. Confirm that previewing mail and inspecting an attachment are separate operations.

- [x] Press F10 on the synthetic JPEG in the Timeline preview. Check the exact visible text, no automatic model calls and unchanged preview content. Press F10 again to dismiss the result.
- [x] Open, refresh and switch previews with inline images. Verify local rendering, zero model calls, explicit extraction and an accessible unavailable state.
- [x] Select a PNG, JPEG, PDF or DOCX part, request text and change accounts before completion. Discard stale output. Show only complete screened text on success and never change flags or save files during inspection.
- [x] Toggle flags on both copies of one message independently. Reopen after mailbox reset and confirm stale text and tags are gone.
- [x] Check local and remote MCP with duplicate filenames, revoked consent and an old daemon. Verify screened text, typed binary refusal, and byte-exact approved local saves without overwrite.
