---
title: Uninstall
description: Remove Herald binaries, config, cache files, and logs.
---

Removing the Herald executable leaves local data and provider permissions in place. If you plan to keep using Herald with other accounts, [disconnect the account](/advanced/account-disconnect/) instead. To remove all Herald data, review each profile on each host before uninstalling the last copy of the app.

## Retire a profile

Use this procedure when you are leaving Herald or retiring a profile that still has its final mail account. Save any unsynced work you need. Deleting the local profile does not delete messages or events at your provider.

1. [Turn off AI and MCP sharing](/security-privacy/#manage-sharing) and save. Disable scheduled jobs and external automation. Stop the daemon with `herald stop -config /path/to/conf.yaml` and close other sessions using the profile.
2. While the configuration and credential store are available, resolve [pending credential cleanup](/advanced/account-disconnect/#google-access-and-retries) in the local TUI. Then quit Herald, including any SSH and MCP servers. Check that all processes using the profile have stopped.
3. Review [Google Account connections](https://myaccount.google.com/connections) and revoke unwanted access. Revocation can affect other apps and profiles using the same Google project for that identity. Revoke app passwords and provider keys separately after checking who else uses them.
4. Before removing the YAML file, identify `cache.database_path`, per-source caches, `memories.directory`, any vault, downloads, logs and custom locations. Check whether other profiles rely on those files. Keep needed backups and their recovery material protected.
5. Review the files below. Remove only data that belongs to the retired profile. Delete the configuration file itself last. Its default path is `~/.herald/conf.yaml`.

## Review local copies

These items may be on the machine running the daemon or SSH server. Check exports, backups, synced copies, editor temporary files and data retained by third-party services separately.

| Location | What to check |
| --- | --- |
| Configured SQLite databases, usually under `~/.herald/cached/` | Removing a database affects every account in it. Retire a closed database and its matching `-wal`, `-shm` and `-journal` files together. Never delete sidecars while a process has the cache open. |
| Memories, normally under `~/.herald/memories/` | Review records and exported notes individually. Authored notes, shared records and linked files in an Obsidian vault may belong to other projects. |
| `<config>.migration/` | The protected rollback record and any SQLite snapshot may contain former accounts and private mail. Keep recovery credentials available until [rollback](/reference/config/#upgrade-and-recover-a-profile) and restore are no longer needed. |
| OS credential store or `<config>.tokens/` | Review unused saved credentials and recovery keys. Remove only entries you can attribute to this profile. Other profiles or backups may require the same headless key. |
| Logs | Check `HERALD_LOG_DIR` or the [default log locations](/security-privacy/#logs). Multiple profiles can log to the same directory. |
| MCP clients | Remove the Herald registration from each client and review retained tool results, conversation history and downstream copies. |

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
