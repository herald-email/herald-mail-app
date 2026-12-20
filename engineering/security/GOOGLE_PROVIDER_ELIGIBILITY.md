# Google data and AI providers

This is the maintainer review record for #125, checked against public sources on 20 December 2026 UTC. It is a release decision aid. No vendor contract, tenant configuration, production deployment or Google assessment has been verified.

## Decision for the verification build

Use a profile with all sharing permissions off and no external automation for Google data until a route is approved. Use invented fixtures without Google API data to exercise unreviewed integrations. These are release instructions, and the distinction matters because a user can still opt into configured recipients at runtime.

| Route | Decision now | What could change it |
| --- | --- | --- |
| No optional AI, background AI, MCP reads or MCP writes | Baseline for review | Verify at setup, reload, reconnect and after revocation. Ordinary mail and calendar requests still go to their providers. |
| Operator-controlled, offline inference | Candidate only | Prove that every model, embedding and tool endpoint is local, that cloud features, exports, telemetry and prompt logging are off, and that the operator controls storage, backups and access. Capture egress evidence using synthetic data. |
| Hosted, delegated, proxied or otherwise unverified inference and automation | Hold for review | Approve each exact deployment and downstream recipient against the evidence requirements below. Exclude destinations that permit incompatible reuse. |

Consent in [sharing.go](../../internal/config/sharing.go) binds to the account set and configured destinations. [Transport checks](../../internal/aipolicy/endpoint.go) constrain connections and redirects. Neither mechanism evaluates vendor contracts or enforces a Google-specific provider allowlist. If Google or the assessor requires technical exclusion, hold release until an enforceable restriction covers every affected route, including mixed inboxes, cached history and derived data. A recorded opt-in alone cannot clear a provider.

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

## Provider evidence

The table records public statements for the named products, checked on the date above. Consumer applications, hosted variants, enterprise plans, feedback features and partner-supplied models can have different terms. Every unresolved access or subprocessor question below is a release blocker for that route.

| Configuration | Training, retention and exceptions | Access, onward transfers and decision |
| --- | --- | --- |
| Ollama, default `localhost:11434` | The [Ollama FAQ](https://docs.ollama.com/faq) distinguishes local execution from cloud inference. Use local model files and set `OLLAMA_NO_CLOUD=1` on the server. Verify its effective setting and local retention. | Offline candidate only. Audit the host, reverse proxies, administrators, logs and backups. A cloud model or remote server needs a separate review even if the client talks to localhost. |
| Ollama cloud or hosted Ollama | The [FAQ](https://docs.ollama.com/faq) describes cloud processing and distinguishes content logging and training from service metadata. | Hold. Verify actual operator, service logs, support access, regional processing and all hosting and model partners. |
| OpenAI API, `api.openai.com/v1` | [API data controls](https://developers.openai.com/api/docs/guides/your-data) describe no default training, optional sharing and generally up to 30 days of abuse monitoring. Application state, images, legal/safety duties, endpoint and model exceptions can differ. | Hold. Establish who can review flagged content, the effective organization/project controls and service-specific [subprocessors](https://openai.com/policies/sub-processor-list/). Check chat, responses and embeddings independently, including storage flags and any approved retention exception. |
| Anthropic commercial API, `api.anthropic.com` | [Commercial training terms](https://privacy.claude.com/en/articles/7996885-how-do-you-use-personal-data-in-model-training) distinguish default settings, feedback and opt-ins. [API retention](https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data) normally allows up to 30 days. Policy violations can extend retention to two years for content and seven years for scores. | Hold. Verify model terms, abuse review, any separate retention agreement, feedback defaults, access and [subprocessors](https://trust.anthropic.com/subprocessors). |
| Kimi, `api.moonshot.ai/v1` | [Model use agreement](https://platform.kimi.ai/docs/agreement/modeluse) allows improvement and training under its standard terms. | Exclude under these terms. Require binding restrictions on reuse and evidence for deletion timelines, human review, regions and subprocessors before reassessment. |
| Fireworks, `api.fireworks.ai/inference/v1` | [Data handling](https://docs.fireworks.ai/guides/security_compliance/data_handling) describes default zero retention for applicable open-model inference. Opt-ins, Batch and stored Responses have different behavior. [Enterprise statements](https://fireworks.ai/solutions/for-enterprise) address training. | Hold. Confirm plan, model, API path, tool and logging options, human access and all subprocessors through the [trust center](https://trust.fireworks.ai/). |
| Other custom services, model gateways, MCP clients or automation | Unknown until reviewed, including customer-hosted systems and services compatible with the named APIs. | Hold. Obtain evidence for the full chain, including human access, telemetry, retention, deletion, training, support and subcontractors. |

## Decisions for individual features

Use this matrix with the product-specific terms above. Record each configuration using the [recipient worksheet](RELEASE_REVIEW.md#recipient-decisions). The same key or hostname can serve several products with different controls.

| Route | Evidence needed before Google data is enabled | Current recommendation |
| --- | --- | --- |
| Local model and embeddings | Local model files, effective cloud-disable setting, no upstream proxy or prompt exports, and controlled logs and backups. Check the [Ollama cloud settings](https://docs.ollama.com/faq#how-do-i-disable-ollamas-cloud-features). | Candidate for an offline test |
| OpenAI chat and embeddings | Review each [endpoint's retention](https://developers.openai.com/api/docs/guides/your-data), project sharing flags, any abuse-review exception and applicable [subprocessors](https://openai.com/policies/sub-processor-list/). | Hold pending tenant evidence |
| Anthropic chat and agent | Check [commercial retention](https://privacy.claude.com/en/articles/7996866-how-long-do-you-store-my-organization-s-data), feedback opt-ins, moderation and [subprocessors](https://trust.anthropic.com/subprocessors). | Hold pending contract and feature evidence |
| Kimi agent | Obtain binding restrictions on content reuse that replace the [standard terms](https://platform.kimi.ai/docs/agreement/modeluse). | Excluded under standard terms |
| Fireworks agent | Check storage flags, model ownership, opt-ins and [Batch and Responses exceptions](https://docs.fireworks.ai/guides/security_compliance/data_handling). | Hold pending model and route evidence |
| Gateways, hosted Ollama, bring-your-own-key and client automation | Document every recipient including model partners, regions, retention, human access and rules that forward content. | Hold pending complete chain |

The [Workspace policy](https://developers.google.com/workspace/workspace-api-user-data-developer-policy) restricts reuse for model improvement and limits human access. An API key, a commercial plan or a user-selected provider alone cannot establish compatibility. Reassess changes to any downstream recipient, even when the configured base URL stays the same.

## Approval record to collect per route

Keep commercial agreements and reviewed screenshots in restricted maintainer storage with retrieval dates, version identifiers and reviewer names. Recheck before submission and when terms, account plan, endpoints, model, retention controls, client or subprocessors change.

- [ ] Record the release digest, provider legal entity, product, endpoint, API version, model, deployment region, tenant controls, enabled features and permitted user purpose.
- [ ] File dated terms and amendments covering use restrictions, training, abuse monitoring, backups, retention periods, deletion, exceptions, human access, confidentiality, subprocessors and change notification.
- [ ] Trace separate chat, background, embedding, agent and tool requests with synthetic data. Verify refusal before consent, destination changes, revocation, restarts, redirects and follow-ups.
- [ ] Compare the deployed [privacy notice](https://herald-mail.app/privacy/), in-app disclosures and actual requests. Correct missing recipients or misleading claims before enabling the route.
- [ ] Resolve ambiguous transfers, human review, local inference boundaries, retention exceptions and any required technical restrictions with Google or the assigned assessor. File the written decision, review date, expiry and owner for each approved route.
