# Customer Identity & Lifecycle — Design

## 1. Capability and ownership
Give Sales, Marketing and other teams a consistent way to identify organizations and use their latest recorded stage revision without knowing either CRM. The PBC owns approved identity links, execution of lifecycle policy, the last recorded marketing stage revision and operational decisions. It is not a CRM, customer master, generic sync or orchestration platform.

**Architecture:** Go modular monolith, typed canonical domain, two fake adapters behind a common port, PostgreSQL inbox/intent/audit/outbox, one explicit processor. Single configured Salesforce organization–HubSpot portal pair. In production reuse Fusion's shared orchestration, registry and event backbone. PostgreSQL owns local workflow state and transactions; a broker such as Kafka complements it as event transport, not as a replacement. See [architecture decisions](docs/design/architecture-decisions.md).

| Fact | Authority and rationale |
|---|---|
| Organization name/domain/industry; managed person profile and sales affiliation | Salesforce / Sales owns managed commercial records. |
| Deal identity, association/outcome; sales qualification | Salesforce / Sales records transactions and qualification. |
| Lead capture, marketing qualification/engagement, pre-customer and advocacy observations | HubSpot / Marketing manages campaigns and manual lifecycle overrides. |
| Signed contract / completed purchase | Responsible contract owner / billing (future). |
| Approved links and last confirmed projection | PBC executes policy; Sales/Marketing business and data stewards approve semantics and links. |

No last-write-wins: identity or relevant mapping conflict blocks. Industry divergence reporting is design-only; the PBC never overwrites either profile. Provisional exercise policy: current eligible won deal permits marketing-stage promotion of an approved linked company. Production requires Sales and Marketing owner approval of eligibility, stage semantics and automation. A won deal is not signature or payment evidence.

## 2. Business language and canonical schema
| Term | Meaning |
|---|---|
| Organization / Account | Business entity / managed commercial relationship (not synonyms). Assume one B2B account per organization. |
| Person / Affiliation | Individual / relationship with an organization. |
| Prospect / Lead | Potential relationship / expression of interest requiring qualification, not necessarily a CRM record. |
| Qualified | Meets explicit marketing or sales criteria; preserve the context. |
| Deal / won deal | Potential or completed transaction / Sales-recorded success. |
| Signed contract / completed purchase | Signed agreement / transaction completed under responsible function's rules. |
| Customer / lifecycle stage / advocate | Classification under named policy / relationship progression / customer who recommends or supports the business. Sales may require signature, Marketing may count a paid trial; neither is universal. |

See [glossary](CONTEXT.md). Canonical model v1 (IDs/references are PBC-owned UUIDs; ? = optional; UTC instants RFC 3339):

| Entity | Attributes |
|---|---|
| Organization | id, name:string, primaryDomain:Domain?, industry:IndustryCode?, kind: business / individual (nullable) |
| Person; Affiliation | id, givenName:string?, familyName:string?, email:string?; personId, organizationId, primary:bool? (many affiliations) |
| Lead | id, personId?, organizationId?, capturedAt:Instant?, status: captured / under_review / converted / closed (nullable) |
| Deal | id, organizationId, title:string?, outcome: open / won / lost, kind: new_business / renewal / non_commercial (nullable) |
| QualificationAssessment | subject reference, context: marketing / sales, result: qualified / not_qualified, assessedAt:Instant? |
| CommercialEvidence | organizationId, kind: deal_won / contract_signed / purchase_completed, related UUID?, occurredAt:Instant? |
| LifecycleAssessment | subject reference, stage: prospect / qualified / evaluating / customer / advocate (nullable for verified input), policyId:string, policyVersion:int, assessedAt:Instant |

Industry is an approved neutral taxonomy. Missing/unmapped values are not valid enum defaults. Confirmed slice projection only contains customer/advocate; absent row is no confirmed assessment, not unset. Only Organization, Deal, won evidence and organization projection run; other entities design-only.

### Vendor mappings (both directions)
| Salesforce → canonical | Reverse / loss |
|---|---|
| Account.Id, Name, Website, Industry, IsPersonAccount → private link, name, domain, industry, kind | Resolve link for read, no writes; website loses scheme/path, inverse industry if unique. |
| Contact.Id, FirstName, LastName, Email, AccountId → Person + Affiliation | Resolve IDs/fields; no writes; one AccountId cannot represent multiple affiliations. |
| Opportunity.Id, AccountId, Name, IsClosed/IsWon, Type → Deal | Resolve IDs/title; false/false=open, true/true=won, true/false=lost, inconsistent/missing=error; fixture Type maps deal kind. Reverse stage depends on approved metadata; no stage writes. |
| Lead fields/status/conversion refs → future Lead | Configured status and conversion; free-text company ambiguous; no writes. |

| HubSpot → canonical | Reverse / loss |
|---|---|
| Company.id, name, domain, industry → private link and observed profile | Resolve for read; no profile writes; shared domains and industry metadata ambiguous. |
| Contact fields/associations → Person + Affiliation | Resolve links/approved roles; no writes. |
| Deal fields/associations/pipeline/dealstage → observed Deal | Configured pipeline and unique association; no writes. |
| Company/Contact lifecycle: subscriber/lead→prospect; marketingqualifiedlead/salesqualifiedlead→qualified; opportunity→evaluating; customer→customer; evangelist→advocate | First two lossy, qualification claims distinct. Only Company customer→customer writes; never clear/downgrade. Verified empty=unset; Other outside policy, unknown/omitted blocks. |
| Form submission / custom property → Lead interest / private extension | No lossless reverse; unrelated extension stays private. |

Full mappings incl. exact fields, enum and evidence caveats: [mapping appendix](docs/design/canonical-model-and-mapping.md). Fixture-only values; validate tenant metadata and ordering before enabling production. Both adapters translate canonical read queries to native lookups and results back; target serializes canonical promotion. No native payload in core. PBC owner/business stewards approve new semantics; consumers review compatibility. Add optional fields compatibly; breaking types/enums/meaning require version, migration/deprecation and contract tests. Policy version separate from schema. Keep extensions private, namespaced, minimal; promote only on agreed neutral meaning and shared need.

## 3. Contracts and owned data
Consumer (e.g. Customer Success) GET /v1/organizations/{organizationId}/lifecycle returns stage, revision, policy {id,version}, basis {type:deal_won, dealId}, stageConfirmedAt; invalid UUID=400, absent assessment=404. Snapshot fields describe the observation that established this stage revision, not fresh CRM or financial truth. Same-stage observations are audited, not snapshot changes. The implemented CLI demonstrates the same canonical contract; HTTP is design-only. No public CRUD.

- Consume **DealOutcomeChanged v1**: eventId, schemaVersion, occurredAt, dealId, organizationId, previousOutcome?, outcome. Explicit fixture open→won initiates current-state reconciliation, not proof of historical ordering.
- Publish **OrganizationLifecycleChanged v1**: eventId, schemaVersion, occurredAt, causationId, organizationId, previousStage (null on first observation), currentStage, revision, policy {id,version}, basis {type:deal_won, dealId}, reason:policy_reconciliation, stageConfirmedAt. First confirmed stage or change only; preserve basis/time on same-stage confirmation. Evidence is eligibility, not proof of advocacy or vendor-write causation. Committed outbox inspected in demo; production delivery at least once after broker ack, stable event ID and stage revision allow snapshot consumer dedup/gap recovery.
- PostgreSQL stores scoped approved links, immutable canonical inbox/retries/dispositions, frozen intent, observed projection, append-only-by-app audit and outbox. No full CRM/raw payload replication, credentials or unneeded PII; vendor identifiers/checkpoints private.

## 4. Workflow and failure handling
1. Accept stable source key/event in one transaction; same content dedups, differing content conflicts. Explicit synthetic open→won; other triggers out of scope. Reread Sales deal/organization: eligible iff canonical outcome=won, org kind=business, deal kind=new_business. Missing classification blocks; known ineligible before dispatch skips. No exact historical transition claim.
2. Approved scoped link authorizes mutation (seed one approved fixture). Missing/stale/conflicting link blocks. Exact normalized DNS host (lowercase, remove trailing dot/one www., parse host) finds candidates only: zero unresolved, multiple ambiguous, even one approval_required. No auto-link/create/merge/rebind; steward approval and revision history needed.
3. Read target: lower/verified unset→customer; preserve customer/advocate; unknown/Other/omitted or regression from prior confirmed projection blocks. One direct Company property patch only; portal automation may propagate to Contacts, so real enablement requires sandbox/writer review.
4. Before possible dispatch, persist exact target/link revision, policy, desired stage and attempt. Persist credible terminal-completion evidence separately before finalization. After timeout/crash, read ORIGINAL target first then recheck Sales/link. Only terminal-known attempt + satisfied observed stage + still eligible/valid can confirm once. The demo applied-then-timeout fake models a completed request whose response was lost. Unknown completion stays reconciliation_required even if target looks satisfied; no blind repeat, downgrade or redirect. Block new mutations until safe settlement (terminal evidence plus valid observation, or definitive no effect) or authorized reconciliation. Reread cannot prove causation or exclude in-flight effects.
5. PostgreSQL session advisory lock on pinned direct connection enforces one mutator/recovery; reject concurrent process, abort on loss (never finalize using a replacement session). Vendor call outside DB transaction. Commit assessment, inbox completion, audit and outbox atomically. No remote atomicity, exactly-once calls, historical order, live freshness or external fencing guarantee.
6. Bounded retry (3 attempts, backoff/jitter/hints) for definite transient failure; uncertain write requires verification, not retry of mutation. Permanent/exhausted ordinary failures dead-letter; unresolved effects remain actionable. Completed delivery dedups. Production replay requires remediation; once dispatched reconcile original effect before any changed target/operation.

Production: manage Salesforce daily entitlement (quota-specific 403 vs auth), HubSpot 429/search limits/indexing delays; defer account budgets, not retry storms. Stable scoped ingress identity independent of opaque CDC cursor; production quarantine and contiguous checkpoint, reconcile retention gaps. Demo malformed ingress is rejected with safe diagnostic. Audit/status by event or org, redacted logs. App append-only audit is not tamper-proof; production adds owners, alerts on unresolved/oldest pending/outbox lag, write pause, IAM, tracing and protected audit. Full [contracts and operations](docs/design/contracts-and-operations.md).

## 5. Alternatives and evolution
| Option | Gain / loss / when preferable |
|---|---|
| Point-to-point improvement | Fast for stable isolated flow; vendor coupling and duplicated policy. Choose if no reusable capability needed. |
| iPaaS (MuleSoft, Workato) | Standard connectors/workflow speed; risk scattered semantics. Use as governed execution layer when standard transformations dominate. |
| Fine-grained microservices | Independent scale/deploy/ownership; distributed complexity. Split only for measured constraints. |
| PBC modular monolith (chosen) | Business boundary, neutral contracts, isolated mapping and policy; costs governance/owner agreement. |

Billing can consume canonical snapshots; as source add adapter and separate ContractSigned/PurchaseCompleted evidence with approved links. New customer definitions need versioned approved policy and stream, not vendor-specific fields or rewrite. Lifecycle event is not payment evidence or billing command.

At 100× vendor quotas/search likely constrain first. Measure peak rate, linked/unlinked mix, calls/item, account budget/headroom, hot orgs, oldest pending/drain time. More workers cannot raise vendor limits. Apply dedup, backpressure, tune PostgreSQL/indexes/retention; scale shared workers by org when justified, assign checkpoint/retry/sequence ownership. No throughput promise without workload data.

**Runnable scope:** one closed-won promotion with fake adapters, approved link and blocking candidates, typed mapping, PostgreSQL inbox/frozen intent/assessment/audit/outbox, bounded retry and uncertain-write recovery, canonical CLI read, decisive tests including PostgreSQL rollback and lock loss. HTTP GET, dispatcher, generic replay CLI, broad mappings/profile sync, CDC/telemetry, auth, UI and deployment are design-only/out of scope. See [implementation scope and acceptance criteria](docs/development/implementation-plan.md); README states actual built/stubbed/cut items and AI use.
