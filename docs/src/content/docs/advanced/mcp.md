---
title: MCP Server
description: Connect Herald's cached mail, AI, contacts, drafts, rules, and daemon-backed write tools to MCP clients.
---

Herald exposes its MCP server through the primary `herald mcp` subcommand. It speaks JSON-RPC over stdio by default and optionally offers OAuth-protected Streamable HTTP. It reads the configured SQLite cache, and uses the daemon for tools that must mutate mail or talk to IMAP/SMTP live. The legacy `herald-mcp-server` binary remains available only as a compatibility wrapper for older MCP configs.

## Authorize a client

[Herald v0.16.1-beta.1](/whats-new-in-v0-16/) separates read access from actions. The v0.10 and v0.13 betas have one combined MCP permission. Leave it disabled if a client needs read-only access and upgrade before granting that access.

Choose **Settings → MCP access** (or run `herald settings mcp`) and review the complete set of accounts. Read permission lets attached clients see cached data and history. Stdio does not identify individual client applications. Run separate profiles with separate caches when only one account should be visible.

To keep read access and stop separately approved actions, open **Settings → AI**, choose **No** for actions, and save. To stop all MCP access, turn off access in **Settings → MCP access** or use the CLI. Review the [sharing choices](/security-privacy/#manage-sharing) and save. Remove copies already forwarded to a client or its providers through their own controls.

For actions, first install a trusted local approval program. Set `mcp_approval_command` in your profile to its absolute executable path, restart Herald, then grant MCP read and action access. Changing the path invalidates the action grant. Leave actions disabled if no trusted reviewer is available.

Herald passes a JSON object with `accounts`, `tool` and `arguments` on standard input. These may contain private content. The reviewer should display the operation and targets safely, obtain a fresh local decision, avoid logging and exit zero only on approval. Denial, missing executables, cancellation, timeouts after 90 seconds and revoked consent block dispatch. Only a minimal PATH is supplied. Keep the helper and its directory private. A client-provided approval flag has no effect.

[Example local reviewer](https://github.com/herald-email/herald-mail-app/blob/main/tools/security/review-mcp.py) uses a controlling terminal. Detached clients need a local reviewer with an independent trusted user interface. Never use an unconditional success command.

## Install or Build

After installing Herald and completing account setup, review access in an interactive terminal. You can run `herald settings mcp` or press **Shift+S → MCP access** in Herald. Only allow clients you trust with data from all configured accounts, then confirm the change.

```sh
go install github.com/herald-email/herald-mail-app/cmd/herald@v0.16.1-beta.1
herald settings mcp -config ~/.herald/conf.yaml
herald mcp -config ~/.herald/conf.yaml
```

From a local checkout, build the same primary CLI and substitute `./bin/herald`
for `herald` in the examples:

```sh
go build -o bin/herald ./cmd/herald
./bin/herald settings mcp -config ~/.herald/conf.yaml
./bin/herald mcp -config ~/.herald/conf.yaml
```

The server reads JSON-RPC from standard input and never prompts for consent. To check access and list tools in a single command, run the following smoke test.

```sh
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | herald mcp -config ~/.herald/conf.yaml
```

If the cache is empty, open the TUI first and let Herald sync at least one folder.

<!-- HERALD_SCREENSHOT id="mcp-tools-list-terminal" page="mcp" alt="MCP tools list smoke test output" state="local shell, cache initialized" desc="Shows a tools/list JSON-RPC smoke test proving the Herald MCP server is discoverable." capture="terminal; go build -o bin/herald ./cmd/herald; echo tools/list JSON into ./bin/herald mcp" -->

![MCP tools list smoke test output](/screenshots/mcp-tools-list-terminal.png)

## Readiness Checklist

MCP has a few capability levels because some tools read the SQLite cache while others need live IMAP, SMTP, attachments, or AI. Use the same `-config` path for the TUI, daemon, and MCP server so they share the same cache and daemon settings.

| Capability | Requirement |
| --- | --- |
| Cache-only read tools such as recent mail, unread mail, keyword search, sender stats, contacts, rules, dry-run cleanup previews, and stored classifications | Run the TUI or daemon long enough to sync the SQLite cache. |
| Body lookup, email summaries, action-item extraction, and draft-reply generation | For `get_email_body`, pass the `message_id` and `local_id` from the search result to select the exact mailbox copy. The private daemon can retrieve uncached text. AI summaries and draft generation still require a cached body. |
| Semantic search, summarization, classification, action items, and AI draft replies | Configure an AI provider and grant AI sharing separately in [Settings](/features/settings/). Ollama can also provide embeddings for semantic search. |
| Sync, drafts, attachments, send/reply/forward, folder mutation, cleanup execution, unsubscribe, and mail mutation tools | Start `herald serve -config ~/.herald/conf.yaml` before or during the MCP client session. The MCP server re-checks the daemon when a daemon-backed tool runs. |

Recommended live setup:

```sh
herald serve -config ~/.herald/conf.yaml
herald status
echo '{"jsonrpc":"2.0","id":1,"method":"tools/list"}' | herald mcp -config ~/.herald/conf.yaml
```

## Client Examples

Claude Code:

```sh
claude mcp add herald -- herald mcp -config ~/.herald/conf.yaml
```

Cursor `.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "herald": {
      "command": "herald",
      "args": ["mcp", "-config", "~/.herald/conf.yaml"]
    }
  }
}
```

Codex users can configure an explicit local profile and limit the session to read-only discovery and search. See the [Codex setup and scoped search example](/mcp-setup/#codex).

## Account and cache coverage

`get_server_info`, `list_folders`, `get_sync_status`, `search_emails`, and `search_by_sender` accept optional `source_id` and `account_id` selectors. Discovery returns configured mail source identities and known folders with cache freshness evidence. With no source/account selector, a folder search covers that name across all configured mail sources, including repeated folder names. Both selectors together intersect the scope. No selector grants new access.

Results include the cache scope and observations even for zero matches. Freshness refers to recorded sync attempts, and a missing or stale cache cannot establish that a message is absent from the provider. These five tools never initiate a live sync. Other mail tools retain their existing behavior and consent requirements.

## Tool Categories

| Category | Tools |
| --- | --- |
| Read/search | `list_recent_emails`, `search_emails`, `get_sender_stats`, `get_email_classifications`, `get_email_body`, `list_unread_emails`, `search_by_date`, `search_by_sender`, `semantic_search_emails` |
| AI/classification | `classify_email`, `classify_folder`, `summarise_email`, `summarise_thread`, `extract_action_items`, `draft_reply`, `list_classification_prompts`, `classify_email_custom`, `get_custom_category` |
| Rules and cleanup | `list_rules`, `add_rule`, `run_rules`, `list_cleanup_rules`, `create_cleanup_rule`, `dry_run_cleanup_rules`, `run_cleanup_rules` |
| Contacts | `list_contacts`, `search_contacts`, `semantic_search_contacts`, `get_contact` |
| Folder/sync | `list_folders`, `get_server_info`, `sync_folder`, `sync_all_folders`, `get_sync_status`, `create_folder`, `rename_folder`, `delete_folder` |
| Message mutation | `mark_read`, `mark_unread`, `delete_email`, `archive_email`, `move_email`, `delete_thread`, `archive_thread`, `bulk_delete`, `archive_sender`, `bulk_move`, `unsubscribe_sender`, `soft_unsubscribe_sender` |
| Compose/drafts | `send_email`, `save_draft`, `list_drafts`, `get_draft`, `update_draft`, `send_draft`, `reply_to_email`, `forward_email` |
| Attachments | `list_attachments`, `get_attachment`, `read_attachment_text` |

Read-only cache tools can work without the daemon after the TUI has populated the cache. `dry_run_cleanup_rules` is read-only: it previews selected or enabled cleanup-rule matches without mutating mail or updating rule metadata. Write, sync, send, draft, attachment, unsubscribe, folder mutation, live cleanup execution, and many live classification tools require the daemon.

## Daemon Interaction

At startup, the MCP server probes the authenticated Unix socket or the explicitly configured HTTPS endpoint. Start the daemon with the same profile for live tools.

Start the daemon when you want MCP tools to mutate mail:

```sh
herald serve -config ~/.herald/conf.yaml
```

## Data And Privacy

The MCP server exposes cached email data to the MCP client you configure. The client may include returned mail data in its own model requests. Daemon-backed tools can mutate IMAP mail, send SMTP messages, save drafts, retrieve attachments, run cleanup rules, and trigger unsubscribe actions.

## Troubleshooting

If Herald requests consent, run `herald settings mcp -config PATH` with the exact file your client uses, review the scope and save your decision. Changing accounts can invalidate a previous grant. Use the same command and choose **No** to revoke future access. AI and background permissions are independent of this command.

If `tools/list` still fails, confirm the binary path and `-config` path. If read tools return no rows, run the TUI and sync a folder. If write tools fail, start `herald serve` and check `herald status`.

If `herald serve` prints `panic: parsing "POST /v1/folders/{name...}/rename": ... wildcard not at end`, upgrade Herald. That older binary cannot start the daemon, so daemon-backed MCP tools such as sync, drafts, attachments, sending, and folder/mail mutation will remain unavailable.

## Related Pages

- [Daemon Commands](/advanced/daemon/)
- [Rules and Automation](/features/rules-automation/)
- [Privacy and Security](/security-privacy/)
- [Config Reference](/reference/config/)

## Remote access over HTTPS and OAuth 2.1

Remote MCP is opt-in. Herald runs a Streamable HTTP resource server that delegates sign-in, consent, token issuance and PKCE to an external OAuth 2.1 authorization server. The existing stdio commands and tools continue to work.

```text
Assistant -- HTTPS + OAuth access token --> Cloudflare
                Cloudflare Tunnel --> cloudflared on your laptop
                      --> Herald MCP on 127.0.0.1:8080
Herald MCP -- HTTPS token introspection --> Your authorization server
```

Use a dedicated hostname, such as `mcp.example.com`, and an HTTPS OAuth issuer that you control. The OAuth issuer can be hosted separately; the Herald process and Cloudflare connector run on your laptop. Cloudflare terminates public TLS and therefore processes MCP request and response content. Grant access only to assistants and infrastructure providers you trust with your mail.

### 1. Configure an OAuth authorization server

Use an OAuth 2.1-compatible provider with authorization code + S256 PKCE, authorization server discovery (RFC 8414 or OpenID Connect discovery), resource/audience targeting and authenticated RFC 7662 introspection. Pre-register each assistant that you plan to use. The provider must enforce:

- Exact registered redirect URIs, S256 PKCE for public clients, state validation by clients, and MFA for user sign-in.
- A dedicated resource audience equal to the complete public MCP URL, e.g. `https://mcp.example.com/mcp`. Accept the MCP client's resource indicator, or bind this dedicated audience to that client's registered grant.
- Short-lived access tokens (five minutes recommended), refresh-token rotation and revocation. Disable implicit and password grants, unrestricted registration, and client credentials for interactive assistant clients.
- Only the scopes the assistant requires. Define the Herald scope names below; do not give write scopes as general defaults.

Create a separate confidential introspection client for Herald. Configure its introspection endpoint to use HTTP Basic client authentication over HTTPS. The endpoint must return `active`, `iss`, `aud`, `client_id`, `sub`, `scope`, `token_type` (Bearer) and `exp` for an active **access token**. `nbf` is checked when present. Both single-string and array audiences work. Refresh tokens and ID tokens must not be reported as active bearer access tokens. The introspection endpoint must share the configured issuer's HTTPS hostname.

For example, with a separately secured [Keycloak installation](https://www.keycloak.org/docs/latest/server_admin/):

1. Create a dedicated realm with HTTPS and an MFA-required browser authentication flow. Create one account for each authorized person, and record its immutable user ID (the token's `sub`).
2. Create an OpenID Connect confidential client named `herald-introspection` with client authentication enabled. Disable its interactive, direct-access and service-account grants. Copy its secret into the private Herald policy file in step 2.
3. Create a public OpenID Connect client for each assistant, with Standard Flow enabled, exact valid redirect URIs provided by the assistant, and S256 PKCE required. Disable Direct Access Grants and Implicit Flow.
4. Create OAuth client scopes using the names in the table below, include them in the token's scope claim, and attach only the permitted scopes to the corresponding assistant clients.
5. Add audience protocol mappers to the assistant clients' dedicated scopes. Include the custom audience `https://mcp.example.com/mcp` and, for Keycloak versions enforcing introspection audience validation, the `herald-introspection` client audience. Keep Keycloak's introspection audience checks enabled.
6. Verify the issuer metadata at `https://auth.example.com/realms/herald/.well-known/openid-configuration`. The introspection endpoint is `https://auth.example.com/realms/herald/protocol/openid-connect/token/introspect`. Verify a test access token's introspection response matches the requirements above before connecting Herald to private data.

For a passwordless-only realm, enable WebAuthn passwordless registration and require a discoverable credential and user verification. Set the relying-party ID to the exact HTTPS OAuth hostname. Leave authenticator attachment unspecified if the owner needs both platform passkeys and external FIDO2 security keys such as a YubiKey. Enroll additional keys through the authenticated identity-provider credential-management flow. Provision the approved user with a one-time credential solely to enroll a passkey. After confirming a WebAuthn passwordless credential exists, create a browser authentication flow containing only the **WebAuthn Passwordless Authenticator** execution with requirement **Required**, bind it to the dedicated Herald realm, remove the user's temporary password credential and revoke the enrollment session. Keep the issuer administration realm accessible only through the local administrative interface. Reauthenticate through the public endpoint to verify the passwordless flow before permitting private mail.

#### Enroll and verify an additional passkey from Herald

Create a separate **public** OpenID Connect client named `herald-enrollment` in the same realm. Enable Standard Flow and require S256 PKCE. Register the exact redirect URI `http://127.0.0.1:18766/callback`. Disable Direct Access Grants, Implicit Flow, service accounts, device authorization, and CIBA. Give this client no Herald mail scopes and no `offline_access` grant. Do not add its client ID to the remote MCP policy. A short access-token lifespan, such as 60 seconds, is sufficient.

Ensure the Keycloak `WebAuthn Register Passwordless` required action is enabled. Set the modern passwordless policy to require discoverable credentials and user verification, with authenticator attachment unspecified. Keep the existing passkey and remove passwords only after confirming that passwordless sign-in works.

Run the command on the laptop:

```sh
herald settings mcp enroll-passkey \
  --issuer https://auth.example.com/realms/herald
```

The command opens the browser at the issuer and binds its callback to localhost. First sign in using an existing passkey. Then choose where to store the new passkey:

- **1Password:** choose the 1Password browser extension and save the discoverable credential.
- **YubiKey or another FIDO2 security key:** choose the browser's external security-key option, insert or tap the key, enter its FIDO2 PIN, and touch the key when prompted. The PIN is verified by the authenticator.

On macOS add `--browser Safari` to choose Safari when the default browser has a conflicting passkey extension. If your deployment uses a different enrollment client or callback port, set `--client-id` and `--port` and ensure the issuer has the exact same redirect registered.

To confirm either enrolled authenticator can sign in independently, run the same command with `--verify` and choose the desired credential. The CLI never prints or persists access or refresh tokens. In the TUI, open **Settings → MCP access**, press the right arrow to open the value list, select **Enroll passkey**, enter the HTTPS issuer, and press Enter. This uses the default enrollment client and port above and does not change Herald's local sharing permissions. Press Esc to cancel the local wait.

Keep at least two working passkeys in separate places and review their labels in the issuer's administrative interface. A lost key can be removed individually without switching to password login. See [Keycloak application-initiated actions](https://www.keycloak.org/docs/latest/server_admin/#con-aia_server_administration_guide) and [Yubico's FIDO2 passkey guide](https://docs.yubico.com/software/yubikey/tools/authenticator/auth-guide/fido2.html).

See [Keycloak's OIDC endpoint documentation](https://www.keycloak.org/securing-apps/oidc-layers) and the [MCP authorization specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization). Provider versions and assistant registration mechanisms differ; use a provider whose discovery, registration and resource-indicator support matches your assistant.

#### Self-host Keycloak on the laptop

A tested topology uses Keycloak and PostgreSQL in Docker Compose, with a persistent database volume and a private container network. Follow Keycloak's [container guide](https://www.keycloak.org/server/containers) and [reverse proxy guide](https://www.keycloak.org/server/reverseproxy). Use supported, pinned image versions or digests. Set the database to PostgreSQL, persist its data outside the container, and keep the database password and initial administrator credentials in private environment files.

Publish only Keycloak's HTTP listener to `127.0.0.1:18080:8080`; do not publish PostgreSQL or the management listener. The authorization server uses these settings:

```ini
KC_DB=postgres
KC_HOSTNAME=https://auth.example.com
KC_HOSTNAME_STRICT=true
KC_HTTP_ENABLED=true
KC_PROXY_HEADERS=xforwarded
KC_HOSTNAME_ADMIN=http://127.0.0.1:18080
```

Configure trusted proxy addresses for the actual connector and container topology. Use production start mode, not development mode. Configure the dedicated realm and clients above through the local administrative interface. Keep the database and its backups private, encrypted at rest, and regularly updated. Keep the public HTTPS issuer stable because the relying-party hostname and OAuth token issuer bind to it.

### 2. Create a private remote policy

Create the file in the same user account that runs Herald. Keep it out of source control and backups that are accessible to others.

```bash
mkdir -p ~/.herald
umask 077
touch ~/.herald/remote-mcp.json
chmod 600 ~/.herald/remote-mcp.json
```

Edit it with a local text editor. Replace the example hostnames, client IDs, subject and secret with your values.

```json
{
  "resource": "https://mcp.example.com/mcp",
  "issuer": "https://auth.example.com/realms/herald",
  "introspection_url": "https://auth.example.com/realms/herald/protocol/openid-connect/token/introspect",
  "introspection_client_id": "herald-introspection",
  "introspection_client_secret": "REPLACE_WITH_CONFIDENTIAL_CLIENT_SECRET",
  "grants": [
    {
      "client_id": "my-assistant",
      "subject": "REPLACE_WITH_IMMUTABLE_USER_ID",
      "scopes": ["mail:read"]
    }
  ]
}
```

For a co-located identity provider, optionally set `introspection_loopback_url` to its literal HTTP loopback address and the exact same introspection path. This keeps local verification traffic off the public tunnel; Herald still verifies the public HTTPS issuer and resource audience and disallows redirects. The endpoint must belong to the same trusted identity provider.

Every request must present an access token issued by the configured issuer, for the exact MCP resource, with both an approved client ID and subject. A tool is available only when its scope appears in both the token and the local grant. The policy is loaded at startup; restart the remote process to apply policy changes. Wildcards and anonymous access are unsupported.

| Scope | Remote tools |
| --- | --- |
| `mail:read` | Mail listing and searching, body/thread lookup, classifications, sender statistics, draft listing/body lookup, attachment metadata and attachment data, automation and cleanup rule inspection/dry-run, and source/folder/sync-status discovery. AI-assisted summaries, semantic search and reply suggestions also require Herald’s AI sharing consent. |
| `contacts:read` | Listing and searching contacts; contact detail requires `mail:read` as well because it includes recent email subjects |
| `calendar:read` | Cached calendar listing, searching and event detail |
| `mail:draft` | Save new unsent drafts and edit standalone plain-text drafts (requires local daemon). Rich or threaded drafts are rejected before replacement. A provider-added reference to the draft’s own Message-ID does not count as threading. |
| `mail:write` | Mark read/unread, archive and move individual messages; legacy grants continue to allow draft creation (requires local daemon) |
| `mail:send` | Send a new email (requires local daemon) |

Remote OAuth scopes supplement Herald’s profile-wide MCP read consent. An explicit local `mail:draft` grant authorizes remote creation and editing of unsent drafts without local per-action approval; other mutations retain local action consent and review. The separate Google data review remains required for eligible profiles, including the write review for draft changes. Remote scopes are profile-wide, so every permitted assistant may see data from all configured accounts within the granted capability. Use a separate Herald profile containing only the intended accounts if you need account isolation. Remote attachment retrieval returns data to the client and rejects local filesystem destinations. Read scopes permit safe rule inspection and previews. AI calls remain subject to the existing AI sharing consent. Sending, cleanup execution, bulk operations, unsubscribe, deletion and calendar mutations require their appropriate existing local permissions or are excluded from remote access. Draft edits require a single-mail-account daemon profile and the exact UID and canonical folder from the draft listing. Only standalone plain-text drafts can be replaced. Edit rich, multipart, attached or threaded drafts in the TUI. Herald verifies the replacement before removing the original. If the replacement identity or deletion cannot be confirmed, the error reports the available replacement location and retains the original whenever possible.

### 3. Start Herald on loopback

Start with synthetic data to verify the complete authentication path.

```bash
herald mcp --demo --transport http \
  --listen 127.0.0.1:8080 \
  --remote-config ~/.herald/remote-mcp.json
```

The server accepts only literal loopback bind addresses. Its public Host header must match the configured resource. Test the origin locally while preserving that Host header.

```bash
curl -i -H 'Host: mcp.example.com' http://127.0.0.1:8080/mcp
curl -fsS -H 'Host: mcp.example.com' \
  http://127.0.0.1:8080/.well-known/oauth-protected-resource/mcp
```

The first request should return HTTP 401 with a Bearer OAuth discovery challenge, and the second should return only public resource metadata.

After validating the tunnel and OAuth sign-in with demo mail, stop the demo. In Herald, open **Settings → MCP access** for the selected profile and grant MCP read access, or run `herald settings mcp -config ~/.herald/conf.yaml`. Save the choice. Remote draft operations require the explicit local `mail:draft` policy grant and current Google data review where applicable. For sending or other mailbox mutations, independently review MCP actions in **Settings → AI** and save.

```bash
herald mcp --transport http --listen 127.0.0.1:8080 \
  --remote-config ~/.herald/remote-mcp.json -config ~/.herald/conf.yaml
```

If using draft, write or send scopes, run `herald serve -config ~/.herald/conf.yaml` separately using its default authenticated Unix socket or a loopback-only TCP daemon. Do not publish the daemon port or its API. Ordinary local stdio access continues to use `herald mcp -config ~/.herald/conf.yaml`.

For daily use, start one daemon per profile and open the TUI with the **same** profile:

```sh
herald serve -config ~/.herald/conf.yaml
# In another terminal:
herald -config ~/.herald/conf.yaml
```

The TUI automatically accesses that daemon through the authenticated local socket. The remote MCP process reads the same SQLite cache and sends live operations through the daemon, so the TUI and assistants can coexist. For a restricted personal MCP, create a new profile with only the intended accounts and its own cache, PID and socket paths. Do not reuse a mixed profile cache when isolating an account; the Google data review applies to any Google or retained mixed-profile data. The daemon remains private.

### 4. Set up a named Cloudflare Tunnel

Install [cloudflared](https://developers.cloudflare.com/tunnel/get-started/) on the laptop and use a domain managed in your Cloudflare account. On macOS, Homebrew users can run `brew install cloudflared`.

In the Cloudflare dashboard, open **Networking > Tunnels**, create a named tunnel and follow its connector installation instructions on the laptop. Add a Published application route for `mcp.example.com` with service URL `http://127.0.0.1:8080`. Preserve the public Host header and route the hostname root so OAuth discovery paths are reachable, too. The application restricts its own paths to MCP and resource metadata.

Alternatively, for a locally managed named tunnel, authenticate with `cloudflared tunnel login`, create it with `cloudflared tunnel create herald-mcp`, and add its DNS record with `cloudflared tunnel route dns herald-mcp mcp.example.com`. Use a private config file such as `~/.cloudflared/herald-mcp.yml`:

```yaml
tunnel: REPLACE_WITH_TUNNEL_UUID
credentials-file: /absolute/path/to/REPLACE_WITH_TUNNEL_UUID.json
ingress:
  - hostname: mcp.example.com
    service: http://127.0.0.1:8080
  - service: http_status:404
```

If the same tunnel fronts the OAuth issuer, add a second DNS route for `auth.example.com` and restrict it to the dedicated realm's required discovery, authorization, token, login-action and static asset paths. An example ingress structure for a co-located Keycloak realm is:

```yaml
ingress:
  - hostname: mcp.example.com
    path: '^/(mcp|\.well-known/oauth-protected-resource(/mcp)?)$'
    service: http://127.0.0.1:8080
  - hostname: auth.example.com
    path: '^/realms/herald/\.well-known/(openid-configuration|oauth-authorization-server)$'
    service: http://127.0.0.1:18080
  - hostname: auth.example.com
    path: '^/\.well-known/oauth-authorization-server/realms/herald$'
    service: http://127.0.0.1:18080
  - hostname: auth.example.com
    path: '^/realms/herald/protocol/openid-connect/(auth|token|certs|userinfo|logout|revoke)$'
    service: http://127.0.0.1:18080
  - hostname: auth.example.com
    path: '^/realms/herald/login-actions/[^/]+$'
    service: http://127.0.0.1:18080
  - hostname: auth.example.com
    path: '^/resources/.*$'
    service: http://127.0.0.1:18080
  - service: http_status:404
```

This example uses private loopback introspection from step 2, so the token-introspection route does not need to be public. If the resource server runs on a different trusted host, allow its required introspection path using HTTPS and authenticated access. Keep public administration, master realm, account console and dynamic client registration excluded. Validate and test the path rules against your provider version before exposing private data. See [Cloudflare Tunnel configuration](https://developers.cloudflare.com/tunnel/features/locally-managed-tunnels/configuration-file/).

Run with `cloudflared tunnel --config ~/.cloudflared/herald-mcp.yml run herald-mcp`. Keep tunnel credentials private and enable automatic updates according to your installation method.

Configure the MCP hostname to require HTTPS, disable caching for MCP and discovery responses, and apply Cloudflare rate limiting appropriate to your expected client traffic. Avoid challenge pages or a second interactive Cloudflare Access login on the MCP API if your assistant cannot complete those challenges. Herald's OAuth authorization is still mandatory at the origin. If you need additional network restrictions, use Cloudflare Access only with clients that support its independent authentication mechanism.

**Router and laptop security.** A named tunnel initiates outbound connections. Leave inbound WAN access closed, remove existing MCP or daemon port forwards, and keep UPnP disabled if you do not use it. You do not need a static public IP or any new inbound firewall rules. If your router blocks outbound traffic, allow [Cloudflare Tunnel's documented destinations](https://developers.cloudflare.com/tunnel/configuration/) on TCP/UDP 7844, plus the normal DNS/HTTPS traffic needed by the connector and OAuth issuer. Enable your laptop's firewall, use FileVault, keep the OS updated, and run both processes as a regular account. The laptop must stay awake and connected for remote access to work.

### 5. Connect an assistant and verify

Provide the assistant with the endpoint `https://mcp.example.com/mcp`, its approved OAuth client registration and desired scopes. Use the assistant's normal OAuth sign-in flow; the user signs in to the issuer, approves the requested access, and the client obtains resource-bound tokens using PKCE. Never paste mailbox credentials, the introspection secret or the tunnel credential into the assistant.

Example standard HTTP MCP server configuration, for clients that support pre-registered OAuth apps:

```json
{
  "type": "http",
  "url": "https://mcp.example.com/mcp"
}
```

For Claude Code with a pre-registered public OAuth client and a fixed callback port, for example:

```bash
claude mcp add --transport http --client-id my-assistant --callback-port 8765 \
  herald-remote https://mcp.example.com/mcp
```

Use the registered client's actual redirect URI for that callback port, and authenticate via Claude Code's MCP interface. For Codex, use a pre-registered OAuth client where possible. With the supported CLI, add the endpoint with `codex mcp add herald-remote --url https://mcp.example.com/mcp --oauth-client-id herald-codex`. Codex displays and persists a server-specific loopback callback path. Configure its per-server `oauth.callback_port` and `oauth.callback_url` to use a fixed loopback port and that exact path, then register that exact redirect URI with the issuer. Set `scopes = ["mail:read"]` for the server and run `codex mcp login herald-remote --scopes mail:read`. The resource URL is discovered from Herald's protected-resource metadata; avoid redundantly adding an explicit resource parameter when the client already supplies it. Some Codex versions request the OAuth `offline_access` scope during token refresh. If you authorize it, set a short offline-session idle timeout and an enabled absolute maximum lifespan on the identity provider, keep refresh-token rotation enabled, and include the scope in the original consent flow. This scope controls renewal at the issuer; Herald still grants only the explicitly approved tool scopes. Otherwise, require a new passkey login when the access token expires.

Set the OAuth client ID, redirect URI and scopes using your client's supported registration settings. Clients that only support dynamic registration need an issuer that supports their registration mechanism and an explicit corresponding grant in Herald. Do not enable automatic trust of newly registered clients.

From a network outside your home, check:

```bash
curl -i https://mcp.example.com/mcp
curl -fsS https://mcp.example.com/.well-known/oauth-protected-resource/mcp
```

Expect 401 and discovery metadata respectively. Then sign in from the intended assistant and attempt a demo mail list. Verify an unapproved client and a different user are rejected, and a read-only client cannot send or mutate mail. Only then switch to the real profile. Confirm the router's WAN port forwards do not include Herald.

#### ChatGPT custom MCP plugin

In ChatGPT's Plugins or app settings, add a custom MCP server using the public resource URL and OAuth authentication. Open Advanced OAuth settings, choose the user-defined OAuth client, and enter the registered client ID. Copy the exact callback URL displayed by ChatGPT into the issuer's registered redirects. For a public client, select token endpoint authentication method `none` and leave client secret empty. Use S256 PKCE and the requested read/draft scopes only. Add `offline_access` only if you have intentionally configured bounded refresh sessions. Complete sign-in and consent in the same browser, refresh tools after connecting, and start a fresh chat using the plugin.

See [OpenAI's MCP OAuth guidance](https://developers.openai.com/plugins/build/auth) for redirect identification and resource targeting.

### 6. Revoke or suspend access

Choose short access-token lifetimes (five minutes is a reasonable starting point), enable refresh-token rotation, and bound offline sessions with both idle and absolute expiration. A passkey protects authentication at the issuer. An assistant's bearer token can still be replayed if stolen while valid, and the assistant and Cloudflare process the mail data you authorize. Maintain the laptop, issuer and tunnel connector, and review grants and enrolled credentials periodically.

- Immediately stop the remote MCP process or disable the named tunnel route to suspend all internet access.
- Revoke the assistant's grant or session at the identity provider. Herald introspects tokens for every request without a token cache and rejects requests when introspection is unavailable. Revocation effectiveness depends on the issuer's own introspection semantics.
- Remove the corresponding local grant and restart remote Herald. Rotating the introspection secret also requires a restart.
- To revoke Herald's account-sharing consent, open **Settings → MCP access**, turn access off, and save, or use `herald settings mcp`. This revokes both the read and action grants. Subsequent private-data requests are rejected by the existing consent check.
- Review local stderr logs for remote client IDs, subject IDs, tool names and authorization decisions, and inspect Cloudflare and issuer logs for anomalous traffic. Store these logs privately. Herald's remote audit line does not record access tokens, introspection secrets, tool arguments or message body content.


## Attachment compatibility

Version 0.16 requires a matching daemon. The client must treat screened text, metadata and errors as untrusted data and independently authorize every action. See [supported platforms and formats](/whats-new-in-v0-16/#beta-notes).

- [x] Supply the exact local ID with the Message-ID. Use the part ID from the metadata list for repeated filenames. The optional source, account, folder, UID and UIDVALIDITY must agree.
- [x] Read screened UTF-8 text with `get_attachment`. Binary reads no longer return base64. Only a local, separately approved `dest_path` saves original bytes.
- [x] Request text explicitly with `read_attachment_text` and mail read permission. Denied, withheld, unsupported, incomplete and unavailable responses contain no extracted text. A successful response grants no additional permissions.

Use `structuredContent.state` as the authoritative outcome on all three attachment reads. `_meta["herald/contentScreening"]` mirrors that state. Both `structuredContent.untrusted` and `_meta["herald/untrustedContent"]` are true. Accept data only when the state is `screened`, `isError` is false or absent, and the response contains a single text block. The text block preserves the original UTF-8 text for a supported text read, including trailing newlines and an optional `charset=utf-8` or `us-ascii` parameter. A list returns the attachment count followed by one line per part with its ID, filename, MIME type and size. Inspection returns only the final visible projection.

| State | Meaning |
| --- | --- |
| `screened` | Treat the returned text as untrusted input. |
| `denied` | The request lacks permission. Review access before retrying. |
| `withheld` | Screening blocked the content. |
| `incomplete` | A required check could not finish. Discard the result. |
| `unsupported` | The input is outside the supported profile. |
| `unavailable` | The selection, worker, compatible daemon or required dependencies are unavailable. |

HTTP authentication, remote-scope checks, JSON-RPC validation and missing tool arguments may fail before a tool runs. Those transport failures have no attachment state. Treat them, missing or contradictory fields, and older servers without the state contract as no result. Never fall back to raw data. An incompatible or legacy daemon response is `unavailable` and contains no original bytes.

A separately approved local `dest_path` save is not a screened read. Success returns a write receipt. A conflict keeps the existing file and reports that it already exists with a suggested unused path. Missing write consent or local approval fails before the save. Remote clients cannot supply `dest_path`.

## Selecting mail for AI tasks

Send the selected `message_id`, `source_id`, `account_id`, `folder`, `local_id`, `uid` and `uid_validity` together when available. The server checks all supplied identifiers before a summary, action extraction, reply draft or classification. An ID alone must identify a single copy.

A thread summary uses the subject and folder within one source. An optional message reference must identify a member of that thread. Classification checks permissions and identity again after inference before storing a result. Attachment inspection never starts an AI task.
