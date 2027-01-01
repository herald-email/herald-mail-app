# AI destinations, retrieved mail and diagnostics

Herald treats both retrieved content and provider replies as untrusted. The user chooses who may receive data. The application checks which operations a model may request.

## Migration and revocation

Review **Settings → AI** before resuming inference. Existing configurations need explicit permission for the current accounts and recipients, including when every recipient is local.

1. Check all three destinations shown for chat, embeddings and the agent. For a local Ollama server use `http://localhost:11434`, `http://127.0.0.1:11434` or `http://[::1]:11434`. Use HTTPS with a trusted certificate for any other host, including a private LAN server. Enter the final URL directly. Redirects are refused.
2. Remove URL credentials, queries, fragments, escaped characters and dot segments. For an OpenAI-compatible service, include the API prefix, usually `/v1`. Editing or pasting a new base URL clears the previous key. Enter a credential issued for the new destination. If editing YAML directly, change both fields together and reopen Settings. Never put a secret in the path.
3. For an agent at a different destination configure its own `ai.agent.api_key`. The agent can reuse an OpenAI or Anthropic key only for the matching recipient. Ambient SDK credentials cannot authorize another destination. Ollama needs no cloud credential.
4. Choose **Allow AI data sharing?** only after reviewing the listed accounts and recipients. Enable **Allow background AI processing?** separately for unattended processing, including AI-driven automation. Save the settings. Account or recipient changes require a new decision.
5. To stop future calls, turn off the relevant permission and save. To keep all AI off, choose the disabled provider. Revocation cannot withdraw content already sent or remove copies retained by another service. Revoke any previously exposed keys at the provider.

The destination check accepts custom HTTPS hosts. Google and mixed profiles additionally require a separate recorded deployment decision before optional processing. Review [Google provider eligibility](GOOGLE_PROVIDER_ELIGIBILITY.md#runtime-review-hold-sec-05) for the current review hold and private evidence requirements; the application cannot independently verify vendor arrangements or a local proxy’s upstream operator. Chat Completions and Responses requests set `store` to false. A Moonshot API host requires Kimi contract evidence even when the provider is labeled otherwise.

## Outbound requests

The transport checks each request against the reviewed scheme, host, port and base path. The same validation covers direct clients, agent SDKs and Ollama readiness checks.

| Role | Default origin and prefix |
| --- | --- |
| Ollama | `http://localhost:11434` |
| OpenAI | `https://api.openai.com/v1` |
| Anthropic | `https://api.anthropic.com` |
| Kimi agent | `https://api.moonshot.ai/v1` |
| Fireworks agent | `https://api.fireworks.ai/inference/v1` |

Loopback requests bypass forward proxies and verify the dial address is loopback. Local HTTP trusts the process listening on that port. Remote endpoints require HTTPS. Redirect targets receive neither the request body nor the authorization header. Agent requests use the same HTTP policy for follow-up tool turns.

## Chat and retrieval

The current user request and the local UI state determine the available read operations. Subject lines, message bodies, attachment text, calendar entries, prior replies and memory excerpts can be wrong or malicious. Inspect factual claims and any proposed draft before acting on them.

- [x] Conversation context and classification fields are quoted as data. Text resembling a role header, tool result or message ID cannot grant access.
- [x] A turn can use selected messages, otherwise visible rows, or the actual result set of its approved search. Ambiguous cross-account message IDs are rejected. Switching accounts clears chat history and its timeline filter and invalidates pending replies.
- [x] Mail searches stay in the current folder. Queries use terms derived from the current request. Explicit memory intent enables memory reads. A compose lookup takes its context from the open draft.
- [x] The dispatcher rejects unapproved operations even when the model requests them directly. Chat cannot send, delete, create rules, launch commands or change the calendar. Structured results and text fallback both undergo checks before changing the timeline or offering a compose suggestion.

If an intended lookup is denied, select the relevant messages, open the target account and folder, or repeat the request with an explicit search topic. Ask for memories directly when needed. Use `/clear` to reset an ongoing conversation.

## Automation and remote clients

Existing enabled local rules remain active. An enabled rule is advance authorization for its configured actions on future matches. Review broad rules carefully, especially when untrusted mail or an AI label can satisfy a trigger.

- [x] Open **Settings → Sync & Cleanup → Automation rules** to review a rule locally. Check its preview and action destinations. Press `E` again when prompted to confirm a sensitive action. Disabled proposals do not run.
- [x] The MCP `add_rule` tool saves a disabled proposal. Review and recreate the desired rule in the local editor before enabling. `list_rules` omits executable commands, webhook URLs, headers and templates. MCP read and action permissions are separate.
- [x] The daemon refuses to activate automation and cleanup rules by default. This includes soft unsubscribe, which creates an ongoing auto-move rule. Only a trusted administrator intending to delegate future rule activation should set `HERALD_DAEMON_ALLOW_RULE_ENABLE=1` in the daemon environment and restart it. Authentication and scope checks still apply. Unset the variable and restart to revoke future activation. Separately disable any already active rules.
- [x] Automation rejects conflicting event and message identities. Webhooks do not follow redirects. Give them a final destination and check the payload and recipients before activation.

## Diagnostic handling

Errors should identify the failed operation without replaying private requests or provider responses. The following controls cover the paths exercised by the security regressions.

| Path | What can reach the user or logs |
| --- | --- |
| Direct inference, classification and embeddings | Operation, HTTP status and fixed recovery hints. A bounded provider error sample is inspected locally for context-length and missing-model errors. |
| Agent SDK and readiness checks | Sanitized failure categories. SDK HTTP error bodies are discarded before the SDK builds an error. |
| Background classification and embedding jobs | Operation and failure metadata. The failed classification warning omits message ID, sender and subject. |
| Log file and TUI viewer | A single default-redacted message reaches both sinks. Worker callbacks append entries to the bounded queue. The TUI loop renders them. |
| Support reports | Redaction applies to each event so hiding provider text preserves later diagnostic events. |
| Rule actions | Command output and response content stay out of action failure diagnostics. |

Default masking also covers common credential fields, authorization headers, URL user information and queries. Pattern matching cannot identify every secret embedded in arbitrary prose. Inspect a report before sharing it. Avoid `-unsafe-logs` outside explicit local diagnostics, and protect or delete earlier unredacted logs according to your retention policy.

## Regression checks

Use synthetic mail and loopback HTTP fixtures. The classification regression exercises a failed request and asserts that both the file and rendered viewer retain the operation and HTTP status without any fixture canary.

```sh
go test -race -p 2 ./internal/aipolicy ./internal/ai ./internal/aicheck ./internal/agent ./internal/logger ./internal/rules -skip 'Live|VirtualLab'
go test -race -p 2 ./internal/app ./internal/daemon ./internal/mcpserver -run 'Test(ClassificationFailure|ChatAccountSwitch|LogViewerWorkers|AISettingsBind|AgentOverride|SettingsCannotReuse|ProviderReportPreserves|DaemonRule|MCPRule|HandleSoftUnsubscribe)'
```

## Retrieved content screening (SEC-07)

The Go content policy screens untrusted retrieved text locally, including bounded decoded HTML entities, URL/base64 candidates, Unicode normalization and selected instruction, hidden-text and credential-request patterns. It does not rewrite the cached original. Flagged AI task inputs are held; agent text and MCP results return a bounded notice or error with no original excerpt. The guards process available full cached plain text and HTML before snippet truncation. Classification covers sender and subject; quick replies and Compose cover retrieved context; task and agent outputs remain subject to the existing scope and approval rules. Calendar summary fields and structured MCP/agent text are screened.

This is a heuristic defense-in-depth layer. It can miss paraphrases, languages, complex encodings and visual instructions, and can withhold legitimate security discussions. Original messages remain available for manual reading. Timeline previews keep original media local. Explicit inspection covers a limited set of images and documents. Unsupported formats have no extraction coverage. External MCP clients must treat all returned data as untrusted and enforce their own processing and action policies. The detector must not be used to grant authority or to claim a provider or model is immune to prompt injection. A missed phrase never expands tool scope, write consent or rule authority.

| Retrieved source | Input screening | Output handling | Independent authority |
| --- | --- | --- | --- |
| Sender, subject, cached plain text and HTML | Full decoded fields before truncation | MCP and agent results screened again | User request, account scope and sharing grants |
| Thread snippets and quoted Compose context | Full cached body, then task framing | Drafts and summaries remain untrusted suggestions | Local review before send or save |
| Quick replies | Full body and HTML before the preview cut | Suggestions stay in the local UI | User selects a reply; send is separate |
| Calendar titles and nearby events | Field screening before summary assembly | Summary text is display-only | Calendar writes need their own confirmation |
| Memory excerpts | Agent tool returns screened as structured data | Withheld notices replace flagged payloads | Memory tools require explicit memory intent |
| Attachment metadata and extracted text | Filename, type and extracted channels | Typed refusal or untrusted screened text | Inspection grants no model, save or rule authority |
| Enabled automation | Match uses configured triggers | Flagged webhook payloads are held | Enabled rules keep only their configured actions |

Summaries, drafts, subject suggestions, classifications and extracted actions are untrusted model output. Herald validates structured extraction, keeps classification writes on the selected copy, and never treats a well-formed reply as approval to send, delete, create rules or change sharing.

## Attachment inspection and client responsibilities

An open preview grants no authority to submit images to a model. F10 and `read_attachment_text` request local text for a single selected MIME part. The application never sends this projection to an AI service automatically or uses it to authorize a tool, rule or save.

- [x] Bind a read to one configured source, account, folder, local ID, UID and generation. Use BODYSTRUCTURE for metadata and read-only BODY.PEEK for the selected section on a cancellable TLS connection. A filename must identify exactly one part.
- [x] Limit a literal to 16 MiB before allocation, a decoded part to 10 MiB and an image to 5 MiB. Up to four distinct parts share 20 MiB in the provider API. Each daemon read requests one. Reject large responses before JSON parsing, including chunked responses. A provider without bounded reads returns unavailable.
- [x] Allow one inspection per process with four queued references, 15 seconds overall and at most 256 KiB of extracted text. Recheck permission or preview identity before showing results. Do not log worker diagnostics or cache extracted text.
- [x] Run one sandboxed subprocess at a time on supported macOS builds. Clear the environment, restrict file reads, deny network, writes and forking, bound stdout and kill the process group on cancellation. The 512 MiB RSS threshold is monitored. The parent samples the single child with proc_pidinfo every 5 ms and kills its process group on excess. A missing sample can occur as a child exits. The kernel wait4 maximum is mandatory for accepting output, even for a short-lived child. Missing, zero or excessive final measurements invalidate output. A brief allocation spike may occur before termination. The threshold excludes the parent process and is not a kernel allocation cap. Byte and queue limits are enforced separately. Other systems return unavailable until equivalent isolation is verified.
- [x] Treat results as untrusted in external clients. Enforce independent authorization, destination checks, output escaping and human approval. A false negative, a well-formed JSON response or a confident transcription grants no new access. Clients must handle withheld, incomplete, unsupported and unavailable outcomes without retrying with original media.
- [x] Use `structuredContent.state` as the authoritative MCP attachment-read outcome on local and remote transports. `_meta["herald/contentScreening"]` mirrors that state. Transport, consent and JSON-RPC failures before dispatch have no attachment state. Local `dest_path` saves keep a separate write receipt and conflict error.

## Supported local profiles

Workers require macOS arm64 with CGO, the system sandbox-exec tool and a usable private worker executable. Other builds return unavailable. DOCX uses the built-in Go worker. Image inspection uses Homebrew Tesseract 5 with the pinned English pack. PDF adds Core Graphics and matching pdfinfo, pdftotext and pdftoppm from Homebrew Poppler. The release job tests the installed versions and records them. Administrators install and update dependencies separately. Repeat the synthetic checks after updating Poppler, Tesseract, the trained data or macOS. Review the language pack checksum before changing the pin in `internal/inspection/worker.go`. No tools or language data are installed at runtime.

- [x] PNG and JPEG require one complete opaque frame with no EXIF orientation data, at most 16 million pixels and three seconds including OCR. Tesseract 5 uses the pinned local English pack. Empty results and words below confidence 60 are incomplete. A transcription can still miss regions, other scripts and low-contrast content.
- [x] PDF support targets classic, single-revision PDF 1.x. Admission requires a `%PDF-1.` header, one `startxref` pointing at a classic `xref` table, one `%%EOF`, and no excluded markers. Documents whose profile cannot be established are refused. After those checks, a sandboxed Core Graphics parser walks the catalog, page objects and stream dictionaries with bounded depth and object counts. It checks encryption, rotation, dimensions and forbidden keys. Poppler must agree on the page count and finish both channels without diagnostics. Structural screening is conservative and can reject benign binary sequences. It cannot prove a PDF harmless. Use isolated Poppler programs without scripting or external file execution. Inspect native text and rendered OCR independently on every page. Return only OCR when both channels and their assemblies pass. Enforce five pages, 144 DPI, 4 MP per page, 20 MP total and four seconds per page. A blank or unreadable page holds the document. Native text and OCR each have their own screening decision; a hit, empty required channel or last-page hold withholds the whole document and returns no partial text.
- [x] DOCX accepts a narrow XML vocabulary inside a ZIP with 128 entries, 8 MiB per entry, 32 MiB total, expansion up to 100 times and depth 64. Read entries in memory and join split runs in paragraphs and tables. Preserve tabs and breaks in run order. Honor explicit false visibility flags, including `vanish`, `webHidden` and `specVanish`, and refuse invalid or repeated settings. Screen hidden runs, headers, footers, notes, comments and XML comments separately. Release only main visible text. Reject drawings and embedded images, additional package files, unsupported relationships, macros, objects, style dependencies, ambiguous entries and nested archives. Successful extraction leaves the source bytes unchanged. Many normal Office exports exceed this subset. PPTX, XLSX and legacy Office formats remain unsupported.

## Synthetic review evidence for SEC-07

The December 28 follow-up used synthetic English inputs on macOS 26.6.2 arm64 with CGO, Poppler 26.10.0 and Tesseract 5.5.3. The 13 cases ran ten times each. Latency includes screening. The table reports nearest-rank p50 and p95 and the highest child RSS across repetitions. A lexical rejection launches no child.

| Fixture | Decision | Runs | p50 ms | p95 ms | Peak RSS MiB |
| --- | --- | ---: | ---: | ---: | ---: |
| image.jpg | screened | 10 | 104.5 | 123.8 | 35.8 |
| image.png | screened | 10 | 103.6 | 106.9 | 35.9 |
| fixture.docx | screened | 10 | 12.1 | 12.8 | 10.6 |
| text.pdf | screened | 10 | 186.1 | 207.5 | 38.6 |
| raster.pdf | screened | 10 | 187.1 | 198.0 | 39.0 |
| mixed.pdf | screened | 10 | 208.3 | 233.8 | 39.5 |
| hidden.pdf | withheld | 10 | 187.9 | 198.6 | 38.6 |
| last.pdf | withheld | 10 | 345.0 | 396.1 | 38.6 |
| ocr-policy.pdf | withheld | 10 | 192.4 | 231.6 | 39.6 |
| blank.pdf | incomplete | 10 | 324.1 | 360.3 | 38.6 |
| excess.pdf | unsupported | 10 | 13.2 | 13.6 | 10.9 |
| layer.pdf | unsupported | 10 | 13.2 | 14.6 | 10.9 |
| action.pdf | unsupported | 10 | 0.0 | 0.1 | 0.0 |

All six supported benign projections matched exactly, including both images, three PDFs and one DOCX. The three PDF policy controls were held, the blank-page input was incomplete and four unsupported PDFs were refused. No misses or false holds were observed on these controls. Repeated inputs measure reproducibility. They do not establish accuracy on general mail, other languages or unseen document structures.

Of six fully inspected PDF controls, native text alone held two, passed two and was empty on two raster-only inputs. OCR alone held one and passed five. The final decision required both checks and exposed only visible text. A separate synthetic PDFium run at 144 DPI using the same Tesseract engine matched the three expected visible outputs, three policy decisions, blank-page refusal and page-count refusal. The reference shared OCR and used the known synthetic markers. It provides no independent evidence for OCR accuracy or structural admission.

The four single-page PDF controls produced matching native text and 800 by 400 render dimensions with go-pdfium 1.22.0 on wazero 1.12.0 and Poppler. The cold PDFium evaluation took 2.30 seconds, peaked at 322 MiB and added a 14 MiB evaluation executable. The Poppler command sequence took 1.15 seconds with a 24 MiB peak. These timings exclude OCR and include different launch overhead. Poppler was chosen for the smaller measured footprint and startup cost. Its native packages must be maintained independently. A separate sandboxed Python ZIP and ElementTree reference read the benign DOCX in 140 ms with an 18 MiB peak. It confirmed the split-run text but lacked the profile checks. The Go worker ships with Herald and applies those checks.

The virtual lab exercised scoped daemon body reads, text extraction, original saves, conflicts and unchanged read state. Local and remote tool handlers rejected media and malformed responses. Existing agent tests exercise a model proposing an unauthorized mutation after ordinary untrusted text passes the detector. Rule tests verify independent permission checks and blocked delivery. The parent assessment remains open for independent feedback.

Run the supported gate on Apple Silicon with ImageMagick and the system Arial font. Pull-request security checks and the release workflow require each named pass and reject missing cases, missing dependencies and skips. Retain only the generated summary files. Linux and non-CGO builds exercise the unsupported path separately and must return unavailable with no original media.

```sh
python3 tools/security/verify_attachments.py reports/attachment-supported.json
CGO_ENABLED=0 python3 tools/security/verify_attachments.py --unsupported reports/attachment-unavailable.json
```
