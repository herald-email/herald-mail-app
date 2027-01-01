# Google credentials and private-data sharing

## OAuth and token storage

Herald uses a fresh S256 PKCE verifier for each desktop authorization attempt. Tokens stay available in memory for Google API calls, but configuration saves contain secure-store references instead of access or refresh tokens.

- [x] macOS uses Keychain, Windows uses Credential Manager, and Linux uses Secret Service through `go-keyring`.
- [x] Loading a legacy configuration migrates inline OAuth tokens only after validation and successful secure storage. A locked or unavailable store stops migration with an error; there is no plaintext fallback.
- [x] Multi-account Google Mail and Calendar tokens are stored separately. Configuration files retain 0600 permissions and atomic replacement.

For SSH/headless hosts without an available credential service, supply `HERALD_TOKEN_STORE_KEY` from a secret manager before starting Herald, the daemon, SSH server, or MCP server. Its value must be a base64-encoded, cryptographically random 32-byte key. Generate it once (for example with `openssl rand -base64 32`), keep it stable, and inject the same value into every process using that configuration. Do not put it in YAML, source control, or alongside the encrypted files.

In this mode, AES-256-GCM encrypted token files live in `<config-path>.tokens/`; back up that directory with the configuration and retain the key separately. Moving an OS-keyring configuration to another machine requires reauthorization or a deliberate migration while the original credential store remains accessible. A missing key or tampered ciphertext fails closed.

Herald migrates IMAP/SMTP and CalDAV passwords, Claude and OpenAI-compatible keys and the separate agent key into protected storage. YAML retains a managed `service_ref`. The same key source protects both kinds of credentials. Keep the profile at a stable absolute path. Back up the profile, encrypted records and recovery material separately. Stop all clients before moving profiles or changing key sources. Restore the original key and profile path if unlocking fails. Reauthorize or reenter credentials in a fresh profile when moving to another key source.

A saved replacement retires the old service credential bundle. `password.command` remains in YAML and runs only for authentication. Do not embed credentials in commands, URLs or headers stored in config. Check and rotate old credentials if snapshots or backups might contain readable copies. An unavailable store blocks migration. Unlinking schedules Google revocation and credential cleanup with retry. [Disconnecting an account](../../docs/src/content/docs/advanced/account-disconnect.md) describes partial removal and retained data.

[Storage protection](../STORAGE_PROTECTION.md) covers SQLCipher cache encryption, encrypted memory files, sidecar files, temporary files and logs. Application keys come from the OS credential store or the headless token-store key. A process with access to the unlocked account can still read mail after Herald opens the cache.

## Affirmative sharing consent

Settings → AI shows the chat, embedding, and agent destinations before asking for separate permissions. New and legacy configurations start without sharing grants; choosing an AI provider alone does not grant permission.

- [x] AI permission covers private mail, contacts, calendar, attachments/images, prompts, and retained cached history sent by enabled AI features, including local providers.
- [x] Background permission additionally enables indexing, classification, and contact enrichment. Interactive permission alone cannot authorize background embeddings, including mixed-provider configurations.
- [x] MCP read access covers all attached clients and the displayed profile, including retained history. Clients may forward data to their own providers. Stdio actions and allowed remote mailbox mutations require a separate grant and a trusted local `mcp_approval_command` decision.
- [x] Remote OAuth access additionally requires the token’s issuer, audience, client, subject and scope to match the private local policy. An explicit `mail:draft` grant authorizes unsent draft creation and plain-text edits, while independent Google write review remains required where applicable. The remote policy cannot authorize sending via the draft scope.
- [x] Profiles aggregate account data. A partial grant cannot authorize a combined profile. Separate accounts into distinct profiles and caches to isolate them.
- [x] Changing account identities or recipients invalidates grants. Editing AI settings starts the choices at No; review and explicitly allow the desired permissions before saving.
- [x] Saving No revokes future calls. Running AI and MCP clients check the saved configuration before subsequent requests; agent follow-up requests are checked too. Already dispatched requests and previously shared data cannot be recalled.

Use Settings locally or over SSH to grant consent before starting a headless client. Older grant formats require a fresh review. [MCP migration](../../docs/src/content/docs/advanced/mcp.md) explains the independent reviewer. Demo mode uses synthetic data.

## Review scope

These controls supply implementation evidence for Google's verification review. They do not establish provider retention/training terms or constitute an independent security assessment.

- [x] Regression coverage includes PKCE challenge/exchange binding, migration failure, multi-account storage, ciphertext tampering, consent revocation, changed recipients, agent requests, background embeddings, and MCP reads.
- [ ] Confirm production AI providers' retention/training settings and approved transport endpoints before recording the verification video.
- [ ] Record the actual deployed build's consent and revocation flows; a synthetic demo is not evidence of Google scope use.
- [x] Chat Completions and Responses requests set `store` to false, and a Moonshot API host requires Kimi contract evidence even when the provider name is different.

The optional processing hold in [Google provider eligibility](GOOGLE_PROVIDER_ELIGIBILITY.md#runtime-review-hold-sec-05) is evaluated separately from the four affirmative sharing grants. A valid grant cannot clear an unreviewed deployment. The review sidecar is checked at the same request boundary; `herald google-data-review` reports the current fingerprint and decision status without printing credentials. Chat Completions and Responses requests set `store` to false so omitted defaults cannot persist application state. A Moonshot/Kimi API host still requires separate contract evidence even when the configured provider name is not `kimi`.
