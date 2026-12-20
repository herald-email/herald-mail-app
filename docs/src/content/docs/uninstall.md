---
title: Uninstall
description: Remove Herald binaries, config, cache files, and logs.
---

Herald does not install a background service unless you explicitly run or configure one. Homebrew installs the release binaries on macOS; source checkouts create local build outputs.

## Remove Homebrew install

```sh
brew uninstall herald
```

For a full tap reset before reinstalling:

```sh
brew untap herald-email/herald
brew tap herald-email/herald
brew trust herald-email/herald
brew install herald
```

## Remove build outputs

From the repository root:

```sh
make clean
```

Or remove binaries manually:

```sh
rm -rf bin/
```

## Remove config

Default config:

```sh
rm -f ~/.herald/conf.yaml
```

If you used custom config files, remove those paths too.

## Review recovery files

Check the `<config>.migration/` directory beside each profile before removing it. This contains the protected rollback record and can include a full SQLite backup with private mail. Keep the original keychain or headless key available until you no longer need recovery. Include these files in your normal secure backup disposal process.

## Remove cache files

Check `cache.database_path` in your config before deleting it. Generated cache files usually live under `~/.herald/cached/`.

```sh
rm -rf ~/.herald/cached/
```

If you used a custom cache path, remove that file directly.

## Remove logs

macOS:

```sh
rm -rf ~/Library/Logs/Herald
```

Linux/BSD:

```sh
rm -rf "${XDG_STATE_HOME:-$HOME/.local/state}/herald/logs"
```

Windows PowerShell:

```powershell
Remove-Item -Recurse -Force "$env:LOCALAPPDATA\Herald\Logs"
```

## Remove MCP client config

If you added Herald as an MCP server to Claude Code, Cursor, Windsurf, Codex, or another client, remove that client-side entry separately. Herald cannot remove tool registrations from external clients automatically.
