# Customer Identity & Lifecycle — PBC design

## 1. Capability and boundaries
Give Sales, Marketing and downstream consumers a consistent identity and relationship lifecycle without forcing them to understand either CRM. This Packaged Business Capability (PBC) owns cross-system identity links, the approved lifecycle policy, its confirmed projection and the operational decisions needed to reconcile them. It is not the CRM system of record, a generic synchronization engine, a customer master-data platform or an orchestration platform.

**Architecture:** Go modular monolith; typed canonical domain, application workflow, ports/adapters, PostgreSQL, durable inbox/outbox and a read API. Salesforce and HubSpot are fake adapters for the runnable exercise. Consume relevant canonical events; perform only an authorized, targeted downstream mutation; publish a canonical state change. In production plug into Fusion's shared orchestration, registry and event backbone rather than duplicating them.

## 2. Authority and business vocabulary
| Fact | Authority |
|---|---|
| Managed organization name/domain/industry; person profile and sales affiliation | Sales / Salesforce |
| Sales qualification, deal identity/association/outcome | Sales / Salesforce |
| Marketing qualification, lead capture, engagement, pre-customer stages and advocacy | Marketing / HubSpot |
| Signed contract / completed purchase | Responsible contract / billing or commerce owner (future) |
| Identity links and lifecycle projection | PBC; Sales and Marketing approve business policy |

Sales owns the managed commercial records and transaction outcome; Marketing owns engagement and campaign progression. No last-write-wins. Record discrepancies per field; Salesforce owns Industry, so a conflicting HubSpot Industry is not copied over or automatically corrected. If identity and lifecycle evidence are valid, that unrelated conflict does not block promotion. Identity ambiguity, invalid deal evidence and unknown lifecycle stages do block the relevant write.

An **organization** is a business or institution; an **account** is a managed commercial relationship, not a universal synonym (assume one managed B2B account per organization here). A **prospect** is a person or organization being considered for a commercial relationship. A **person** is an individual; an **affiliation** relates a person to an organization. A **lead** expresses commercial interest, not necessarily a CRM record. **Qualified** always specifies marketing or sales criteria. A **deal** is a prospective or completed transaction; a **won deal**, **signed contract** and **completed purchase** are separate facts. A **customer** is a classification under a named policy, not a universal boolean. A **lifecycle stage** describes relationship progression under that policy; an **advocate** actively recommends or supports the business. For this exercise, an eligible won deal authorizes a marketing lifecycle promotion to customer; it does not establish contract signature or payment. See [glossary](CONTEXT.md).

## 3. Canonical schema v1
| Entity | Attributes (UUID references; ? = optional) |
|---|---|
| Organization | id, name:string, primaryDomain:Domain?, industry:IndustryCode? |
| Person | id, givenName:string?, familyName:string?, email:string? |
| Affiliation | personId, organizationId, primary:bool? (many affiliations per person) |
| Lead | id, personId?, organizationId?, capturedAt:Instant?, status: captured / under_review / converted / closed |
| Deal | id, organizationId, title:string?, outcome: open / won / lost |
| QualificationAssessment | subject reference, context: marketing / sales, result: qualified / not_qualified, assessedAt:Instant? |
| CommercialEvidence | organizationId, kind: deal_won / contract_signed / purchase_completed, related canonical reference?, occurredAt:Instant? |
| LifecycleAssessment | subject reference, stage: prospect / qualified / evaluating / customer / advocate (nullable if explicitly unset), policyId:string, policyVersion:int, assessedAt:Instant |

IDs are PBC-owned UUIDs, not vendor IDs. UTC instants use RFC 3339. Unknown enum values are errors, distinct from unset values. Industry uses approved neutral codes. The slice handles Organization, Deal, organization lifecycle and won evidence only; Person/Lead/Affiliation and qualification are design-only.

### Vendor mapping (both directions)
| Salesforce → canonical | Reverse / loss |
|---|---|
| Account.Id, Name, Website, Industry → private link, name, DNS domain, industry code | Resolve link for lookup; no writes. Website loses protocol/path; inverse industry only if uniquely configured. |
| Contact.Id, FirstName, LastName, Email, AccountId → Person + primary Affiliation | Resolve link and fields; no writes. Multiple affiliations cannot fit one AccountId; email is not identity. |
| Opportunity.Id, AccountId, Name, IsClosed/IsWon → Deal | Resolve IDs/title. false/false=open; true/true=won; true/false=lost; false/true or unknown=error. Reverse stage requires approved metadata; no stage writes. |
| Lead fields, Status and conversion references → Lead, provisional person/organization and conversion links | Configured status/conversion only; free-text Company is ambiguous. No writes. |

| HubSpot → canonical | Reverse / loss |
|---|---|
| Company.id, name, domain, industry → private link and observed profile | Resolve link; no profile writes; shared domains and configured industry options may be ambiguous. |
| Contact fields and associations → Person + Affiliation | Resolve linked references; roles must be explicitly mapped; no writes. |
| Deal fields, company associations, pipeline/dealstage → observed Deal | Requires configured pipeline/stage mapping and unambiguous association; no writes. |
| Company/Contact lifecyclestage: subscriber/lead→prospect; marketingqualifiedlead/salesqualifiedlead→qualified; opportunity→evaluating; customer→customer; evangelist→advocate | First two mappings are lossy; preserve qualification context as observations, not sales authority. Only Company customer→customer is written. Never clear/downgrade. Empty is unset; unknown/custom/unconfigured values block. |
| Form submission → future Lead interest | Not losslessly reversible; no lead creation in slice. |

Detailed field/enum maps and source references: [mapping appendix](docs/design/PHASE-2-MAPPING.md). The outbound mapping of canonical reads and the allowed lifecycle patch is exercised; unsupported reverse mappings explicitly fail or are documented, not invented.

Schema governance: the capability owner and business stewards approve semantics, consumers review compatibility. Optional additive fields are normally compatible; breaking types, required fields, enum or semantic changes need compatibility review, a version/migration window and contract tests. Policy versions are independent of schema versions. Vendor extensions stay private, namespaced, access-controlled and minimal; promote only when stable vendor-neutral meaning and a shared business need are agreed.

## 4. Consumer contracts and owned state
Consumers (e.g. Customer Success, analytics, billing) use canonical UUIDs only. GET /v1/organizations/{organizationId}/lifecycle returns the last confirmed stage, revision, policy ID/version, evidence reference and confirmation timestamp; invalid ID=400, absent confirmed state=404. This is not a real-time CRM query. No public CRUD. Ingest synthetic vendor changes through the adapter/CLI, not direct writes to PBC projections.

- Consume **DealOutcomeChanged v1**: eventId, occurredAt, dealId, organizationId, previousOutcome, outcome. Adapter preserves a stable ingress event identity; processor verifies current authoritative state.
- Publish **OrganizationLifecycleChanged v1**: eventId, occurredAt, causationId, organizationId, previousStage (null for first assessment), currentStage, revision, policyVersion, reason. Publish only on first confirmed projection or stage change, even if the external target was already at that stage. No event for a previously confirmed unchanged stage. At-least-once production delivery; consumer deduplicates eventId and uses per-org revision.
- PostgreSQL owns identity cross-references (system/tenant/type/external ID ↔ canonical ID), inbox deduplication/attempt state, confirmed assessment, audit, outbox and blocked/dead-letter status. Do not replicate CRM records, raw payloads, PII, credentials or full vendor history. Private adapter metadata contains only necessary identifiers/checkpoints.
- A local PostgreSQL instance is the reproducible default; Neon is an optional PostgreSQL host supplied by the candidate. Same schema, one database implementation. No reviewer credentials or hosted dependency.

## 5. Processing and failure semantics
1. Persist the canonical event once in inbox (unique event ID; differing payload under same ID is an error). Re-read Sales' current deal; stale non-won is skipped. Validate the deal's organization.
2. Cross-reference first. Existing missing/contradictory linked target blocks; never silently rebind. Otherwise exact normalized primary domain: lowercase, strip trailing dot and one leading www., extract DNS host. A unique eligible, unclaimed candidate is required; zero/multiple matches block. No create/merge; domains are not globally unique.
3. Read target lifecycle and record field divergences. Promote known lower/unset to customer; customer no-op; advocate preserved; unknown blocked. Only change lifecycle. Read actual target before retrying any uncertain mutation.
4. Commit confirmed projection, outcome/audit, inbox completion and any outbox event atomically in PostgreSQL; local revision is monotonic per organization. Publish outside transaction. Crash after remote write but before DB commit recovers by rereading target and avoiding another unnecessary mutation. No cross-system atomicity or exactly-once guarantee; concurrent external edits can race absent conditional vendor writes.
5. Persistent statuses: pending, processing, retry_wait, succeeded (including no-op), skipped, blocked, dead_letter. Up to three attempts incl. initial; exponential backoff/jitter, honor Retry-After; retry timeouts/5xx/429, distinguish Salesforce REQUEST_LIMIT_EXCEEDED 403 from auth failures (daily quota defer, no tight loop). Permanent failures dead-letter; conflicts require correction. One explicitly invoked processor; restart recovers interrupted processing. Manual replay only blocked/dead-letter after remediation, same ID and retained history. Completed IDs never rerun.

Production: per-tenant/vendor rate budgets, HubSpot 429/search-specific throttling and indexing delay, Salesforce daily entitlement exhaustion and CDC retention gaps; use opaque replay checkpoints, reconcile current state on gaps (not numerical replay-ID ordering). No automatic downgrade on reopen; review needed. Audit each decision and attempt with canonical correlation ID and reason, structured redacted logs, counters, backlog age, latency and rate-limit signals. Audit is append-only by application, not tamper-proof; production adds restricted append-only storage, IAM, tracing, alerts and runbooks. [Contracts and operations](docs/design/CONTRACTS-OPERATIONS.md).

## 6. Alternatives and evolution
| Alternative | Trade-off / when to choose |
|---|---|
| Improve point-to-point scripts | Smallest for stable single integration; vendor-coupled rules and duplicated mappings proliferate. Choose if scope truly stays simple and no shared capability is needed. |
| iPaaS (e.g. MuleSoft, Workato) | Faster standard connector/orchestration delivery; avoid embedding shared semantics in vendor workflows. Choose as execution layer if most transformations are standard and platform governance is available. |
| Fine-grained microservices | Independent scale/deploy/team ownership; distributed transactions, coordination and operations burden. Split only when measured needs warrant. |
| PBC / modular monolith (chosen) | Business boundary, reusable neutral contracts, isolated mapping, testable policy; costs schema governance and ownership negotiation. Use existing shared platform primitives in production. |

Billing can consume the same lifecycle event without learning CRM APIs. As a source, add a billing adapter and canonical ContractSigned/PurchaseCompleted evidence under its true authority; reuse identity and orchestration ports. A new business definition requires approved versioned policy, not silent reinterpretation. No existing CRM adapter rewrite or vendor-specific public contract.

At 100× traffic vendor quotas and search latency are likely first constraints; measure backlog age, DB contention, API quota and latency before choosing capacity changes. Batch where safe, backpressure per tenant/vendor, then move local dispatch to shared event backbone, horizontally scale workers and serialize per organization/key; preserve inbox/outbox, stable IDs, order checks and reconciliation. PostgreSQL is already the persistence engine; tune indexes, pooling, retention/partition and locking as measured. Keep the PBC boundary and contracts stable. Scaling and full platform deployment are design-only.

**Scope:** runnable closed-won promotion with two fake adapters, typed mappings, deterministic identity, durable dedup/retry/replay, local outbox, read endpoint and tests. No live CRM, credentials, contact/lead sync, full platform, UI, production auth or deployment. See [implementation plan](docs/design/IMPLEMENTATION-PLAN.md); README will state actual built/stubbed/cut items and AI assistance.
