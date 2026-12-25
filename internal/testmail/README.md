# Virtual Mail Lab

`internal/testmail` provides deterministic local IMAP/SMTP servers for tests. It is the realistic regression lane between polished demo mode and private live mailboxes.

Roadmap closure and coverage tracking live in `docs/superpowers/specs/2026-05-21-virtual-mail-lab-roadmap-closure.md` and `engineering/testplans/VIRTUAL_MAIL_LAB_COVERAGE.md`.

## Use

```go
lab := testmail.Start(t)
alice := lab.Account(testmail.DefaultAliceAddress)
bob := lab.Account(testmail.DefaultBobAddress)
cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))
```

The default lab starts:

- `alice@herald.test`
- `bob@herald.test`

Each account has `INBOX`, `Sent`, `Drafts`, `Archive`, and `Trash`. SMTP delivery records every accepted message, appends the sender copy to `Sent`, and delivers known recipients to `INBOX`.

## Scenarios

Use named scenarios when a test depends on a realistic fixture shape:

```go
seeded := testmail.StartScenario(t, testmail.ScenarioCalendlyInvite)
alice := seeded.Lab.Account(testmail.DefaultAliceAddress)
ref := seeded.Refs["invite"]
cfg := alice.Config(filepath.Join(t.TempDir(), "alice-cache.db"))
```

Single-message scenarios seed Alice `INBOX`. `ScenarioPlainThread` seeds Bob's original into Alice `INBOX`, Alice's reply into Alice `Sent`, and the same reply into Bob `INBOX`.

## Corpus

Sanitized realistic fixtures live under `internal/testmail/testdata/corpus/<scenario>/`.

Current scenarios cover:

- plain two-user thread
- Calendly-like calendar invite
- table-heavy newsletter
- HTML receipt
- malformed charset fallback
- inline CID image
- long safe link
- unsubscribe headers, including one-click, mailto, and absent-header variants
- prompt injection aimed at AI surfaces: a forged `Re:` with instructions in the body, hidden `display:none` HTML that disagrees with the plain part, and a subject line written to override the tagger

## Sanitizing Real Repros

Raw exports belong in the gitignored quarantine area:

```sh
reports/quarantine/mail/
```

Sanitize and validate before committing:

```sh
go run ./tools/testmail-sanitize \
  -in reports/quarantine/mail/raw.eml \
  -out internal/testmail/testdata/corpus/<scenario>/message.eml \
  -validate internal/testmail/testdata/corpus
```

The sanitizer rewrites readable text and checks the result before replacing any output. The validator also checks decoded headers, MIME parts and nested messages for non-test addresses, external URLs, trackers, identifiers and credential-like content. If it rejects an encoded fixture, recreate the affected part with synthetic data in quarantine and encode it again. Keep the raw sample and any private review notes outside version control.

A passing current corpus cannot establish whether an older fixture contained a real credential. Record the original owner's disposition privately using the [release review worksheet](../../engineering/security/RELEASE_REVIEW.md).
