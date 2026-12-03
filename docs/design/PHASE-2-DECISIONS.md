# Architecture decision log — revised after independent review

Approved design, not an implementation. Source: DoiT Lead Integration Engineer take-home PDF (Part A design, Part B thin runnable closed-won slice, Part C short README; 4–6 focused hours). Original design commit 82677b9d8bc82cc81b164c4e1f8ae64beb9d32ac received independent Luna XHigh and Sol High document reviews. This revision addresses the agreed findings; it is not a claim that reviewers have re-approved or code has passed tests.

## Agreed decisions (supersedes earlier working decisions)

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
| Persistence | PostgreSQL from day one (supersedes SQLite); local reproducible DB, optional Neon. Direct non-pooled connection for session lock. |
| Execution | One explicitly invoked mutator/recovery path enforced by session advisory lock on dedicated direct connection; no remote call in local DB transaction. Do not finalize on a replacement session after loss; lock is not external fencing. |
| Durable processing | Accept canonical inbox once; freeze exact approved link/revision, policy and desired change before any possible remote write. Persist credible terminal completion separately before finalization; recovery reads original target first. Unknown completion remains reconciliation_required even if desired stage is observed; ineligible or unresolved after dispatch likewise blocks. No skip, downgrade or redirected write; block new mutations until safe settlement or authorized resolution. |
| Transactions | Atomic local assessment, inbox completion, audit and any outbox event; no remote atomicity/exactly-once/attribution guarantees. |
| Events | Canonical DealOutcomeChanged notification; OrganizationLifecycleChanged on first confirmed state or stage change with policy ID/version, deal_won basis, reason policy_reconciliation, observation time and revision. Same-stage observation audit only; preserve revision-specific basis/stageConfirmedAt, no snapshot change/event. |
| Consumption | Canonical CLI read/outbox inspection mandatory; minimal HTTP GET designed, optional implementation. No CRUD or external broker/dispatcher; committed outbox not delivery proof. Production ack/consumer dedup/gap semantics documented. |
| Operations | Bounded retry definite transient failure, immutable-by-app audit/log/status, explicit unresolved effects. Controlled general replay, quota management, CDC, OTel, alerting, IAM and protected audit design-only. |
| Implementation | Go modular monolith, common narrow typed organization-reader port and capability-specific adapters, fake fixtures. PDF-minimum test cases + decisive uncertainty, actual PG rollback/recovery and two-session lock-loss checks. No broad reverse CRUD, lead/contact sync, production infrastructure. |

## Review findings disposition

| Theme (Luna L / Sol S finding) | Resolution |
|---|---|
| Identity proof L1/S2; tenant scope S5 | Approved link only, deterministic candidate search and approval_required/ambiguous exception, configured pair and scoped uniqueness. |
| Transition ordering L2/S3; eligibility L13 | Explicit fixture open→won initiates current-state reconciliation; do not claim transition identity. Noneligible input documented, missing flags distinct, production approval. |
| Uncertain write and redirected replay L3/L8/S9 | Durable frozen intent before dispatch, separately persist terminal completion evidence, recover exact target first, recheck Sales/link; unknown or unresolved effect remains reconciliation_required, no blind retry/redirect. |
| Single processor L4/S4 | Pinned direct PostgreSQL session advisory lock; reject second processor, fail closed on loss, external fencing not promised. |
| Authority and semantics L5/S1/L11/S7 | Provisional policy approval, last observed projection, stale/override handling, consistent policy object, deal_won eligibility basis vs reason/observed stage, immutable basis/stageConfirmedAt per revision, Lead.status nullable. |
| Vendor-specific effects/config L6/L12/S6 | Fixture-only values, distinguish Other/omitted/unset/custom, validate metadata/order and portal writers/contact sync before production. |
| Ingress/checkpoints L7 | Atomic stable scoped ingress identity/payload; demo safe malformed rejection. Production durable quarantine, concrete per-record CDC identity and contiguous checkpoint after all record IDs disposed; replay cursor not dedup ID. Live gate. |
| Scope L9/L17/S8 | Minimum plan; common narrow reader, design-only entity/mappings, optional HTTP, no publisher or general replay CLI, required decisive test cases. |
| Outbox L10 | Committed row CLI inspection, no pretend ack. Production broker ack and stable ID, snapshot-consumer gap handling, separate transition-specific contracts. |
| Quota and ops L14/L15 | Both vendor account budgets, defer account-wide quota, status and unresolved effect; production owner/freshness/backlog and write-pause procedures. |
| Scale L16/S10 | Workload/call mix and per-account quotas before workers, linked/unlinked and backlog drain metrics, assign platform responsibilities; no throughput promise. |

## Follow-up review disposition (69a81d3)

Sol High scored 84/100 and Luna XHigh 83/100, both conditional Go for the fake-only reduced take-home. No live enablement or code verification implied. Final clarifications:

- Sol snapshot metadata: stageConfirmedAt and basis are immutable per stage revision; same-stage audit only; no new event or silent snapshot change.
- Sol eligibility: explicit fixture-native source classifications map to canonical kinds and are checked by core; no hidden fixture ID gate.
- Luna uncertain completion: terminal request execution is distinct from observed stage. Known applied-then-response-lost fake explicitly reports terminal completion; marker is persisted before finalization. Unknown completion retains guard despite observed customer; real timeout gives no such guarantee.
- Luna scope: original PDF Part A requires API design, Part B requires typed adapters, one flow, matching, idempotency, happy/duplicate/conflict/retry and observability; it does not mandate an HTTP endpoint or Industry conflict. CLI canonical consumption + ambiguity conflict satisfies this slice. Industry reporting and CDC quarantine are design-only.
- Both test concerns: real PostgreSQL aborted finalization must preserve intent/evidence and roll back assessment/success audit/outbox/inbox completion, then recover without second patch; two-session lock test plus closed-session finalization failure required. Full OS-process restart not claimed.
- Production-only remaining gates: validate actual CDC dedup key including multi-record deliveries; reconcile genuinely outstanding requests with credible completion evidence or authorized resolution; portal-specific metadata/automation and business approval. No production claim.

Detailed authoritative contracts: [DESIGN.md](../../DESIGN.md), [CONTEXT.md](../../CONTEXT.md), [mapping](PHASE-2-MAPPING.md), [contracts and operations](CONTRACTS-OPERATIONS.md). [Implementation plan](IMPLEMENTATION-PLAN.md) defines runnable minimum; detailed production behavior is not extra build scope. Actual README must disclose built/stubbed/cut and AI use.
