# Restricted-scope verification evidence

This is a working checklist for #134, reviewed 1 January 2027 UTC. Verification, assessment, an eligible production configuration and a release-specific demonstration remain unconfirmed. Keep the evidence bundle private until the owner approves the necessary disclosures.

The latest GitHub prerelease is [v0.16.1-beta.1](https://github.com/herald-email/herald-mail-app/releases/tag/v0.16.1-beta.1) from `8ce26f3`. Current `main` is ahead of that tag. On 1 January 2027 the public [homepage](https://herald-mail.app/) still advertised v0.15.2-beta.1, the published [security guide](https://docs.herald-mail.app/security-privacy/) still named v0.15.2-beta.1, and the [privacy notice](https://herald-mail.app/privacy/) was dated 20 December 2026 and still described v0.15.0-beta.1 storage language. Those published pages already mention the Google recipient-review hold. Bind any submission to one owner-selected release and update the website, docs site and Console together.

## Bind the evidence to one release

A source checkout cannot prove the OAuth client, binary, website or consent experience that reviewers will see. Use a clean release checkout and record any discrepancy before proceeding.

- [ ] Record the release version, commit, build provenance, platform, signing verification and artifact SHA-256. Compare the digest against the exact binary used in the video.
- [ ] With an authorized project owner, confirm project ID, production Desktop client ID, audience and publishing status, branding, verified domains, support address, developer contact, privacy and terms URLs. Confirm runtime overrides did not change the intended client. Keep credentials, authorization URLs, callback codes and linker flags out of evidence.
- [ ] Compare Console Data Access, submitted scopes, the actual authorization request and the English consent screen for every workflow below. Record discrepancies and fixes. Confirm no broader client, server or obsolete scope remains in the production submission.
- [ ] Check [homepage](https://herald-mail.app/), [privacy policy](https://herald-mail.app/privacy/) and [security documentation](https://docs.herald-mail.app/security-privacy/) against the deployed build and Console. The setup and security guides describe credential migration. Confirm that the deployed privacy notice and onboarding describe the same defaults for the release being submitted, including older profiles and rollback.

## Scope and consent evidence

[ScopesForSources](../../internal/oauth/oauth.go) builds the request from the [targeted Google sources](../../internal/app/oauth_wait.go). Compare the following mapping with Google's [OpenID Connect documentation](https://developers.google.com/identity/openid-connect/openid-connect), [Gmail scopes](https://developers.google.com/workspace/gmail/api/auth/scopes) and [Calendar scopes](https://developers.google.com/workspace/calendar/api/auth). All rows below describe intended behavior in this working tree.

| Exact scope | When requested | Demonstration and least privilege |
| --- | --- | --- |
| `openid` and `email` | Every Google OAuth flow | Display the connected identity and demonstrate rejection of a mismatched email. No profile, directory or People API access is needed. Google can return `https://www.googleapis.com/auth/userinfo.email` for `email`. |
| `https://www.googleapis.com/auth/gmail.modify` | Gmail API only, or combined setup | Restricted. Read a synthetic message and toggle read or archive state. Read-only access cannot perform these changes. This scope also supports drafting and sending. The broader permanent-delete mailbox scope is unnecessary. |
| `https://www.googleapis.com/auth/calendar.calendarlist.readonly` | Google Calendar only, or combined setup | Display the signed-in user's calendars and select one. Listing needs no calendar list write access. |
| `https://www.googleapis.com/auth/calendar.events` | Google Calendar only, or combined setup | Open and edit a synthetic event on a writable shared calendar, then remove that test event. Read-only and owned-calendar scopes would omit supported operations. No calendar ACL or management scope is needed. |

Only the services selected for that authorization should contribute provider scopes. Google IMAP with an app password does not use this path. Verify separate Gmail, Calendar, combined setup, adding an account, pairing, reconnecting and switching between unrelated identities.

- [x] [Grant checks](../../internal/oauth/scopes.go) reject explicit partial scope sets before saving credentials or starting validation. Missing scope in a successful token response indicates an unchanged request under [RFC 6749 section 5.1](https://datatracker.ietf.org/doc/html/rfc6749#section-5.1). Extra scopes in an existing Google grant do not enable unconfigured services.
- [ ] Record consent denial and partial consent using the release client. Verify no new service starts, saved accounts remain unchanged, and users can intentionally retry with fewer selected services. Confirm behavior against [Google's OAuth policies](https://developers.google.com/identity/protocols/oauth2/policies), including any requirement to enable separately approved functionality in a partially granted combined request.
- [ ] Record revoke, restart and reconnect, including partial unpairing while a shared identity remains connected. Confirm [project-wide revocation](https://developers.google.com/identity/protocols/oauth2/web-server#tokenrevoke) implications and propagation with a dedicated test project identity only.

## Data flow and trust boundaries

Track source data, metadata and derivatives through the enabled features. Optional processes can run on a different host, and downstream recipients can have their own storage or subprocessors.

```text
User -> operating system browser -> Google consent
     <- loopback callback (state, temporary code) -> desktop token exchange (PKCE)
Herald local backend <-> Google Gmail / Calendar APIs over TLS
     |-> credentials -> OS credential store or encrypted files
     |-> account configuration -> references, grants and pending cleanup
     |-> local SQLite + WAL -> mail, calendar, previews, FTS, contacts, vectors
     |-> generated memories, user exports, temporary files and logs
     |-> optional daemon / SSH -> authenticated client session
     |-> optional AI consent -> chat / embeddings / agent -> chosen providers
     |                       -> separate background permission for automatic work
     |-> user-configured rules -> notifications / webhooks / shell commands
     |-> optional MCP access -> attached client -> possible downstream services
     |                       -> separate write permission for mutations
     '-> disconnect -> stop local workers, scoped purge, revoke unused grants
```

- [ ] Check actual flows against [storage and sharing](GOOGLE_DATA_CONTROLS.md), [disconnect and retention](../../docs/src/content/docs/advanced/account-disconnect.md) and [provider eligibility](GOOGLE_PROVIDER_ELIGIBILITY.md). Include backups, operator access, service logs, tool calls, caches and hosted options in the review boundary.
- [ ] Resolve optional recipients, written contracts and policy disclosures. A disabled-by-default toggle or a test with synthetic content cannot establish a vendor's eligibility.
- [ ] Obtain confirmation of the applicable route from Google and the assigned assessor. [Restricted-scope guidance](https://developers.google.com/identity/protocols/oauth2/production-readiness/restricted-scope-verification) covers annual assessments where restricted data can be accessed through a third-party server. Include server-capable modes and forwarding to other providers in this discussion. Do not assume a desktop-only exception.
- [ ] Record the assessment boundary, assigned assessor, applicable CASA requirements, milestones, remediation, retesting, evidence of acceptance and renewal date. Retain any required letter of assessment and Google's final decision separately.
- [ ] Map the [Workspace security measures](https://developers.google.com/workspace/workspace-api-user-data-developer-policy) to evidence for this build. Include protection of off-host copies, token and key custody, recovery, and prompt injection controls for untrusted text and tool outputs. Distinguish the CASA requirements from the decision on periodic third-party assessment and a letter of assessment.
- [ ] For the [reviewed service routes](GOOGLE_PROVIDER_ELIGIBILITY.md), identify when a user sees each recipient and purpose. Record the user action that authorizes a read, a background operation, an agent tool call and an MCP action. Resolve with Google whether standing read grants cover the proposed use cases before enabling those routes.

## Synthetic checks and reviewer handoff

Use the [release worksheet](RELEASE_REVIEW.md) to collect the release artifacts, deployment check, scope comparisons and private approvals. With Python 3.9 or later, run `scripts/google-verification-evidence.sh [path-to-release-binary]` from the working tree with Go dependencies available and loopback listeners permitted. The optional artifact is hashed only. Tests exercise the checkout, and they use temporary fixtures with the storage preflight bypass explicitly recorded. Verify volume protection on the actual deployment separately.

- [x] The script writes an owner-only text report and JSON sidecar. It records commit, working-tree state, UTC, Go version and individual results under `reports/`. It rejects missing, skipped and failing checks. It omits raw logs, build flags, configuration, environment variables and request bodies.
- [ ] Attach a passing clean-release report covering target selection, PKCE, identity mismatch, partial consent, token migration, linked grants, restart, cache and memory cleanup, AI recipients, redirects, MCP controls, the Google review hold, Kimi host detection and `store: false` rewriting. The current script requires 41 synthetic checks. Include separate TUI, daemon, SSH and MCP smoke results and storage-preflight evidence.
- [ ] Record dated remediation and retest references privately for the relevant release. Include fixes for authorization scope selection, credential lifecycle, account-derived data, transport, protected storage, consent and provider controls. Note remaining exceptions and assign owners.
- [ ] Record the [English verification demonstration](GOOGLE_VERIFICATION_VIDEO.md) with a dedicated synthetic mailbox following [Google's video instructions](https://support.google.com/cloud/answer/13804565?hl=en). Check legibility and redact unrelated data. Have the owner verify reviewer access before sharing.
- [ ] Submit only with explicit owner authorization. Keep this checklist open until the production review and any assessment are confirmed.
