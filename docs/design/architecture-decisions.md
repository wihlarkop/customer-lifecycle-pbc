# Architecture decisions

The Customer Identity & Lifecycle PBC implements one closed-won integration slice with synthetic CRM adapters. The decisions below establish the business boundary, correctness guarantees, and technology choices for that slice. Production behavior and live enablement are separate.

## Key decisions

| Decision | Outcome |
|---|---|
| Capability | Customer Identity & Lifecycle, approved identity links + last workflow-observed marketing lifecycle projection; not universal CRM/customer truth or platform. |
| Slice | One explicit open→won notification triggers **current-state reconciliation**; source fixture Account.IsPersonAccount and Opportunity.Type map canonical organization/deal kinds; business + new_business + won + valid association/scope is eligible. No historical ordering proof. Other transitions/snapshots design-only. |
| Ownership | Sales owns managed profile/Industry, sales qualification and deal outcome. Marketing owns capture, qualification, engagement, lifecycle/advocacy/manual overrides. PBC executes approved policy/projection, not general profile sync. |
| Policy | Provisional exercise policy customer-lifecycle v1; Sales and Marketing business owners must approve production eligibility/semantics/automation. Won deal, signed contract, completed purchase distinct. |
| Identity | Approved active scoped cross-reference only authorizes mutation; deterministic exact normalized domain finds candidates, never auto-links even one. Seed approved link in happy fixture. No creation/merge/rebind. Business stewards approve/revoke revisions; unresolved intent pins original target. |
| Tenant | One configured Salesforce organization and HubSpot portal pair; private scope key; no multi-tenant auth/routing in runnable slice. |
| Organization/account | One managed B2B commercial account per org in slice, no person accounts, multi-account design future. Canonical UUIDs; external IDs private. |
| Lifecycle | Coarse prospect, qualified, evaluating, customer, advocate; verified unset distinct from omitted/unknown; Other outside policy. Promote lower/unset to customer only; customer/advocate observed without mutation; regression blocks. Eligibility evidence separate from observed stage/causation. |
| Conflicts | Field ownership; unrelated Industry divergence design-only. Identity/unknown mapping blocks; no overwrite or last-write-wins. |
| Persistence | PostgreSQL for identity, current projection, durable processing, and transactional outbox; reproducible local database, optional direct Neon connection. A broker is complementary event transport, not a replacement for these local transactions. |
| Execution | One explicitly invoked mutator/recovery path enforced by session advisory lock on dedicated direct connection; no remote call in local DB transaction. Do not finalize on a replacement session after loss; lock is not external fencing. |
| Durable processing | Accept canonical inbox once; freeze exact approved link/revision, policy and desired change before any possible remote write. Persist credible terminal completion separately before finalization; recovery reads original target first. Unknown completion remains reconciliation_required even if desired stage is observed; ineligible or unresolved after dispatch likewise blocks. No skip, downgrade or redirected write; block new mutations until safe settlement or authorized resolution. |
| Transactions | Atomic local assessment, inbox completion, audit and any outbox event; no remote atomicity/exactly-once/attribution guarantees. |
| Events | Canonical DealOutcomeChanged notification; OrganizationLifecycleChanged on first confirmed state or stage change with policy ID/version, deal_won basis, reason policy_reconciliation, observation time and revision. Same-stage observation audit only; preserve revision-specific basis/stageConfirmedAt, no snapshot change/event. |
| Consumption | Canonical CLI read/outbox inspection mandatory; HTTP GET designed but not implemented. No CRUD or external broker/dispatcher; committed outbox not delivery proof. Production ack/consumer dedup/gap semantics documented. |
| Operations | Bounded retry definite transient failure, immutable-by-app audit/log/status, explicit unresolved effects. Controlled general replay, quota management, CDC, OTel, alerting, IAM and protected audit design-only. |
| Implementation | Go modular monolith, common narrow typed organization-reader port and capability-specific adapters, fake fixtures. PDF-minimum test cases + decisive uncertainty, actual PG rollback/recovery and two-session lock-loss checks. No broad reverse CRUD, lead/contact sync, production infrastructure. |

## Why these choices?

- **Capability, not generic sync:** shared business vocabulary and explicit field ownership are more important than making vendor databases identical.
- **Ports and adapters:** vendor-specific representations stay at the integration boundary. A new connector must satisfy the relevant typed contracts, establish scoped identity links, validate mappings, and pass contract tests. New business concepts require approved semantics; the slice does not dynamically route multiple vendor pairs.
- **PostgreSQL and outbox:** the identity link, inbox, intent, latest assessment, audit and outbox need durable local constraints and transactions. A shared event backbone (Kafka or another broker) can transport canonical events after commit; it cannot make an external CRM call atomic with PostgreSQL. A dedicated broker or workflow engine is not needed to demonstrate this slice.
- **Fail closed on uncertainty:** a unique domain candidate is not proof of identity, an omitted property is not an empty property, and observing the desired stage is not proof that an outstanding request has completed. Prefer an actionable blocked state to an unsafe mutation.
- **Scope and scalability:** one scoped, cooperating mutator simplifies correctness and reproducibility. Measure vendor-call budgets, peak intake, backlog and hot organizations before introducing partitioned concurrency; use existing platform primitives rather than duplicating them.

## Before production enablement

1. Sales and Marketing approve eligibility, customer semantics, ownership, and link evidence.
2. Validate actual vendor account metadata, lifecycle ordering, automation, and permissions.
3. Establish per-record CDC delivery identity, durable quarantine/checkpoint handling, quota management, and approved reconciliation procedures.
4. Integrate the shared orchestration and event backbone, including delivery acknowledgement, consumer deduplication, alerting, tracing, and protected audit.
5. Verify live failure behavior and operating ownership in a sandbox before enabling writes.

See [main design](../../DESIGN.md), [business glossary](../../CONTEXT.md), [canonical model and vendor mapping](canonical-model-and-mapping.md), [contracts and operations](contracts-and-operations.md), and [implementation scope and acceptance](../development/implementation-plan.md). The [README](../../README.md) records implemented behavior and verified results.
