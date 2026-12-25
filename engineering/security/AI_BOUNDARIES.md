# AI destinations, retrieved mail and diagnostics

Herald treats both retrieved content and provider replies as untrusted. The user chooses who may receive data. The application checks which operations a model may request.

## Migration and revocation

Review **Settings → AI** before resuming inference. Existing configurations need explicit permission for the current accounts and recipients, including when every recipient is local.

1. Check all three destinations shown for chat, embeddings and the agent. For a local Ollama server use `http://localhost:11434`, `http://127.0.0.1:11434` or `http://[::1]:11434`. Use HTTPS with a trusted certificate for any other host, including a private LAN server. Enter the final URL directly. Redirects are refused.
2. Remove URL credentials, queries, fragments, escaped characters and dot segments. For an OpenAI-compatible service, include the API prefix, usually `/v1`. Editing or pasting a new base URL clears the previous key. Enter a credential issued for the new destination. If editing YAML directly, change both fields together and reopen Settings. Never put a secret in the path.
3. For an agent at a different destination configure its own `ai.agent.api_key`. The agent can reuse an OpenAI or Anthropic key only for the matching recipient. Ambient SDK credentials cannot authorize another destination. Ollama needs no cloud credential.
4. Choose **Allow AI data sharing?** only after reviewing the listed accounts and recipients. Enable **Allow background AI processing?** separately for unattended processing, including AI-driven automation. Save the settings. Account or recipient changes require a new decision.
5. To stop future calls, turn off the relevant permission and save. To keep all AI off, choose the disabled provider. Revocation cannot withdraw content already sent or remove copies retained by another service. Revoke any previously exposed keys at the provider.

The destination check accepts custom HTTPS hosts. Google and mixed profiles additionally require a separate recorded deployment decision before optional processing. Review [Google provider eligibility](GOOGLE_PROVIDER_ELIGIBILITY.md#runtime-review-hold-sec-05) for the current review hold and private evidence requirements; the application cannot independently verify vendor arrangements or a local proxy’s upstream operator.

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

This is a heuristic defense-in-depth layer. It can miss paraphrases, languages, complex encodings and visual instructions, and can withhold legitimate security discussions. Original messages remain available for manual reading. Image descriptions instruct the model to treat image text as untrusted; independent OCR and complete attachment modality detection are outstanding. External MCP clients must treat all returned data as untrusted and enforce their own processing and action policies. The detector must not be used to grant authority or to claim a provider or model is immune to prompt injection.
