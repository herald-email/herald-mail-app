# Security regression and release checks

Run these checks from the repository root with synthetic data. Keep raw findings, examples, production settings and account details out of public workflows. See the [verification checklist](GOOGLE_VERIFICATION_READINESS.md) for external evidence.

## Required checks

The reusable [security workflow](../../.github/workflows/security.yml) runs on pull requests, main, nightly and release builds. A failure in any required job blocks packaging in the release workflow. Use the same release tag and commit for binaries, reports and review.

- [x] Run `tools/security/regression.sh` on macOS and Linux with CGO enabled. It uses temporary logs, a fresh synthetic key and explicit acceptance of unverified fixture storage. Run the storage and cache tests again with `-tags sqlite_fts5`. Include virtual mail, SSH, MCP, concurrency, authorization, provider, migration and deletion tests.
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

The December 20 review started at `ff5fce2` with 111 locations, including one outside the 110-entry baseline. The first pass through `e191216` removed 19 recorded fingerprints and the additional layout alert. The follow-up retired the seven remaining high fingerprints. The baseline now contains 84 locations with no new fingerprints. Run the checks again on the exact release commit.

| Rating or area | Disposition and owner |
| --- | --- |
| 12 high integer conversions | Cache and IMAP preserve protocol widths and reject out-of-range stored values. Image transformations clamp channels and preserve seeded visual output. Keep the boundary and pixel tests. |
| 2 high file handling alerts | Memory enumeration uses a scoped filesystem. Theme replacement publishes validated bytes atomically with owner-only permissions. Layout reads also enforce their original size limit on the opened file. |
| 4 high G101 false positives | Configuration and Settings maintainers annotated only the keyring service name and the Fastmail, iCloud and Yahoo password placeholders. These four constants contain display text. Recheck the literals when presets or store naming change. See #127. |
| 2 high G402 warnings | Mail transport maintainers removed both verification bypasses. Check [Bridge certificate migration](../../docs/src/content/docs/custom-imap.md#proton-mail-bridge-trust), credential ordering, and all SMTP submission paths at each release. See #33. |
| 1 high G704 warning | Calendar maintainers validate the initial request and every redirect against the configured origin, using the validated URL directly. Recheck the Apple exception, header allowlist and request replay on any routing change. See #138. |
| 54 medium and 30 low warnings | Continue reviewing file and process permissions, parameter binding, error propagation and bounds by changed component under #33. Keep the fingerprints active pending review. |

To audit the four local annotations, run `gosec -include=G101 -nosec -quiet -no-fail ./internal/app ./internal/config` privately. With gosec v2.30.0, disabling annotations reports exactly those four literals. The regular scan reports zero high findings. No TLS or CalDAV warning is suppressed.

The MCP dependency update targets [GO-2026-6911](https://pkg.go.dev/vuln/GO-2026-6911). The previous module-only match cleared on `mcp-go` v1.10.0. Repeat dependency checks whenever versions or imports change. Attach the [release worksheet](RELEASE_REVIEW.md), including the separate credential-owner decision for #137, to the private release record.

## Transport and cancellation checks

Use local controlled services to test these boundaries without a real mailbox. Both successful and failed outcomes must leave the UI and cache consistent.

- [x] Use `HERALD_DISABLE_APPLE_CONTACTS=1` for standalone mail labs, including any SSH server. Go tests enforce it through the synthetic environment. On macOS a disposable profile alone still shares system Contacts. Use test doubles to check the enabled path.
- [x] Run `go test -race ./internal/bridgetls ./internal/config ./internal/cli ./internal/imap ./internal/smtp` against synthetic certificates. Check that a previous profile can import and rotate its certificate before connecting. Keep system trust for remote hosts.
- [x] CalDAV discovery permits `caldav.icloud.com` and hosts matching `p<digits>-caldav.icloud.com` on HTTPS port 443. Authenticated discovery stops after ten redirects. CRUD requests never follow redirects.
- [x] RFC 8058 uses one user-initiated HTTPS POST with public destination checks, a ten-second timeout and no redirect following. Only 2xx responses indicate success. Ordinary links without a one-click request retain their browser action.
- [x] Loopback OAuth and image preview servers bound header reads to five seconds. Expiration of a partial request leaves the normal interactive sign-in window intact.
