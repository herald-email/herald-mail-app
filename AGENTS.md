# AGENTS.md

This file provides guidance to Codex (Codex.ai/code) when working with code in this repository.

## Project Overview

A terminal-based email client and inbox cleanup tool written in Go, connecting to IMAP servers via ProtonMail Bridge. Built with Bubble Tea TUI framework.

## Architecture

### Go Implementation

The app initializes in `main.go` -> `app.New()` -> starts a Bubble Tea program with alt-screen. On startup it connects to IMAP, processes new emails into SQLite cache, runs `CleanupCache` to sync stale entries, then renders the main view.

A persistent IMAP connection is held open for the lifetime of the app (not reconnected per operation). A background `deletionWorker` goroutine reads from a buffered channel and processes deletions serially, sending results back through a result channel for UI updates.

### Project Structure

```
cmd/
├── herald-ssh-server/main.go  # Serve the TUI over SSH via charmbracelet/wish (port 2222)
└── herald-mcp-server/main.go  # MCP JSON-RPC stdio server exposing email tools to Codex
internal/
├── ai/
│   └── ollama.go    # Ollama HTTP client: Classify() + Chat() via /api/generate and /api/chat
├── app/
│   ├── app.go            # Bubble Tea Model: Init/Update/View, state, all message types
│   ├── helpers.go        # Table layout, progress bar, styled sender, thin wrappers to render pkg
│   ├── timeline.go       # Thread grouping, timeline table, timeline rendering, navigation
│   ├── email_preview.go  # Email preview (split, full-screen, cleanup), body rendering
│   ├── compose.go        # Compose key handling, rendering, sending, AI assist, drafts
│   ├── contacts_tab.go   # Contacts tab handling and rendering
│   ├── sidebar.go        # Folder tree building, sidebar rendering
│   ├── statusbar.go      # Tab bar, status bar, key hints, panel focus cycling
│   ├── chat_panel.go     # Chat submission and panel rendering
│   ├── classification.go # AI classification helpers
│   ├── search.go         # Search functions (local, FTS, cross-folder, semantic, IMAP)
│   ├── sync.go           # Background polling, sync countdown, IMAP sync
│   ├── embeddings.go     # Semantic embedding batch processing, contact enrichment
│   ├── deletion.go       # Deletion/archive worker, queue, confirmation descriptions
│   ├── actions.go        # Unsubscribe, attachments, star, clipboard, mark read
│   └── logs.go           # LogViewer TUI component (viewport-based)
├── backend/
│   ├── backend.go   # Backend interface decoupling UI from IMAP
│   └── local.go     # LocalBackend: direct IMAP + SQLite cache
├── cache/
│   └── cache.go     # SQLite CRUD: emails table + email_classifications table
├── config/
│   └── config.go    # YAML config load/validate; fields: credentials, server, smtp, ollama
├── imap/
│   ├── body.go      # FetchEmailBody: MIME parse text/plain + inline images by UID
│   ├── client.go    # IMAP connect, ProcessEmails, GetSenderStatistics, FetchEmailBody
│   └── delete.go    # DeleteSenderEmails, DeleteDomainEmails, DeleteEmail, CleanupCache
├── iterm2/
│   └── render.go    # iTerm2 inline image protocol (OSC 1337); IsSupported() + Render()
├── logger/
│   └── logger.go    # File-based logger with callback for TUI log viewer
├── render/
│   ├── text.go      # ANSI-aware text wrapping, invisible char stripping, truncation
│   └── links.go     # URL linkification (OSC 8), URL shortening, tracker sanitization
├── models/
│   └── email.go     # EmailData, EmailBody, InlineImage, SenderStats, ProgressInfo, DeletionRequest/Result
└── smtp/
    └── client.go    # SMTP send (TLS-first, then STARTTLS fallback)
```

### Key Features

- **Tab 1 — Timeline**: Chronological and grouped email list; press Enter to open body preview (split view)
- **Tab 2 — Contacts**: Contact book with list/detail panels, keyword and semantic search, enrichment, and recent-message context
- **Tab 3 — Calendar**: Calendar workspace with Week, Day, 3-Day, Agenda, Search, Event Detail, RSVP, and provider-backed create/edit/delete flows
- **Compose**: Transient writing screen launched from Timeline with `c`, reply, forward, draft edit, quick reply, Markdown preview, AI assist, signatures, and external editor support
- **SQLite Caching**: `email_cache.db` — only fetches new messages on subsequent launches
- **Interactive Deletion**: Single email, selected senders, or domain-wide (copies to Trash then expunges)
- **AI Classification**: Ollama-powered `Classify()` tags emails; `t` runs a folder pass and `T` re-classifies the focused email
- **Chat Panel**: Right-side slide-out (`g` key; `c` remains a legacy alias outside Timeline) — converse with your emails via Ollama
- **Multi-folder Sidebar**: Collapsible IMAP folder tree (`B` key; `f` remains a legacy alias)
- **MCP Server**: `cmd/herald-mcp-server` exposes list/search/stats/classify tools over stdio to Codex
- **SSH App Mode**: `cmd/herald-ssh-server` serves the full TUI over SSH on port 2222
- **iTerm2 Images**: Inline image rendering in the email body preview on iTerm2

## Common Commands

### Go Version
```bash
# Build and run
make build && ./bin/herald

# Or run directly
make run

# CLI flags
./bin/herald -debug              # Enable debug logging in the Herald user log directory
./bin/herald -verbose            # Alias for -debug (same behavior today)
./bin/herald -config custom.yaml # Custom config file
./bin/herald -help

# Development
make deps     # Install dependencies
make fmt      # Format code
make test     # Run tests
```

### TUI Testing with tmux

> **Use both files together:**
> - [TUI_TESTPLAN.md](engineering/testplans/TUI_TESTPLAN.md) — the full manual QA checklist (what to test and what to expect at each step)
> - [TUI_TESTING.md](engineering/testplans/TUI_TESTING.md) — programmatic/agent harness guide using `teatest` or PTY + virtual terminal (how to automate TUI interactions in Go tests)
>
> When writing automated TUI tests, consult `engineering/testplans/TUI_TESTING.md` for the harness pattern, then use the test cases in `engineering/testplans/TUI_TESTPLAN.md` as the specification for what to assert.

**Always verify visual/layout changes using tmux.** The TUI renders differently at different terminal sizes; a change that looks correct in code can break layout at 80×24 or produce garbage at 50×15. tmux lets you spin up headless sessions at exact dimensions, send keystrokes, and capture rendered output — all without interrupting your working terminal.

For standalone mail lab runs, set `HERALD_DISABLE_APPLE_CONTACTS=1` before launching any Herald process, including the daemon and SSH server. A temporary home or cache alone cannot isolate macOS Contacts. Synthetic Go tests set this variable automatically.

**Test reports** must be saved in the `reports/` folder (gitignored). Name them descriptively, e.g. `reports/TEST_REPORT_2026-03-24.md`.

#### Quick workflow

```bash
# 1. Build a test binary
go build -o /tmp/herald-test .

# 2. Start a headless session at a specific size (WIDTHxHEIGHT)
tmux new-session -d -s test -x 220 -y 50

# 3. Launch the app inside it
tmux send-keys -t test 'env -u NO_COLOR TERM=xterm-256color COLORTERM=truecolor /tmp/herald-test -config proton.yaml' Enter
sleep 5   # wait for IMAP connect + initial load

# 4. Capture a screenshot (plain text, ANSI escape codes included with -e)
tmux capture-pane -t test -p -e > /tmp/cap.txt
cat /tmp/cap.txt

# 5. Send keystrokes to navigate (no Enter suffix = no newline)
tmux send-keys -t test '1' ''   # switch to Timeline tab
sleep 0.5
tmux send-keys -t test 'jjjj' ''   # navigate down
sleep 0.3
tmux send-keys -t test '' ''    # open body preview (Enter)
sleep 2
tmux capture-pane -t test -p -e > /tmp/cap_body.txt

# 6. Resize and re-test
tmux resize-window -t test -x 80 -y 24
sleep 0.3
tmux capture-pane -t test -p -e > /tmp/cap_80.txt

# 7. Kill the session when done
tmux kill-session -t test
```

#### Sizes to always check

| Size | Why |
|------|-----|
| 220×50 | Wide terminal — all columns and panels should be fully visible |
| 80×24 | Standard SSH/default — most common real-world size |
| 50×15 | Narrow/small — layout stress test; minimum-size guard should trigger |

#### Key sequences

| Action | Keys |
|--------|------|
| Tab 1 Timeline | `1` |
| Tab 2 Contacts | `2` |
| Tab 3 Calendar | `3` |
| Open Compose from Timeline | `c` |
| Open body preview | `Enter` (send as `''`) |
| Close preview | `Escape` |
| Toggle sidebar | `B` |
| Toggle chat | `g` |
| Toggle logs | `L` |
| Navigate | `j` / `k` |
| Delete with confirmation | `d` or `Backspace` |
| Delete immediately | `D` or `Shift+Backspace` |
| Markdown preview | `C-p` (Compose screen) |

#### What to look for in captures

- **Overflow**: content bleeding past terminal edge (columns sum > terminal width)
- **Truncation**: useful text cut off too aggressively vs too late
- **Empty states**: blank areas where a helpful message should appear
- **Loading indicators**: panels that stay blank while an async fetch is in progress
- **Key hints**: status bar correctly reflects available keys for the active tab/panel
- **Theme color**: if colored/theme screenshots are requested, launch with `env -u NO_COLOR TERM=xterm-256color COLORTERM=truecolor ...`; the Codex agent shell may set `NO_COLOR=1`, which makes different themes render identically.

### Configuration
`proton.yaml` (all sections):
```yaml
credentials:
  username: "your_email@mail.com"
  password: "your_password"
server:
  host: "127.0.0.1"   # IMAP host (ProtonMail Bridge default)
  port: 1143           # IMAP port (use 993 for standard TLS)
smtp:
  host: "127.0.0.1"   # SMTP host (ProtonMail Bridge default)
  port: 1025           # SMTP port
ollama:
  host: "http://localhost:11434"  # Ollama API base URL
  model: "gemma2"                 # Model for classification and chat
```

Config file permissions are checked at startup; warns if group/others have access (chmod 600 recommended).

### Dependencies

Go 1.26+ required. `go-sqlite3` requires CGO (`gcc`/`clang` must be present).

| Library | Purpose |
|---------|---------|
| `charmbracelet/bubbletea` | TUI framework (Elm architecture) |
| `charmbracelet/bubbles` | Table, viewport, textinput, textarea components |
| `charmbracelet/lipgloss` | Terminal styling |
| `charmbracelet/glamour` | Markdown rendering in Compose preview |
| `charmbracelet/wish` | SSH server wrapping the TUI (`cmd/herald-ssh-server`) |
| `emersion/go-imap` | IMAP client |
| `mattn/go-sqlite3` | SQLite driver (CGO) |
| `gopkg.in/yaml.v3` | Config parsing |
| `mark3labs/mcp-go` | MCP JSON-RPC server (`cmd/herald-mcp-server`) |

## Key TUI Bindings

| Key | Action |
|-----|--------|
| `q` / `ctrl+c` | Quit |
| `1` / `2` / `3` | Switch to Timeline / Contacts / Calendar tab |
| `d` / `backspace` | Delete selected or current sender/message after confirmation |
| `r` | Refresh (reconnect + re-process) |
| `D` / `shift+backspace` | Delete selected or current sender/message immediately, without confirmation |
| `space` | Toggle selection (sender row or individual message) |
| `tab` | Cycle focus between panels |
| `enter` | Open body preview (Timeline) or details for the focused list item |
| `esc` | Close email preview (Timeline) |
| `up`/`k`, `down`/`j` | Navigate |
| `B` / `f` | Toggle folder sidebar |
| `L` | Toggle real-time log viewer overlay |
| `g` / `c` | Toggle AI chat panel outside Timeline text/compose contexts |
| `t` | Run AI classification on current folder |
| `T` / `A` | Re-classify the focused email |
| `R` | Reply: open Compose pre-filled from highlighted Timeline email |
| `c` | Open a new Compose screen from Timeline |
| `ctrl+s` | Send email (Compose screen) |
| `ctrl+p` | Toggle Markdown preview (Compose screen) |

## Development Notes

### Development Practices

#### Documentation conventions

When adding or updating features in `VISION.md` or any other planning/design document:

- Every `##` section heading must be followed by a 1–3 sentence description of what the section covers and why it matters — before any bullet points or subsections.
- All features within a section must be expressed as checkboxes: `- [x]` for implemented, `- [ ]` for planned.
- Never use plain bullet points for feature lists — always checkboxes so the document is also a progress tracker.
- Keep checkbox descriptions concrete and testable (what a user can observe), not vague intentions.

#### Process guardrails

Use these guardrails to keep Herald work fast, realistic, and bounded:

- **Verification budget**: Match verification to risk. Tiny pure-function changes need a focused test and, when warranted, the package test. UI state or key-routing changes need focused Go tests plus a relevant snapshot or tmux capture. Visual rendering, themes, inline images, or terminal protocol work needs early tmux/ttyd evidence. Large features, regressions, releases, and hardening work use the full TUI/SSH/MCP ladder.
- **Second-failure rule**: After two similar failed commands or test runs, stop rerunning the same thing. Record the current hypothesis, the smallest failing command, whether the failure is environment, fixture/setup, assertion drift, product regression, or flaky harness, and the next narrower diagnostic.
- **Degradation check**: Before implementing a bug fix or feature, identify nearby behavior that must not regress. If the plan intentionally removes, weakens, or substitutes behavior, get explicit user approval before coding.
- **No silent scope substitution**: Do not replace requested behavior with a safer or adjacent slice without saying so. If the requested behavior is unsafe, impossible, or too risky, explain the constraint and name the narrower slice before implementation.
- **Superpowers throttle**: Use full Superpowers ceremony for bugs, large features, releases, review feedback, and risky TUI/rendering work. For small or already-understood tasks, use micro-mode: name the relevant rule once, then act. Do not stack multiple process skills unless each one changes the next action.
- **Verification surface**: Every durable report should say which surface proved the change: `demo`, `virtual lab`, `live config`, `tmux`, `ttyd`, `SSH`, `MCP`, or `daemon`. Prefer the virtual mail lab for deterministic realistic mail before falling back to private live mailboxes.
- **Keyboard profile routing**: Profile-owned browse shortcuts must use stable command IDs in `internal/app/keymap.go` and resolver-backed routing/hint metadata. Do not add new browse actions through direct `shortcutKey(msg)` / `msg.String()` branches unless the branch is an explicit literal text-entry, editor, or fixed modal-confirmation exception; update shortcut help and profile tests with the command.

#### Large feature workflow
1. **Update [TUI_TESTPLAN.md](engineering/testplans/TUI_TESTPLAN.md) first** — add or update the relevant TC-xx test case(s) before writing any implementation code. This defines the acceptance criteria.
2. **Update [VISION.md](VISION.md)** — add the feature as a `- [ ]` checkbox in the relevant section with a brief description.
3. **Update [ARCHITECTURE.md](ARCHITECTURE.md)** if the change affects package responsibilities, data flows, the Backend interface, the SQLite schema, or the Phase 2/3 design. Update the relevant diagram, table, or section before writing implementation code.
4. Implement the feature.
5. Mark the checkbox `- [x]` in VISION.md when done.
6. Run the post-completion checklist below.

#### Post-completion checklist (bugs and large features)

After a bug fix or large feature is complete, run all three surface tests and save a report in `reports/`:

| Surface | How to test |
|---------|-------------|
| **TUI** | tmux workflow (see below) + relevant `engineering/testplans/TUI_TESTPLAN.md` test cases |
| **SSH** | `go build -o ./bin/herald-ssh-server ./cmd/herald-ssh-server && ./bin/herald-ssh-server`, then `ssh -p 2222 localhost` in a second terminal and exercise the affected flows |
| **MCP** | `go build -o ./bin/herald-mcp-server ./cmd/herald-mcp-server && echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' \| ./bin/herald-mcp-server` — then invoke the relevant tool(s) and verify output |

If the change touches themes, full-screen preview, inline images, terminal graphics protocols, or screen-level rendering, also run the combined theme/image gate:

```bash
make build
env -u NO_COLOR COLORTERM=truecolor PORT=7682 EVIDENCE_DIR=reports/ttyd-custom-image-preview tools/ttyd-image-harness/probe.sh
env -u NO_COLOR COLORTERM=truecolor HERALD_THEME=jade-signal PORT=7684 EVIDENCE_DIR=reports/ttyd-themed-image-preview tools/ttyd-image-harness/probe.sh
```

Save the report as `reports/TEST_REPORT_<YYYY-MM-DD>_<short-description>.md`.

---

### Bug Fix Workflow

**Always write a failing test before fixing a bug.**

#### Internal / non-TUI logic
1. Write a test in the relevant `*_test.go` file that reproduces the bug and fails.
2. Confirm it fails (`go test ./...`).
3. Fix the bug.
4. Confirm the test now passes.
5. Run the post-completion checklist above.

#### TUI logic
When the buggy behavior can be exercised through pure Go (e.g. a helper function, a model update function, state transitions, rendering logic with mock data):
1. Write a test using mock `EmailData` / fake state — no live IMAP or SMTP needed.
2. Confirm it fails, fix the bug, confirm it passes.
3. Run the post-completion checklist above.

When the bug is genuinely only observable via terminal rendering (layout, ANSI codes, key routing), fall back to the tmux workflow described below and document the repro steps in the test report.

### Database Schema
```sql
CREATE TABLE emails (
    message_id      TEXT PRIMARY KEY,
    uid             INTEGER,
    sender          TEXT,
    subject         TEXT,
    date            DATETIME,
    size            INTEGER,
    has_attachments INTEGER,
    folder          TEXT,
    last_updated    DATETIME
);

CREATE TABLE email_classifications (
    message_id    TEXT PRIMARY KEY,
    category      TEXT NOT NULL DEFAULT '',
    classified_at DATETIME NOT NULL
);
```
Cache file: `email_cache.db` (created in working directory).

### Logging
- Log file: `herald_YYYYMMDD_HHMMSS.log` under the platform user log/state directory (`~/Library/Logs/Herald` on macOS, `${XDG_STATE_HOME:-~/.local/state}/herald/logs` on Linux/BSD, `%LOCALAPPDATA%\Herald\Logs` on Windows)
- Always writes to file only (no console output, preserves TUI)
- TUI log viewer receives logs via `logger.SetLogCallback`
- `-debug` and `-verbose` currently enable the same DEBUG-level file logging

### Deletion Flow
1. `deleteSelected()` sends `DeletionRequest` structs to `deletionRequestCh`
2. `deletionWorker()` goroutine calls the appropriate `imap.Client.Delete*` method
3. Delete methods: fetch all envelope headers, match by sender/domain/message-ID, copy to Trash (tries `Trash`, `Deleted Items`, `[Gmail]/Trash`, `INBOX.Trash`), mark `\Deleted`, expunge, then delete from SQLite cache
4. Result sent to `deletionResultCh`; UI updates immediately, then reloads stats after all pending deletions finish

### Code Patterns

- **Progress updates**: IMAP goroutine sends `models.ProgressInfo` to a buffered channel; `listenForProgress()` blocks until a message arrives then triggers re-render
- **Classification channel**: `classifyCh chan ClassifyProgressMsg` (buffered 50); `listenForClassification()` reads one result at a time per Cmd, same pattern as progress
- **Body fetch**: `FetchEmailBody()` does `UidFetch` with `imap.BodySectionName{}` (full message), then MIME-parses text/plain + inline images; dispatched as a `tea.Cmd`, result is `EmailBodyMsg`
- **iTerm2 images**: `iterm2.Render()` emits `\033]1337;File=...\a`; only called when `iterm2.IsSupported()` (`$TERM_PROGRAM` contains "iTerm"); non-iTerm2 terminals get empty string
- **Domain extraction**: `cache.extractDomain()` handles compound TLDs (`co.uk`, `com.au`, etc.)
- **Text sanitization**: `sanitizeText()` strips emoji/symbols while preserving Unicode letters (table display)
- **TLS** Verify IMAP and SMTP certificates before authentication. For loopback Proton Mail Bridge, use system trust or a verified public certificate imported with `herald bridge-trust -cert <file>`. Keep the virtual mail lab on its own generated certificate.
- **Message-ID fallback**: If envelope `Message-Id` is empty, uses `uid-{UID}` as cache key
- **Attachment detection**: Recursively checks `BodyStructure.Disposition == "attachment"`
- **SSH server**: Each `wish` SSH session gets its own `LocalBackend` (own IMAP connection + shared Ollama classifier)
- **MCP server**: Reads directly from `email_cache.db` — no live IMAP needed; 4 tools: `list_recent_emails`, `search_emails`, `get_sender_stats`, `get_email_classifications`

## Generating Demo GIFs

Demo tapes live in `demos/*.tape`. Generated GIFs go to `assets/demo/*.gif`.

**Prerequisites:**
```bash
brew install vhs
```

**Regenerate all GIFs:**
```bash
make build   # TUI tapes launch ./bin/herald --demo
make build-mcp   # MCP tape launches ./bin/herald-mcp-server --demo
for f in demos/*.tape; do vhs "$f"; done
```

**Individual tape:**
```bash
vhs demos/overview.tape   # generates assets/demo/overview.gif
```

**Notes:**
- All tapes use `--demo` mode — no live IMAP or credentials needed
- Output paths are set inside each `.tape` file (`Output assets/demo/xxx.gif`)
- After changing a feature, regenerate the relevant tape to keep demos current
- Keep tapes under 30 seconds — focused demos convert better
- Tapes must be run from the project root (they reference `./bin/herald`)
