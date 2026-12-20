# Herald storage protection

Herald uses OS-managed volume encryption for mailbox content and a separate credential store for secrets. This design applies to the macOS and Linux release targets. **Assessor acceptance is pending.** The maintainers must confirm whether the applicable assessment accepts OS-managed encryption or requires an application-encrypted database and document that determination before claiming readiness.

## What the preflight verifies

Herald checks each sensitive destination before opening or creating files. An existing symlink resolves to its target volume. For new files, Herald checks the nearest existing parent. An inaccessible target or an ambiguous path fails the check.

| Platform | Evidence required by Herald | Limit |
| --- | --- | --- |
| macOS | The destination is on the startup Data volume and `/usr/bin/fdesetup status` reports FileVault on, with no ongoing conversion. | Herald checks startup FileVault state once per process. Separate external volumes need independent review, even when encrypted. |
| Linux | The filesystem's device number maps through `/sys/dev/block` to an unlocked LUKS1 or LUKS2 mapping. Every branch of a composite device must reach a LUKS mapping. | Unobservable storage layers, unsupported filesystems and containers with hidden block devices cannot be verified. |
| Other systems | No automatic approval. | Verify storage independently before considering an exception. |

The OS controls volume keys and unlocking. See [Apple’s FileVault security guide](https://support.apple.com/guide/security/volume-encryption-with-filevault-sec4c6dc1b6e/1/web/1) and [Linux dm-crypt documentation](https://docs.kernel.org/6.14/admin-guide/device-mapper/dm-crypt.html). These checks rely on trusted OS reports, device metadata and private directories. They cannot attest the hardware or protect files from programs running as the logged-in user. An unlocked filesystem exposes normal SQLite, JSON and Markdown data to authorized processes. Plan separate controls for backups, swap, hibernation, clipboard history, editor backups and cloud synchronization.

## Check a deployment

Run the installed binary as the account that launches Herald, with the same working directory, profile, home directory, temporary directory and logging environment. Repeat for a daemon or SSH deployment if the environment differs.

```sh
herald storage-check
herald storage-check -config ~/.herald/work.yaml
```

The command reads the YAML and checks volumes without opening SQLite, running password commands, resolving credentials, connecting to providers, creating logs or migrating the profile. It always ignores `HERALD_ALLOW_UNVERIFIED_STORAGE=1`. Results identify categories without exposing paths, account names, credentials or provider responses.

| Exit | Meaning | Operator action |
| --- | --- | --- |
| 0 | Every checked destination has OS evidence of protection. An in-memory database has no SQLite file to check. | Retain the category summary privately with the date, deployment identifier and build digest. |
| 1 | A destination is unverified or the profile is unreadable. | Check the profile, mounts and platform-specific evidence above. Re-run after remediation. An unknown volume may still be encrypted. |
| 2 | Arguments could not be parsed. | Check `herald storage-check --help`. |

The check covers the profile and parent, credential and migration directories, explicit or default SQLite destination and recovery files, enabled memory and vault directories, daemon token and configured TCP private key, logs, temporary directory and default downloads. Directory checks do not traverse nested mounts or attest historical copies, custom exports or external backups. Existing per-file runtime checks still apply. Run `herald migrate --check` separately for credential and profile compatibility.

For `UNVERIFIED Obsidian vault`, read the accompanying diagnostic on standard error. When sync is enabled without a vault path, there is no volume to inspect. Configure a protected vault in `memories.obsidian.vault_path` or disable unused Obsidian sync and repeat the check. For a configured destination, confirm the path is accessible, the expected volume is mounted and its encryption can be verified. A successful memory directory check does not cover an independently configured vault.

### Evidence for the assessor

Record the deployment and residual exposure before signing off on the release. Keep names, paths, screenshots of private files, keys and recovery material out of shared records.

- [ ] Attach the protected-volume summary for each deployed profile and process environment. Document every unknown volume separately with the operator’s evidence and remediation decision.
- [ ] Record how the operator verifies backup encryption and separates volume recovery material from credentials. Exercise restore and key recovery with synthetic data.
- [ ] Record the assessor’s decision and date for OS-managed encryption, any application-level encryption requirement and any conditions on unlocked hosts. An exit code of 0 cannot establish that decision.
- [ ] For each transfer and copy, including portable media, off-host backups and exports, identify the encryption mechanism and who controls recovery. For volume, credential-store and headless keys, retain evidence of key custody, access limits, separation, rotation, recovery and audit. Compare these controls with the key management examples in the [Google Workspace policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy), including a hardware security module or an equivalent system. The volume check does not evaluate key custody.

## Where user data resides

Each profile can place data on several volumes. A protected home directory alone does not cover a separately mounted cache, note vault, log directory or temporary directory.

| Data | Storage policy |
| --- | --- |
| Mail, calendar, headers, bodies, cached attachments, contacts, FTS indexes, embedding vectors, classifications and derived cache records | Verify the SQLite path and its containing directory. The database and existing `-wal`, `-shm` and `-journal` files must be regular files. Herald creates private database files and tightens legacy group or other permissions. URI-style connection strings are rejected. |
| SQLite temporary tables and indexes | Set `PRAGMA temp_store=MEMORY` on every pooled connection. Recovery files still use the database volume. See [SQLite temporary files](https://www.sqlite.org/tempfiles.html) and [the temporary storage setting](https://www.sqlite.org/pragma.html#pragma_temp_store). |
| Profile configuration and atomic replacement files | Check the configuration destination and its directory before saving. Configuration defaults remain under `~/.herald/`. |
| OAuth and service credentials | Use the OS credential store by default. Headless deployments can supply `HERALD_TOKEN_STORE_KEY` as a base64-encoded 32-byte random key from a separate secret manager. Keep the protected credential sidecar with its profile and keep the key separate. |
| Daemon access | Verify bearer file and server private-key destinations in addition to the private file checks in [daemon access](DAEMON_AUTH.md). |
| Memory records, corrections, sync state and generated Markdown | Check the memory store and actual files, including configured Obsidian vault destinations. Obsidian and its sync provider remain separate trust decisions. |
| Logs, reports and downloads | Verify their paths before writing. Keep diagnostic logs redacted and send reports only after review. A synthetic demo can run without a log file when verification fails. |
| Editor drafts, print HTML and fallback clipboard images | Check the OS temporary directory before private, randomly named files are created. Choose a protected `TMPDIR` for these features. Clipboard fallback image files persist so recipients can open the copied path. |

## Upgrade and recover a profile

For an existing installation, enable OS encryption in place where possible. A storage check never enables encryption, formats a disk, relocates a mailbox or deletes a previous copy. Changing storage locations can also change which keychain entry or credential sidecar a profile uses.

1. Stop Herald, the daemon, SSH sessions and MCP processes. Keep the profile, cache and any SQLite recovery files together. Preserve a verified encrypted backup and a separately recoverable volume key.
2. Have the OS administrator provision FileVault or LUKS and complete encryption. Verify each configured location, including memory, the Obsidian vault, `HERALD_LOG_DIR` and `TMPDIR`. Keep private directories owner-only.
3. Use ordinary filesystem paths for `cache.database_path`. If moving a profile, copy the closed database and its recovery files together, update paths, and preserve the original until a restart succeeds. Retain the credential store and any `.tokens` directory. Reauthenticate if the protected credentials cannot be resolved.
4. Launch Herald without the exception variable. Confirm that the profile opens and that cached messages, search, memory and authorized accounts survive another restart. Check for older copies, exports and backups before retiring previous storage through the organization's disposal process.
5. For recovery or rotation, use the OS or managed-device procedures for FileVault recovery credentials and LUKS keyslots. Verify a new recovery path before retiring the prior one. Keep volume recovery credentials and headless token-store keys separate. A changed token-store key alone cannot decrypt an existing sidecar. Restore the known-good key or reauthorize accounts before retiring it.

A missing key, locked credential store, invalid authentication tag or unverifiable volume must be resolved at the affected boundary. Do not delete the cache or copy secrets into YAML to work around a failed launch. If storage is independently verified or a user explicitly accepts the risk of unencrypted storage, a single invocation can opt out of the volume check.

```sh
HERALD_ALLOW_UNVERIFIED_STORAGE=1 herald -config ~/.herald/conf.yaml
```

This exception provides no encryption and extends to child processes inheriting that environment. It does not disable credential protection, private daemon permissions or SQLite path checks. Avoid making it a shell-wide or service-wide default.

## Reproduce the synthetic checks

These commands exercise the migration, restart, key failure and OS detection logic using test fixtures. They do not certify that any particular physical disk is encrypted.

```sh
go test ./internal/storageguard -count=1
go test ./internal/cli -run '^TestStorageCheck' -count=1
go test -tags sqlite_fts5 ./internal/cache -run 'TestSyntheticStorage|TestCachePrivate|TestCacheRejects' -count=1
go test ./internal/config -run 'TestSecureTokens|TestServiceSecret' -count=1
go test ./internal/memory ./internal/printing ./internal/logger -count=1
```

The migration fixture upgrades a legacy schema, writes a synthetic message and embedding, closes and reopens twice, and verifies FTS when available. Additional fixtures exercise FileVault status transitions, mixed Linux backing devices, missing destinations, symlinked recovery files and explicit risk acceptance. A test-only environment supplies synthetic credentials and permits unverified temporary filesystems. The production commands do not import that test helper.
