# Security regression and release checks

Run these checks from the repository root with synthetic data. Keep raw findings, examples, production settings and account details out of public workflows. See the [verification checklist](GOOGLE_VERIFICATION_READINESS.md) for external evidence.

## Required checks

The reusable [security workflow](../../.github/workflows/security.yml) runs on pull requests, main, nightly and release builds. A failure in any required job blocks packaging in the release workflow. Use the same release tag and commit for binaries, reports and review.

- [x] Run `tools/security/regression.sh` on macOS and Linux with CGO enabled. It uses temporary logs, a fresh synthetic key and explicit acceptance of unverified fixture storage. Run the storage and cache tests again with `-tags sqlite_fts5`. Include virtual mail, SSH, MCP, concurrency, authorization, provider, migration and deletion tests. The same script validates the committed mail corpus for synthetic addresses, hosts and decoded fixture content.
- [x] On Apple Silicon, run `python3 tools/security/verify_attachments.py` so skipped or missing attachment cases cannot count as success. On Linux and CGO-disabled builds, run the `--unsupported` form and confirm extraction returns unavailable with no original media.
- [x] Run `python3 tools/security/check-docs.py` and review the user-facing text whenever sharing or storage changes. Manually compare the published site with the tagged documentation after deployment.
- [x] Check the current tree with Gitleaks 8.30.1 using `gitleaks dir . --redact=100`. Treat any match as a private investigation. Quarantine the fixture, replace sensitive content, review the original source privately and arrange rotation with the credential owner when needed. Scan history separately after any disclosure. Never contact an endpoint to try a candidate credential.
- [x] Run `govulncheck ./...` with v1.11.0. A reachable advisory or scanner failure blocks the job. Review package and module matches separately and record the affected build, reachability and next review. Recheck the vulnerability database at release time.
- [x] Run gosec v2.30.0 on macOS. The stored baseline identifies existing alerts by rule, severity and a digest of path and surrounding code. A new instance, changed site, parsing failure or incomplete scan blocks the job. Retire digests as alerts disappear.
- [ ] On each release target, verify the toolchain in each packaged executable and smoke-test the primary CLI, SSH and MCP before approving distribution. Retain the CI summaries with the release record before the 30-day artifact expiry. Keep build flags, private test output and credential material out of these records.

## Static review and exceptions

The baseline records debt for comparison. A baseline match does not establish that a site is safe. Run the following in a private checkout, outside a synced directory, and review the JSON locally. Review every change in counts and location before updating the baseline.

```sh
umask 077
scan_dir="$(mktemp -d)"
gosec -quiet -no-fail -fmt=json -out="$scan_dir/gosec.json" ./...
python3 tools/security/check-gosec.py "$scan_dir/gosec.json"
python3 tools/security/check-gosec.py "$scan_dir/gosec.json" --propose > "$scan_dir/proposal.json"
```

| Area | Review requirement |
| --- | --- |
| Mail TLS | Verify IMAP and SMTP before password resolution. Test system trust, imported loopback Bridge certificates, rejected rotations, missing STARTTLS, remote providers and non-Bridge loopback setups. |
| Network and calendar | Inspect destination guards, port handling and the redirect limit. Allow same HTTPS origin including effective port, plus the standard-port Apple discovery host and numeric sharded CalDAV hosts. Loopback HTTP is for same-origin tests. |
| Paths and commands | Confirm that the operator controls the path, that private file checks still apply and that a requester cannot choose the local MCP reviewer. Use synthetic fixtures for subprocess tests. |
| SQL construction | Verify account identifiers and other data remain bound parameters. Review generated fragments and allowlisted table names independently. |
| Other warnings | Review error handling, integer conversions, bounds, redaction, legacy hashing and permissions. Existing scanner ratings remain separate from confirmed issues. |

A maintainer must record the owner, affected build, evidence, compensating controls, review date and a follow-up identifier for each accepted exception. Re-evaluate at the next release or earlier when the code, dependency, tool or threat model changes. A credential disclosure, confirmed unresolved high-impact defect, failed authorization regression or missing mandatory verification blocks release regardless of baseline status. Restrict protected-branch workflow and baseline changes to maintainer review.

## December 2026 baseline review

The December 20 review started at `ff5fce2` with 111 locations, including one outside the 110-entry baseline. The first pass through `e191216` removed 19 recorded fingerprints and the additional layout alert. The follow-up retired the seven remaining high fingerprints. The review at `27ff7fe` left 84 locations. The medium review at `605080f` retired 20 more. The low review retired 21, leaving 43 with no new fingerprints. Run the checks again on the exact release commit.

| Rating or area | Disposition and owner |
| --- | --- |
| 12 high integer conversions | Cache and IMAP preserve protocol widths and reject out-of-range stored values. Image transformations clamp channels and preserve seeded visual output. Keep the boundary and pixel tests. |
| 2 high file handling alerts | Memory enumeration uses a scoped filesystem. Theme replacement publishes validated bytes atomically with owner-only permissions. Layout reads also enforce their original size limit on the opened file. |
| 4 high G101 false positives | Configuration and Settings maintainers annotated only the keyring service name and the Fastmail, iCloud and Yahoo password placeholders. These four constants contain display text. Recheck the literals when presets or store naming change. See #127. |
| 2 high G402 warnings | Mail transport maintainers removed both verification bypasses. Check [Bridge certificate migration](../../docs/src/content/docs/custom-imap.md#proton-mail-bridge-trust), credential ordering, and all SMTP submission paths at each release. See #33. |
| 1 high G704 warning | Calendar maintainers validate the initial request and every redirect against the configured origin, using the validated URL directly. Recheck the Apple exception, header allowlist and request replay on any routing change. See #138. |
| 17 medium file and permission alerts | Compose requires selected bytes, vault and memory operations stay rooted, the editor has a private directory, and the fixture loader rejects linked files. Check daemon records, profile permissions, onboarding and log creation on every supported OS. |
| 3 medium process alerts | Notification text is passed as data, with a constant AppleScript program and an explicit Linux option terminator. The external editor remains operator-selected. Three G204 annotations cover those invocations. Check the command arguments whenever these paths change. |
| 21 low unchecked errors | Mail, daemon and CLI maintainers should check failed classification saves, HTTP requests and response delivery, PID cleanup, cache closure and log rotation. Four sites explicitly discard a probe body or acknowledged mutation response. A connection cleanup failure must never trigger a second send. |
| 34 remaining medium and nine low warnings | Keep existing fingerprints active under #33. Repeat the checks below after changes to callers, inputs or permissions. |

To audit the annotations, compare a private `gosec -nosec -quiet -no-fail -fmt=json ./...` scan with the ordinary run. With gosec v2.30.0 on macOS, the difference must be exactly the four G101 constants and three G204 invocations above. No TLS, calendar, SQL or file warning is suppressed.

The MCP dependency update targets [GO-2026-6911](https://pkg.go.dev/vuln/GO-2026-6911). The previous module-only match cleared on `mcp-go` v1.10.0. Repeat dependency checks whenever versions or imports change. Attach the [release worksheet](RELEASE_REVIEW.md), including the separate credential-owner decision for #137, to the private release record.

## Medium findings retained for change detection

The 34 remaining locations matched the earlier snapshot exactly. The review found no input crossing the reported boundary under the documented operating assumptions. Revisit these conclusions if a new caller can choose a path, command or SQL fragment.

| Count | Assumption to verify | Evidence to repeat |
| --- | --- | --- |
| 15 SQL | Table names and contact ordering come from fixed choices. Generated clauses contain predicates and placeholders. Values are bound separately. | Cache query binding, scope, account purge, search and FTS5 tests. Include punctuation in account, folder and message values. |
| 10 process | Six browser calls use fixed platform programs and separate URL arguments. Operators choose the password helper, approval program and rule command. Printing uses the app helper. | Check scheme selection and argument boundaries, password resolution timing, reviewer stdin, rule environment data and print helper flags. Message content must never select a program. |
| 9 file | Users select the keymap, attachment and profile. Credential record identifiers are validated. Cache and export creation is exclusive. Device metadata comes from the OS. | Verify picker selection, configuration and sharing reloads, encrypted token references, collision refusal and storage probes. Keep the operator-controlled directories private. |

## Low findings retained for change detection

Eight G104 alerts cover secondary cleanup errors and one G602 alert covers a clamped color index. Retain these fingerprints for the next release review under #33. Recheck the outcome observed by the caller before changing how a cleanup error is handled.

| Count and owner | Behavior to preserve | Checks to repeat |
| --- | --- | --- |
| 2 AI policy | A rejected request stays blocked and a withheld response stays empty even if closing the body fails. | Recipient, host and path checks. Never return sensitive transport diagnostics on denial. |
| 3 profile and daemon records | Failed writes of encrypted tokens, PID records and daemon tokens return the write failure. A close failure cannot turn it into success. | Token storage, private record validation, migration and restart. Never replace an existing credential after a failed write. |
| 2 daemon sockets | Closing a successful probe does not authorize removing the socket. A permission failure during setup returns an error and no listener. | Start a second daemon against a live private socket and confirm the first remains reachable. |
| 1 MCP | A status probe uses the authenticated HTTP status. Discarding its body cannot grant access to a tool. | Probe and reconnect with separate profiles. Verify the endpoint still authorizes each request. |
| 1 color picker | The conversion clamps integers to 0 through 255 before indexing. | Exercise all 256 colors, band boundaries and both integer extremes with `TestXterm256ToRGBBounds`. |

## Transport and cancellation checks

Use local controlled services to test these boundaries without a real mailbox. Both successful and failed outcomes must leave the UI and cache consistent.

- [x] Use `HERALD_DISABLE_APPLE_CONTACTS=1` for standalone mail labs, including any SSH server. Go tests enforce it through the synthetic environment. On macOS a disposable profile alone still shares system Contacts. Use test doubles to check the enabled path.
- [x] Run `go test -race ./internal/bridgetls ./internal/config ./internal/cli ./internal/imap ./internal/smtp` against synthetic certificates. Check that a previous profile can import and rotate its certificate before connecting. Keep system trust for remote hosts.
- [x] CalDAV discovery permits `caldav.icloud.com` and hosts matching `p<digits>-caldav.icloud.com` on HTTPS port 443. Authenticated discovery stops after ten redirects. CRUD requests never follow redirects.
- [x] RFC 8058 uses one user-initiated HTTPS POST with public destination checks, a ten-second timeout and no redirect following. Only 2xx responses indicate success. Ordinary links without a one-click request retain their browser action.
- [x] Loopback OAuth and image preview servers bound header reads to five seconds. Expiration of a partial request leaves the normal interactive sign-in window intact.
