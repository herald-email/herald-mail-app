---
title: Custom IMAP
description: Configure Herald for Proton Mail Bridge, Fastmail, iCloud, Outlook, and other IMAP providers.
---

Herald connects to mail through IMAP and sends mail through SMTP. The TUI talks to a backend interface; provider-specific details live in the config and IMAP/SMTP clients.

## Provider presets

Known presets fill IMAP and SMTP host and port values when you have not provided explicit values:

| Provider | IMAP | SMTP |
| --- | --- | --- |
| Gmail | `imap.gmail.com:993` | `smtp.gmail.com:587` |
| Proton Mail Bridge | `127.0.0.1:1143` | `127.0.0.1:1025` |
| Fastmail | `imap.fastmail.com:993` | `smtp.fastmail.com:587` |
| iCloud | `imap.mail.me.com:993` | `smtp.mail.me.com:587` |
| Outlook | `outlook.office365.com:993` | `smtp.office365.com:587` |

## Proton Mail Bridge trust

Herald verifies both IMAP and SMTP before authentication, including on localhost. Existing installations with a certificate trusted by the operating system can reconnect without changes. Older installations that accepted an unverified certificate need a one-time import.

1. In [Proton Mail Bridge settings](https://proton.me/support/comprehensive-guide-to-bridge-settings), export the TLS certificate to a private directory. Bridge can export a private key too. Keep that key private and give Herald only the public PEM certificate.
2. Run the commands below as the OS user running Herald. This works before first-run setup and does not open a mailbox or modify account credentials.
3. Choose the Proton Mail Bridge preset, or keep `vendor: protonmail` on a single-account profile. For an explicit mail source use `provider: protonmail`. Restart any running daemon or SSH server and reconnect.

```sh
herald bridge-trust -cert /path/to/bridge.pem
herald bridge-trust -check
```

The command prints a SHA-256 fingerprint. Compare it with the certificate exported directly from your Bridge. The offline check reports the default for this OS user. It does not inspect profile overrides or establish a connection.

Herald stores a private copy of the public certificate at `~/.herald/bridge-cert.pem`. Only a loopback Proton Mail Bridge can use it. Herald requires that exact certificate to be valid for local server use. Other mail providers and remote hosts continue to use system trust. Herald never accepts a certificate just because it was presented during a connection.

If Bridge regenerates its certificate, confirm the change in Bridge and export again. After checking the new public certificate, run `herald bridge-trust -cert /path/to/new.pem -replace`. An invalid import leaves the previous file in place. For rollback, repeat with the previous trusted export if Bridge has also reverted to that certificate.

For a separate profile or headless service you can set the top-level `bridge_certificate` to an absolute path pointing to one public PEM file. This overrides the user default for all local Bridge sources in that profile. Keep the file in a directory you control, without symlinks or group or public write access. A missing, expired or invalid explicit file blocks authentication. Update that file directly when rotating.

## Manual config

```yaml
credentials:
  username: "your@email.com"
  password: "your-password-or-app-password"
server:
  host: "imap.example.com"
  port: 993
smtp:
  host: "smtp.example.com"
  port: 587
```

Use provider-specific app passwords when your mail service requires them. Proton Mail users should run Proton Mail Bridge locally and use the Bridge-generated username and password.

## Cache path

Herald stores a SQLite cache path in config:

```yaml
cache:
  database_path: "~/.herald/cached/conf.db"
```

If the path is missing, Herald creates a per-config absolute cache path under `~/.herald/cached/` and writes it back to the YAML file. This prevents different account configs from sharing one database and keeps the cache usable no matter which directory Herald starts from.

## Sync behavior

Herald uses IMAP IDLE when available and falls back to polling. Cached rows can render quickly while live IMAP work continues, so startup stays usable even when a mailbox is large.
