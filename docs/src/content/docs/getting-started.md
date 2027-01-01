---
title: Getting Started
description: Install Herald, run it for the first time, and understand the generated config.
---

This page covers the shortest route to a usable Herald session: install Herald,
run demo mode, learn the UI safely with fake mail and demo calendar data, then
connect real accounts when you are ready. For every visible screen after launch,
continue with [Global UI](/using-herald/global-ui/) and the tab pages.

[Download v0.17.0-beta.1 for macOS or Linux](https://github.com/herald-email/herald-mail-app/releases/tag/v0.17.0-beta.1). If you already have a profile, review [the upgrade steps](/whats-new-in-v0-17/#before-you-upgrade) before starting Herald. Run `herald --version` to confirm which build is installed.

## Requirements

- Demo mode requires no mailbox, calendar account, Ollama, or API key
- Real account setup needs a mail account and SMTP settings or a supported OAuth path when you are ready to leave demo mode
- No AI runtime is required for the core app. Mail sync, reading, compose, search, cleanup, Calendar, and settings work without Ollama or cloud model keys.
- Optional after setup: Ollama for local semantic search, classification, chat, quick replies, and AI draft help. External AI providers are opt-in.
- Recommended: a modern terminal with mouse events and OSC 8 hyperlinks for clickable navigation and hardened email links. Common OSC 8-capable terminals include iTerm2, Kitty, WezTerm, GNOME Terminal and other VTE-based terminals, and Windows Terminal; see the [full OSC 8 adoption list](https://github.com/Alhadis/OSC8-Adoption/) for current compatibility. For inline image rendering, use a Kitty-protocol terminal such as Ghostty on macOS or Kitty itself; iTerm2 is also supported through its inline image protocol. Other terminals still get safe placeholders or local `open image` links when available.
- For source builds only: Go 1.26 or newer, a C compiler such as `clang` or `gcc`, and on Linux the OpenSSL development files (`libssl-dev`) for SQLCipher

## macOS with Homebrew

```sh
brew tap herald-email/herald
brew trust herald-email/herald
brew install herald
herald --demo

# When you are ready to connect real accounts:
herald
```

Homebrew installs the primary `herald` CLI. Use `herald mcp` for MCP and
`herald ssh` for SSH mode; the package also includes `herald-mcp-server` and
`herald-ssh-server` as compatibility wrappers for older configs and scripts.
Release builds include the Google OAuth defaults used by the recommended Gmail
and Google Calendar setup paths.

Update and upgrade:

```sh
brew update
brew upgrade herald
```

For a full tap reset:

```sh
brew uninstall herald
brew untap herald-email/herald
brew tap herald-email/herald
brew trust herald-email/herald
brew install herald
```

## Nightly builds

Nightly builds are short-lived GitHub Actions artifacts for testing the latest successful `main` build before the next beta tag. They are not signed releases or Homebrew packages; see [Nightly Builds](/nightly-builds/) for download steps and channel rules.

## Linux installation

Starting with `v0.8.0-beta.1`, Homebrew and GitHub releases include native Linux x86_64 and arm64 archives with embedded OAuth defaults. Use the same tap, trust, and install commands shown above, or download an archive from [the v0.17.0-beta.1 release](https://github.com/herald-email/herald-mail-app/releases/tag/v0.17.0-beta.1).

Linux binaries are built on Ubuntu 24.04 and require glibc 2.39 or newer, plus OpenSSL 3 `libcrypto` at runtime. Older glibc distributions and musl-based systems should build from source using Go 1.26+, a C compiler and `libssl-dev`.

## Install from source with Go

```sh
go install github.com/herald-email/herald-mail-app/cmd/herald@v0.17.0-beta.1
herald --demo
```

That command installs the primary CLI binary as `herald`; its `mcp` and `ssh`
subcommands replace the older standalone command names for new setups. For a
local checkout:

```sh
git clone https://github.com/herald-email/herald-mail-app.git
cd herald-mail-app
make build
./bin/herald --demo
```

If you need Gmail OAuth or Google Calendar OAuth from a source checkout, prepare local OAuth defaults before building or export runtime credentials. See [Local OAuth Builds](/development/local-oauth-builds/) for `.herald-dev.env`, runtime variables, and release-style local builds.

For development, you can also run:

```sh
make run
```

## First launch

Run `herald --demo` first to explore a fake inbox and demo calendar without
touching real mail, calendar accounts, Ollama, or API keys. Herald uses
`~/.herald/conf.yaml` by default; when you run `herald` without `--demo`, a
missing or empty config opens the first-run setup wizard.

The wizard recommends Gmail OAuth for Google accounts and can fill IMAP presets for common alternatives, including Gmail App Password, Proton Mail Bridge, Fastmail, iCloud, and Outlook. See [First-run Wizard](/first-run-wizard/) for the screen-by-screen details.

To explore safely before connecting accounts, run `herald --demo`, press or click `3 Calendar`, and try Week, Day, 3-Day, Agenda, Search, Event Detail, and the demo invitation import flow.

<!-- HERALD_SCREENSHOT id="getting-started-main-tui" page="getting-started" alt="Herald main interface after initial sync" state="demo mode, 120x40, Timeline tab active" desc="Shows the first usable Herald interface with tab bar, folder sidebar, Timeline list, status bar, and key hints." capture="tmux demo 120x40; ./bin/herald --demo; press 1" -->

![Herald main interface after initial sync](/screenshots/getting-started-main-tui.png)

## Useful flags

```sh
herald -help
herald -debug
herald -verbose
herald -config custom.yaml
herald --demo
```

Use `./bin/herald --demo` instead when trying a source checkout before real
setup, and `./bin/herald` when launching that checkout against real accounts.
`-debug` and `-verbose` both enable DEBUG-level file logging. Herald does not
write logs to the terminal because that would corrupt the TUI.

## Example config

The `ollama:` block is optional and can be omitted until you enable local AI.

```yaml
credentials:
  username: "your@email.com"
  password: "your-password-or-app-password"
server:
  host: "imap.fastmail.com"
  port: 993
smtp:
  host: "smtp.fastmail.com"
  port: 587
ollama:
  host: "http://localhost:11434"
  model: "gemma3:4b"
  embedding_model: "nomic-embed-text-v2-moe"
```

This example shows legacy input. For a real account, prefer the setup wizard or a [password command](/reference/config/#external-mailbox-passwords). Herald migrates saved passwords to the operating system credential store by default. Keep profile files private with `chmod 600 ~/.herald/conf.yaml` and protect older copies separately.

Run `herald storage-check` to check the storage used by your profile. Review [storage and recovery](/security-privacy/#local-files) before upgrading an existing installation.

## Browser terminal option

Herald can run in a browser tab through `ttyd`:

```sh
brew install ttyd
ttyd -W herald --demo
```

Open `http://localhost:7681`. The `-W` flag is required for keyboard input.

## What to read next

- [First 5 Minutes](/first-5-minutes/) for a short demo-mode loop before the full manual.
- [Demo Mode](/demo-mode/) for the safe fake inbox and demo calendar.
- [Provider Setup](/provider-setup/) when you are ready to connect real accounts.
- [Timeline](/using-herald/timeline/) for the default inbox workflow.
- [Calendar](/using-herald/calendar/) for the schedule workspace, demo calendar, and invitation import flow.
- [All Keybindings](/reference/keybindings/) for a compact command table.
