---
title: What's New in v0.13
description: Easier draft editing, Gmail labels, clearer calendar navigation, and settings fixes in v0.13.0-beta.1.
---

`v0.13.0-beta.1` makes everyday mail and calendar work easier to follow. Resume drafts directly, edit Gmail labels, return to today, and use clearer event selection, shortcuts, and themes.

## Release Delta

These changes are new since `v0.12.0-beta.1`. They address the mail and calendar workflows reviewed in the OAuth demo recordings.

- [x] Press Enter on a draft to resume writing. Gmail draft revisions update the existing draft, and successfully sent drafts stop offering draft actions.
- [x] Press Alt+L on a message to edit supported provider labels without moving it out of Inbox. Mail labels and AI tags remain distinct.
- [x] Recognize starred mail with clearer symbols, enabled by default. Turn symbols off in Settings → Theme Selection for plain text markers.
- [x] Return to today's calendar with Alt+T or the Today control, and see the selected date, visible range, and active navigation context.
- [x] Use shared mail and calendar browse commands, with modifier hints derived from the available actions.
- [x] Distinguish the focused event from calendar colors and selected items, including when only one event is visible. Deleting an event keeps details aligned with the remaining selection.
- [x] Give schedules more space in wide windows and reveal calendar context and details in compact windows.
- [x] Create events using the selected calendar's timezone when available, with local time as the fallback. Existing events retain their timezone when edited.
- [x] Read calendar editors more easily with clearer dark and light surfaces, inherited-theme accents, and optional timezone, people, and notes fields.
- [x] See clearer save and invitation language, and avoid edit or delete actions on read-only calendars.
- [x] Keep preview memories scoped to the current message context and clear stale operation status when changing tabs.
- [x] Cancel a settings panel, select another category or account, and reliably open and save the highlighted choice.

## Beta Notes

This is the first beta on the v0.13 line. Provider capabilities and terminal symbol support still determine which controls are available.

- [x] `v0.13.0-beta.1` supports editing existing Gmail user labels; label creation and renaming are not included.
- [x] Gmail uses provider-native draft updates. Other mail transports retain their replacement-draft behavior, and historical duplicate drafts are not removed automatically.
- [x] The symbol toggle provides a plain text alternative for terminals with unsuitable glyph support.
- [x] Native archives include Herald, MCP, and SSH binaries for macOS and Linux on arm64 and amd64. Linux packages require glibc 2.39 or newer.

## How To Try It

Upgrade through Homebrew, check the version, and explore the interface with synthetic demo data.

```sh
brew update
brew upgrade herald
herald --version
herald --demo
```

- [x] Open Drafts and press Enter to resume a message.
- [x] Select a Gmail message and press Alt+L to review its labels.
- [x] Open Calendar, navigate to another date, and press Alt+T to return to today.
- [x] Open Settings → Theme Selection to choose a theme or toggle mail symbols.

## Previous Release

The v0.12 line added refreshes for calendar changes made outside Herald during an open session. See [What's New in v0.12](/whats-new-in-v0-12/) for details.

## Next Release

[What's New in v0.14](/whats-new-in-v0-14/) covers reader and attachment fixes, profile migration, and the new privacy controls.
