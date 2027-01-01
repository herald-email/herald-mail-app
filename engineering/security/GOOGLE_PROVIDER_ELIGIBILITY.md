# Google data and AI providers

This review for #125 compares public sources checked on 1 January 2027 UTC with Herald's clients on current `main` after [88b157b](https://github.com/herald-email/herald-mail-app/commit/88b157b). No vendor contract, tenant configuration, production deployment or Google assessment has been verified.

## Decision for the verification build

Use a profile with all sharing permissions off and no external automation for Google data until a route is approved. Use invented fixtures without Google API data to exercise unreviewed integrations. The verification profile stays on hold until a current independent decision has been recorded for each proposed processing purpose.

| Route | Decision now | What could change it |
| --- | --- | --- |
| No optional AI, background AI, MCP reads or MCP writes | Baseline for review | Verify at setup, reload, reconnect and after revocation. Ordinary mail and calendar requests still go to their providers. |
| Operator-controlled, offline inference | Candidate only | Prove that every model, embedding and tool endpoint is local, that cloud features, exports, telemetry and prompt logging are off, and that the operator controls storage, backups and access. Capture egress evidence using synthetic data. |
| Hosted, delegated, proxied or otherwise unverified inference and automation | Hold for review | Approve each exact deployment and downstream recipient against the evidence requirements below. Exclude destinations that permit incompatible reuse. |

Consent in [sharing.go](../../internal/config/sharing.go) binds to the account set and configured destinations. [Transport checks](../../internal/aipolicy/endpoint.go) constrain connections and redirects. The original consent grant depends on provider names and base URLs. The separate runtime review hold described below covers Google and mixed profiles, including retained content while the profile marker remains. Its fingerprint binds account and deployment configuration; the assessor must verify actual tenant settings, subprocessors, onward destinations and remaining storage/provenance cases. A recorded opt-in alone cannot clear a provider.

## What needs protection

Apply the [Google Workspace API user data policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy) and [OAuth policies](https://developers.google.com/identity/protocols/oauth2/policies) to source data and derivatives. Review each transfer for a prominent, user-facing feature, minimum necessary data, specific informed consent and a compatible downstream purpose.

| Entry point | Recipients and possible content |
| --- | --- |
| [Chat and tasks](../../internal/ai/factory.go) | Ollama, OpenAI-compatible endpoints or Claude. Chat, writing assistance, search context, classification and enrichment may include mail, prompts, files, contact context and previous messages. |
| [Embeddings and background tasks](../../internal/app/embeddings.go) | Ollama or OpenAI-compatible embeddings can have a different destination from chat. Review automatic indexing, contact enrichment, classification, subjects, message chunks and vectors separately. |
| [Agent](../../internal/agent/gollem.go) | Ollama-compatible service, OpenAI, Anthropic, Kimi, Fireworks or configured endpoint. Tool responses and follow-up requests can include contacts, messages, attachments, events and memory. Audit the provider for each hop, including action results. |
| [MCP](../../internal/mcpserver) and other automation | A stdio client can pass results to its own model or store them. Review the client, each tool, every downstream service and all enabled write actions. Review exports, remote SSH sessions and daemon clients independently of model credentials. |
| [Rules](../../internal/rules/engine.go) and [actions](../../internal/rules/actions.go) | Custom prompts process sender and subject data. Review notifications, webhook recipients and command execution independently. Templates and child processes can receive sender, subject, folder, domain, message ID, category and prompt output. Disable unreviewed rules even when AI and MCP are off. |
| Bring your own key, compatible servers and gateways | A key can select a different organization, product, plan, region or logging policy. Review the DNS destination, operator, upstreams, endpoint path and model. A loopback proxy can still relay to a hosted model. |

Do not permit generalized model training, advertising, resale, credit decisions or secondary uses outside the permitted purpose. Exclude ordinary human review of content. Document the exact policy basis for any exceptional access, including specific affirmative consent for the content, a narrow security or legal need, or qualifying aggregated and anonymized internal operations. Review storage limits, deletions, cache directives and exceptions individually. A universal zero-retention rule cannot be inferred from these policies, and a vendor's zero-retention label alone does not establish eligibility.

## Google requirements to check at the point of use

The [Workspace policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy) lists email productivity features such as summaries as a possible Gmail use case. Evaluate each transfer separately. Apply [Google's disclosure and consent rules](https://developers.google.com/terms/api-services-user-data-policy) before introducing a new recipient, data type or purpose.

- [ ] Show the data, recipient and purpose in the normal workflow immediately before an affirmative decision. Record what happens on refusal. Confirm any renewed consent after changes.
- [ ] Review agent and MCP invocations with the assessor. Google gives granular confirmation as an example. [MCP middleware](../../internal/mcpserver/server.go) checks the profile grant on each call and asks for local approval of actions. Reads use a shared client grant. The [agent](../../internal/app/chat_agent_config.go) rechecks the AI grant on follow-up requests. Demonstrate which calls a user actually confirms.
- [ ] For each processor and cache, check applicable Google cache limits, deletion, protection at rest and in transit, key management, and prompt injection protections for untrusted data. Document the reason for each type of human access. A reviewer with a support role still needs a permitted purpose.

On 20 December 2026 the [public notice](https://herald-mail.app/privacy/) described Limited Use, remote AI, separate embedding destinations and onward transfers by MCP clients. It did not explain that the agent can use a separate destination or that a model change can select a different storage policy. Reconcile the notice and in-app choices under #132 before enabling the affected routes.

## Routes in the reviewed build

The [AI factory](../../internal/ai/factory.go) selects task and embedding clients separately. The [agent settings](../../internal/app/chat_agent_config.go) can inherit the task provider and model or select a different one. Verify the actual request path using synthetic data, especially after a model or SDK change.

| Client | Default path or selection | Review consequence |
| --- | --- | --- |
| [Ollama](../../internal/ai/ollama.go) | `/api/generate` and `/api/chat`. Embeddings start at `/api/embeddings` and can switch to `/api/embed` on a 404. | Check the model files and cloud settings for both inference and embeddings. The Ollama agent uses the OpenAI-compatible interface. |
| [OpenAI-compatible tasks](../../internal/ai/openai.go) | `/v1/chat/completions` and `/v1/embeddings` with the default base. The [transport](../../internal/aipolicy/store.go) sets `store` to false on Chat Completions. | For OpenAI, inspect project API call logging. Confirm the separate embedding destination. A custom host can apply entirely different terms. |
| [Anthropic tasks](../../internal/ai/claude.go) and agent | `/v1/messages`. Embedding requests go to a separately selected provider. | Check the exact model, its retention designation and the separate embedding service. |
| [OpenAI-compatible agent](../../internal/agent/gollem.go) | The [Gollem v0.5.1](../../go.mod) HTTP client selects `/v1/responses` for models starting with `gpt-5` or containing `codex` or `multi-agent`. This includes Herald's [default OpenAI model](../../internal/config/config.go), `gpt-5.6-terra`. Other models normally use `/v1/chat/completions`. | Inspect `provider/openai/openai.go` and `provider/openai/responses.go` in that module. Gollem's ordinary HTTP path can omit `store`; Herald's transport now forces `store: false` on Chat Completions and Responses. Switching models can still change other retention rules under the same grant. Kimi and Fireworks also use this client with their own base URLs and terms. A Moonshot host requires Kimi contract evidence even if the provider name is not `kimi`. |

## Provider evidence

The public sources below identify possible recipients and controls. Confirm actual processing and applicable terms for each tenant. Retain the relevant versions and a private [decision record](RELEASE_REVIEW.md#recipient-decisions) per route.

| Configuration | Training, retention and exceptions | Access, onward transfers and decision |
| --- | --- | --- |
| Ollama on an operator-controlled host | The [local FAQ](https://docs.ollama.com/faq), checked 1 January 2027, says Ollama does not see prompts or data when run locally. Set `OLLAMA_NO_CLOUD=1` or `disable_ollama_cloud` in `~/.ollama/server.json`, restart the server and verify the cloud-disabled log line. | **Offline candidate only.** Confirm no upstream relay, cloud model, web search, prompt logging or telemetry export. Check administrators and backups. |
| Ollama cloud or hosted Ollama | [Ollama's terms, updated August 2026](https://ollama.com/terms) say Ollama does not use inputs or outputs to train AI models. The [privacy policy, updated March 2026](https://ollama.com/privacy) says cloud-hosted prompts and responses are processed transiently, are not stored beyond the time required to fulfill the request, and are not used for training. Usage metadata and support submissions are collected separately. | **Hold.** The privacy policy identifies cloud infrastructure and model inference providers. Obtain the actual recipients, regions, support access and deletion periods. Independently hosted servers need their own terms. |
| OpenAI API, `api.openai.com/v1` | [Services Agreement §4.2](https://openai.com/policies/services-agreement/) uses Customer Content only as necessary to provide the Services, comply with law, enforce policies and prevent abuse, and does not use it to develop or improve the Services unless the customer explicitly agrees. [API data controls](https://developers.openai.com/api/docs/guides/your-data), checked 1 January 2027, state that API data is not used to train or improve OpenAI models unless the customer opts in. Abuse monitoring logs are normally retained up to 30 days, with safety and legal exceptions. Chat Completions application-state storage depends on the `store` parameter and project logging. Responses application state defaults to 30 days unless `store` is false. Embeddings list no application state. | **Hold.** The [15 December 2026 subprocessor list](https://openai.com/policies/sub-processor-list/) includes Microsoft, CoreWeave, Oracle, Google Cloud, AWS, Cerebras, Cloudflare, TaskUs, Accenture and other support or moderation processors. Flagged samples can reach moderation providers. Verify applicable human access, including model-specific safety review exceptions, with the tenant owner. |
| Anthropic commercial API, `api.anthropic.com` | [Commercial terms §B](https://www.anthropic.com/legal/commercial-terms) say Anthropic may not train models on Customer Content from Services. Exclude [feedback and training opt-ins](https://privacy.claude.com/en/articles/7996885-how-do-you-use-personal-data-in-model-training). [Standard API retention](https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data) normally deletes inputs and outputs within 30 days, with Usage Policy, legal and agreed exceptions. Violation flags can extend this to two years for content and seven for scores. Feedback can persist five years. [Covered models](https://privacy.claude.com/en/articles/15425996-data-retention-practices-for-covered-models) require 30-day retention. | **Hold.** Verify eligibility for [API retention arrangements](https://platform.claude.com/docs/en/manage-claude/api-and-data-retention) and the applicable [processors](https://trust.anthropic.com/subprocessors), including Google Cloud, AWS, Azure, Cloudflare and support or search processors listed there. |
| Kimi agent, `api.moonshot.ai/v1` | [OpenPlatform terms §4, 30 July 2026](https://platform.kimi.ai/docs/agreement/modeluse) permit Moonshot to use Content to provide, maintain, develop, support and improve the Services, and state that Customer Content may be used for those purposes unless otherwise expressly agreed in writing. The [25 November 2026 privacy policy](https://platform.kimi.ai/docs/agreement/userprivacy) says user content is processed to provide and improve the Services, including training and optimizing models, and that the policy does not apply to processing on behalf of enterprise customers, including Kimi Open Platform. | **Exclude under these terms.** Obtain a binding amendment covering reuse, the contracting entity, human review, retention, deletion, regions and subprocessors before reassessment. Herald requires that contract evidence for any `api.moonshot.ai` destination, including a renamed OpenAI-compatible provider. |
| Fireworks agent, `api.fireworks.ai/inference/v1` | [Zero Data Retention](https://docs.fireworks.ai/guides/security_compliance/data_handling) says Fireworks does not log or store prompt or generation data for open models without explicit opt-in, and that this does not apply to Batch or to Responses when `store=True` (the default). [The 11 December 2026 ZDR note](https://fireworks.ai/blog/what-zero-data-retention-means-at-fireworks) says inference content is not used to train a general-purpose foundational model, and that FireOptimizer and speed-up training run only with opt-in or written agreement. | **Hold.** [Account controls](https://docs.fireworks.ai/accounts/data-retention) describe no routine content review, a prompt cache deleted within 24 hours, and a Saved responses restriction that rejects Responses calls missing `store: false`. Herald now sends `store: false`. Verify support access and the [processor list](https://trust.fireworks.ai/), which on 1 January 2027 listed Alibaba Cloud, AWS, Cloudflare, CoreWeave and Crusoe. |
| Other custom services, gateways, MCP clients or automation | Terms, retention and model reuse remain unknown until the operator identifies every recipient. | **Hold.** Verify subcontractors, human access, support, telemetry, deletion and onward transfers for the full chain. |

## Decisions for individual features

Check these differences before accepting a storage or training claim. A provider can operate multiple APIs with different defaults.

| Route | Evidence needed before Google data is enabled |
| --- | --- |
| OpenAI tasks, agent and embeddings | Under [OpenAI's API controls](https://developers.openai.com/api/docs/guides/your-data), omitting `store` makes Chat Completions storage depend on project logging. The Responses API defaults to 30 days of stored state unless `store` is false. Herald now forces `store: false` on both endpoints. Embeddings have no application state in the table. Verify any approved exceptions, prompt cache and file handling. Disabling stored state alone leaves abuse monitoring in scope. |
| Anthropic tasks and agent | Check the [API feature and retention arrangement](https://platform.claude.com/docs/en/manage-claude/api-and-data-retention) and whether the model is [covered](https://privacy.claude.com/en/articles/15425996-data-retention-practices-for-covered-models). Covered models require 30 days of retention and allow controlled human review. Verify whether the published safety and incident reasons meet Google's exceptions. |
| Fireworks agent | [Data Retention Controls](https://docs.fireworks.ai/accounts/data-retention) leave an account-specific prompt cache for up to 24 hours. The Responses API defaults to saving data for up to 30 days. Enforcing the Saved responses restriction rejects requests missing `store: false`. Herald now sends `store: false`. Verify the actual endpoint with a synthetic request and check that FireOptimizer and speed-up model training are off. |
| Model or organization change | Record whether a model switch, API key replacement, renamed model alias or new upstream processor alters storage or review. Reassess before enabling the new route even if Herald still recognizes the previous grant. |

## Approval record to collect per route

Keep commercial agreements and reviewed screenshots in restricted maintainer storage with retrieval dates, version identifiers and reviewer names. Recheck before submission and when terms, account plan, endpoints, model, retention controls, client or subprocessors change.

- [ ] Record the release digest, provider legal entity, product, endpoint, API version, model, deployment region, tenant controls, enabled features and permitted user purpose.
- [ ] File dated terms and amendments covering use restrictions, training, abuse monitoring, backups, retention periods, deletion, exceptions, human access, confidentiality, subprocessors and change notification.
- [ ] Trace separate chat, background, embedding, agent and tool requests with synthetic data. Verify refusal before consent, destination changes, revocation, restarts, redirects and follow-ups.
- [ ] Compare the deployed [privacy notice](https://herald-mail.app/privacy/), in-app disclosures and actual requests. Correct missing recipients or misleading claims before enabling the route.
- [ ] Resolve ambiguous transfers, human review, local inference boundaries, retention exceptions and any required technical restrictions with Google or the assigned assessor. File the written decision, review date, expiry and owner for each approved route.

## Runtime review hold (SEC-05)

A profile with Gmail OAuth or Google Calendar sources now holds optional processing until a current deployment decision exists. Mixed profiles share this conservative hold because cached history, embeddings and agent results can combine accounts. A saved profile retains its hold after Google source removal while cached or derived data may remain. Ordinary mail/calendar operations and non-Google profiles continue using their existing authorization.

The review record is separate from sharing consent. Run `herald google-data-review -config <profile>` to inspect the four purpose-specific fingerprints. Eligible means the operator has recorded an independent decision for the **entire configuration** for that purpose, including the separate task, embedding and agent recipients. A changed account, route, model, protected service-credential reference or approval command invalidates the record. The application rechecks the saved decision on requests, queued work and follow-up agent turns.

An assessor or authorized operator can retain the decision in a private evidence record and atomically place a JSON file protected by mode 0600 on Unix or a private ACL on Windows at `<profile>.google-data-review.json`. The map keys are `ai`, `background`, `mcp` and `mcp_write`. Each permitted key requires an exact fingerprint from the command, a non-empty private evidence reference, and a future RFC 3339 expiry. For example, this intentionally non-functional template shows the format:

```json
{
  "ai": {
    "fingerprint": "<reviewed fingerprint>",
    "evidence": "<private approved decision reference>",
    "expires": "<RFC3339 expiry>"
  }
}
```

A Kimi AI or background decision additionally requires `contract_evidence` referencing a binding restriction on reuse. That requirement applies when the agent provider is `kimi` or when chat, embeddings or the agent destination is an `api.moonshot.ai` host. No standard Kimi route is approved. Keep the sidecar out of source control and omit held routes. Delete or replace the record to stop subsequent requests; storage/parse errors and expired or mismatched records fail closed. Separate affirmative user consent is still required.

MCP approval evidence must cover the actual trusted attached client and its downstream services, because stdio cannot authenticate a client operator from self-reported identity. The runtime review cannot independently verify tenant-side settings or contractual evidence, including a local server's onward traffic; use the private worksheet and reassess when the external facts change. The configured service credential reference is an identity binding, never a credential value in the report. External rule webhooks and shell commands are held for Google profiles until per-action review is implemented. The hold is intentionally conservative for mixed sources. A pre-existing orphaned cache without a source or retained profile marker requires separate provenance review before use. Do not remove the marker to reuse held data.

The verification profile must contain no fabricated or synthetic approval record. Test fixtures exercise allow/deny transitions without approving a real deployment.
