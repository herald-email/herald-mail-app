# Herald daemon access and upgrades

Herald serves its HTTP API and server-sent events (SSE) over a private Unix socket by default on macOS and Linux. Starting `herald serve` grants trusted programs running as your OS user access to the daemon. A program that can read the bearer file can exercise the daemon's mail and calendar permissions, including sending mail, saving attachments and deleting messages.

## Upgrade local installations

Stop the previous daemon using its existing service manager or foreground terminal before replacing the binary. Upgrade the daemon and all clients together, then use the same configuration file for each process. Existing `daemon.bind` and `daemon.port` entries alone no longer open a TCP port.

```sh
herald serve -config ~/.herald/conf.yaml
```

Run these checks in another terminal. The first reports the daemon PID and uptime. The second requests a real sync, so use it only when ready to contact the mailbox.

```sh
herald status -config ~/.herald/conf.yaml
herald sync -config ~/.herald/conf.yaml INBOX
```

The TUI discovers this socket automatically and can still use its direct local backend when no daemon is available. Use `herald mcp -config ~/.herald/conf.yaml` for consented automation and `herald ssh -daemon auto -config ~/.herald/conf.yaml` for a daemon-backed SSH session. Replace old `-daemon http://...` arguments with `-daemon auto`. The SSH option can also select the exact configured HTTPS URL. MCP sharing permissions and rule activation controls still apply.

Herald derives a socket name from the absolute profile path and configured source identities under `~/.herald/run/`. If the default path exceeds 103 bytes, it uses `/tmp/herald-<uid>/` with the same owner checks. The containing directory must be owned by the current user and private (0700). The socket and automatically generated adjacent `.token` file have mode 0600. A custom `daemon.socket_path` must be short enough for the platform. Paths for the socket, credential and TLS files must be absolute or start with `~/`.

For independent mail profiles, give each daemon its own configuration, cache, socket, token and `pid_file`. Each daemon uses the first configured mail source and the profile's configured calendar sources. A token grants access to the whole daemon profile. It does not create a read-only role or a separate grant per calendar. Keep different users in separate OS accounts.

## Connect existing automation

All routes, including `/v1/status`, `/v1/events` and read-only requests, require exactly one `Authorization: Bearer <token>` header. A token in the query string or a cookie cannot authenticate a request. Each SSE reconnection needs a fresh authenticated request.

Unix clients connect directly to the socket with HTTP Host `herald.local`. Set a stable socket path if an external local program needs one.

```yaml
daemon:
  socket_path: ~/.herald/run/primary.sock
```

The following status check reads the local token without putting it on the command line. Keep shell tracing disabled. Never put a bearer token in a URL, log, issue or configuration committed to source control.

```sh
socket="$HOME/.herald/run/primary.sock"
sed 's/^/Authorization: Bearer /' "$socket.token" |
  curl --fail --silent --show-error --noproxy '*' --unix-socket "$socket" \
    --header @- http://herald.local/v1/status
```

Browser requests bearing any `Origin` header, including `null`, and requests with an unexpected Host are refused. There is no browser origin allowlist. Herald clients disable proxy discovery and redirects. A missing or invalid bearer produces HTTP 401. A disallowed Host, Origin or account scope produces HTTP 403.

## Opt in to HTTPS

Use TCP only for clients that cannot use the local socket. Provision a separate private token for each daemon and a PEM TLS certificate with the bind IP in its subject alternative names. The certificate must have a matching private key on the server.

Create a fresh token in a private directory. The example refuses to overwrite an existing token.

```sh
mkdir -p -m 700 "$HOME/.herald/run"
(umask 077 && set -C && openssl rand -hex 32 > "$HOME/.herald/run/primary.token")
```

Remove any `socket_path` entry and configure the server. Provide the public certificate and token to trusted clients through a secure channel. Clients use the same address, port, token and certificate settings with local file paths. Keep `tls_key` on the server only.

```yaml
daemon:
  tcp: true
  bind: "127.0.0.1"
  port: 7272
  token_file: ~/.herald/run/primary.token
  tls_cert: ~/.herald/run/primary.crt
  tls_key: ~/.herald/run/primary.key
```

TCP requires TLS 1.2 or newer and the same bearer authentication even on loopback. Use a specific interface IP address. Wildcard binds and DNS names are rejected. A non-loopback address exposes the service to reachable peers, so restrict network access to the intended clients. The Host must match the configured IP and port. Herald verifies the certificate chain against `tls_cert` and checks the server IP. There is no plaintext fallback.

The token file must contain 32 random bytes as 64 hex digits. It and the private key must be regular files owned by the running user with no group or other permissions (0600 or 0400). Symlinks for these files are refused.

## Stop and rotate credentials

Run `herald stop -config ~/.herald/conf.yaml` on the server before changing accounts, moving a configuration or replacing a token. This checks the authenticated status response against the local PID file, then stops the daemon and its streams. If access has already been revoked, use the local service manager or interrupt the foreground process.

The daemon reads its token at startup. Deleting or replacing the file alone leaves the running daemon and existing streams active. With the daemon stopped, retire the old bearer, provision a new private file or let the Unix default create one at the next start, then restart the daemon and clients. Distribute the replacement only to approved clients.
