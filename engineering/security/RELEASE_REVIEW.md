# Herald release evidence worksheet

Copy this file into restricted release records. Keep the tracked template empty. Use evidence references, dates and reviewer roles here. Keep client credentials, authorization codes, private addresses, raw provider traffic and original fixtures out of the packet.

## Build and host

Bind the evidence to the exact release. A local rehearsal or a successful synthetic run leaves the deployment decision open.

| Record | Evidence to attach | State |
| --- | --- | --- |
| Application | Version, commit, CI run, signature check, platform and archive SHA-256 | Pending |
| Synthetic checks | Both operating systems, matching commit, clean tree and 35 distinct passing checks | Pending |
| Executables | Four release manifests and the digest of the installed CLI shown in the video | Pending |
| Storage | Dated category results from `herald storage-check -config <profile>` on each host with a deployed profile, plus observations for external backups and exports | Pending |
| Recovery | First launch, interrupted upgrade, restart and rollback with disposable data | Pending |
| Storage decision | Assessor's written position on OS volume protection, exceptions, owner and expiry | Pending |
| Public text | Published privacy notice, docs, consent text and the actual build reviewed together | Pending |

Download both original `security-tests` ZIPs from the same successful Actions run. Supply the full commit ID from the release checkout, with Linux first and macOS second.

```sh
python3 -B scripts/verify_ci_evidence.py "$(git rev-parse HEAD)" \
  security-tests-ubuntu-latest.zip security-tests-macos-latest.zip
```

The offline check compares the commit, toolchain, runner targets, clean checkout and synthetic flags, all 35 results and both race and FTS5 success markers. Compare the reported ZIP hashes with the Actions digests and retain the summary with the run URL. The ZIPs alone cannot authenticate their origin or establish deployment volume protection.

Each `security-release-<os>-<arch>` artifact contains a separate record of the archive and its three executables. The package step checks each embedded revision, clean build state, target, CGO, command path and Go version. Build from a standalone clean checkout if a nested worktree reports the parent revision. Compare the installed executable digest with the corresponding entry under `binary_sha256`.

## Google authorization

Use a dedicated test account with invented messages and calendar events. The [scope rationale](GOOGLE_VERIFICATION_READINESS.md#scope-and-consent-evidence) gives the full identifiers. Record the requested, granted and enabled services separately, including when a user declines.

| Case | Expected behavior | Evidence |
| --- | --- | --- |
| Gmail only | Identity and Gmail modification scopes. Read, archive and restore a test message. | Pending |
| Calendar only | Identity, calendar list read and event scopes. Select a calendar, then create, edit and remove an attendee-free event. | Pending |
| Both | Only the union of those scopes. Demonstrate both workflows. | Pending |
| Partial grant or cancellation | Incomplete setup stays unsaved. Verify previously configured accounts still work and retry with a smaller selection. | Pending |
| Unpair and disconnect | Retain the linked service, remove the last service, confirm grant cleanup and reconnect after restart. | Pending |

- [ ] Compare the production Desktop client, project, branding, consent screen and submitted scopes with the configuration in use.
- [ ] Record the [English demonstration](GOOGLE_VERIFICATION_VIDEO.md) and verify reviewer access privately.
- [ ] Confirm the assessment scope, applicable renewal date and provider decisions in writing.

## Recipient decisions

Create one private row per endpoint, tenant, model and purpose, including background tasks, automation and downstream clients. Start from the [provider matrix](GOOGLE_PROVIDER_ELIGIBILITY.md). Keep sharing off for the verification profile until the route is cleared.

| Decision field | Record |
| --- | --- |
| Purpose, accounts and minimum data, including derivatives | Pending |
| Operator, deployment region, endpoint, product, model and feature flags | Pending |
| Contract version, training and reuse, feedback and logging controls | Pending |
| Retention, deletion, backups, exceptions and human access | Pending |
| Subprocessors, subprocessors' regions and onward transfers | Pending |
| Synthetic consent, revocation and destination-change results | Pending |
| Reviewer, policy basis, decision, date and review trigger | Hold |

## Historical fixture disposition

The current-tree scan and the original material need separate decisions. The credential owner should record a private case reference and completion date. Keep the historical text, customer details, paths and credential material out of GitHub.

- [ ] Confirm the synthetic replacement still renders and passes decoded MIME validation and the redacted corpus scan.
- [ ] Determine provenance from the owner and issuer records. Never try the candidate against a service.
- [ ] If real or uncertain, have the issuer revoke or rotate the credential, confirm replacement and review relevant access records. If synthetic, document the evidence supporting that conclusion.
- [ ] Review retained copies, backups and distributed artifacts. Coordinate any history rewrite with repository owners separately.
- [ ] Close the case only after owner confirmation. Publish only a minimal disposition.
