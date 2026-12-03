# Contracts, persistence and operational behavior

Implementation detail for [DESIGN.md](../../DESIGN.md). This describes the intended slice, not currently implemented behavior.

## Typed adapter boundaries

Both CRM adapters implement a common canonical organization port: get a linked organization by canonical UUID, find candidates by normalized canonical Domain, and establish an approved link to a candidate. Salesforce additionally implements the canonical DealReader and event ingress; HubSpot implements LifecycleReader/Writer. Use capability-specific subinterfaces rather than implementing fake unsupported operations. Domain logic selects candidates and evaluates policy; adapters translate canonical queries/commands to native records and responses back to typed canonical data. A candidate carries canonical profile attributes and an opaque, adapter-issued candidate handle (not a raw vendor ID); only the adapter/private identity repository can resolve it. Establishing the link checks uniqueness atomically. Vendor record shapes, field names, error codes, external IDs and source checkpoints are private. The core sees typed canonical values, typed failure classes, and generic correlation metadata, never a native CRM payload. Do not expose the candidate handle as a business ID to consumers.

Ingress creates/looks up stable canonical IDs for the known Salesforce Account and Deal using scoped cross-reference uniqueness (the exercise does not create Salesforce records); reject a missing Account association. A stable private source-delivery key maps to a canonical event UUID on duplicate delivery. Fake ingress supplies explicit stable source event keys. Normalize vendor values and validate before accepting. A bad native message that cannot be normalized gets a redacted mapping/ingress audit exception, not a fabricated canonical event.

## Public read and canonical events

GET /v1/organizations/{organizationId}/lifecycle; for a valid UUID with a confirmed assessment, HTTP 200:

```json
{
  "organizationId": "b2ef27b4-38e8-4b44-b81e-23952502fd13",
  "stage": "customer",
  "revision": 1,
  "policy": {"id": "customer-lifecycle", "version": 1},
  "basis": {"type": "won_deal", "dealId": "4ce4ea8c-9a60-4a25-8e47-fd7902f4514e"},
  "lastConfirmedAt": "2026-12-04T08:00:00Z"
}
```

400 invalid UUID; 404 valid UUID without confirmed assessment. JSON errors are stable and redacted. No synchronous calls to vendors in this API; serve local confirmed state even if an event is waiting or blocked. No public writes. Operational endpoints are not public domain contracts.

Consumed event example (stable UUID and UTC timestamps; all envelope fields required, previousOutcome may be null if unavailable, not evidence of a transition on its own):

```json
{
  "eventId": "6c34df8f-8fd0-4d81-a95f-6e9d6b6eb02a",
  "eventType": "DealOutcomeChanged",
  "schemaVersion": 1,
  "occurredAt": "2026-12-04T07:59:00Z",
  "data": {
    "dealId": "4ce4ea8c-9a60-4a25-8e47-fd7902f4514e",
    "organizationId": "b2ef27b4-38e8-4b44-b81e-23952502fd13",
    "previousOutcome": "open",
    "outcome": "won"
  }
}
```

Only an eligible transition to won is the slice's business trigger; a known won→won event is not a new transition, and unknown previous outcome requires authoritative reconciliation rather than asserting that a transition occurred. The demo sends an explicit open→won event. Current authoritative deal must still be won and linked to that organization. Non-won/outdated evidence is skipped; mismatched identity/invalid mapping is blocked. Timestamps are not used as a total ordering guarantee.

Published event example:

```json
{
  "eventId": "695ca02c-c748-41f2-a04b-a7d7585bdbae",
  "eventType": "OrganizationLifecycleChanged",
  "schemaVersion": 1,
  "occurredAt": "2026-12-04T08:00:00Z",
  "causationId": "6c34df8f-8fd0-4d81-a95f-6e9d6b6eb02a",
  "data": {
    "organizationId": "b2ef27b4-38e8-4b44-b81e-23952502fd13",
    "previousStage": null,
    "currentStage": "customer",
    "revision": 1,
    "policyVersion": 1,
    "reason": "won_deal"
  }
}
```

All envelope and data fields required; previousStage nullable for first establishment. Policy ID is unambiguously customer-lifecycle for v1 event. CommercialEvidence kind deal_won is the underlying fact; won_deal is the v1 reason/basis label. Publication means a confirmed canonical state was established or changed, not that a vendor property was necessarily modified, a contract signed, or payment received. First confirmation of already-customer/advocate produces revision 1; subsequent same-stage confirmations update lastConfirmedAt without a new revision/event. Preserve the original assessment basis for an unchanged stage. Do not silently regress a previously confirmed stage if downstream was manually downgraded; block for review (the slice is forward-only). Revision orders changes for that organization only. Persist stable event UUID once; local sink demonstrates consumption. Production is at-least-once; consumers deduplicate event IDs and handle stale revisions.

Schema validation: explicit typed enums, UUIDs, version and required fields; unknown stages/outcomes not coerced. Keep v1 contracts vendor-neutral. Add optional fields compatibly; unknown required schema versions reject, and changing enumerated values or meanings requires consumer review/version strategy. No external registry service is built.

## PostgreSQL persistence

One PostgreSQL implementation, local instance for reviewer or optionally user-provided Neon. Use a small Go PostgreSQL driver (pgx or database/sql with driver), parameterized SQL and versioned SQL migrations, no ORM or elaborate framework. Configure DATABASE_URL from environment; never commit connection strings or passwords, never print them; use TLS for hosted connections and a dedicated least-privileged DB role/schema. Local Docker Compose PostgreSQL or an already running local instance is sufficient; no remote provisioning or deployment required. Tests must not depend on Neon; isolate test schema/database and never run destructive resets against a shared/production DB.

Logical tables (names are illustrative; use a minimal schema):
| Table | Essential fields/invariants |
|---|---|
| identity_links | system, tenant, record_type, external_id, canonical_id UUID; unique external scoped key; at most one link for each canonical ID/system/tenant/type in scoped model; conflict fails rather than overwrites |
| inbox | event_id UUID unique, stable private ingress key where applicable, normalized canonical payload/digest, status, attempt count, next_attempt_at, last_error_code, received/updated timestamps; unique scoped ingress key |
| lifecycle_assessments | organization_id unique UUID, stage, revision positive int, policy_id/version, basis_deal_id, assessed/last_confirmed timestamps |
| audit_entries | immutable-by-application rows with audit ID, event ID, canonical org/deal refs when known, attempt, action, outcome, reason, stages when known, timestamp, safe diagnostic context |
| outbox | event_id UUID unique, org ID, revision, canonical envelope, created/published timestamp/status; uniqueness (org, revision) prevents duplicate change events |

Blocked/dead-letter are durable inbox states, not another queue/table. Only scoped operational metadata and minimal canonical evidence/projection are stored; not a full CRM warehouse. Fake CRM records are synthetic fixture state behind adapters, clearly separate from PBC-owned truth. For cross-process demo replay, preserve fake state in a dedicated demo workspace/store (or explicitly keep the fake running); do not recreate a successful target write when recovering the processor.

### Workflow / transaction boundary

1. Persist event identity and canonical payload (duplicate same payload returns existing state; same ID/different canonical content is a conflict audited without replacing original). Normalize/validate before ingestion.
2. Single explicitly invoked processor picks pending or due retry_wait work; commits processing status + attempt/audit. No long-lived DB transaction spanning network calls. A single processor runs at a time for this demo, including replay. On restart, interrupted processing is recovered as eligible work within retry rules; if final attempt has uncertain remote result, allow a read-only verification to settle outcome before dead-letter (no extra unchecked write).
3. Re-read authoritative deal with current organization. If not eligible, record skipped. Resolve identity by existing link or exact normalized domain; guard against stale links, missing/multiple/shared candidates, target already linked elsewhere. Do not auto-create or merge. Existing link is checked for contradicting identity, not re-bound on changed domain. Record relevant safe discrepancy evidence.
4. Read target lifecycle, compare to approved stage order and local projection; do not downgrade, overwrite unrelated attributes or coerce unknown values. If below customer or explicitly unset, translate a canonical SetLifecycle(customer) to only the Company lifecycle property. If customer/advocate, no write. After successful external mutation verify actual state (or confirmed adapter response); on uncertainty re-read before another write. Re-evaluate current Sales evidence and destination on retry; absence of atomic vendor conditional writes means external concurrent edits remain a risk.
5. In one short PG transaction lock/update the assessment as needed, append decision audit, finalize inbox state and insert any change event in outbox. Revision/unique constraint prevents duplicate local changes. A crash before commit leaves work recoverable; a crash after commit leaves the outbox intact. The external update cannot participate in this transaction.
6. Separate explicit local outbox drain emits a canonical envelope to a local consumer/sink, then marks publication. Production broker ack precedes marking; crash between emit/mark may duplicate but not lose a committed event. Consumer dedup is by stable event ID, not vendor ID. No real broker or distributed claim/lease in slice.

## Failure taxonomy, retry and replay

| Failure | Result |
|---|---|
| Duplicate same event ID / same normalized payload | Deduplicate; no new attempts or writes for completed work |
| Same ID with differing content | Conflict audit; retain original event; fail closed |
| Source re-read no longer won / non-transition | skipped; no mutation |
| Missing/ambiguous identity, contradictory link, unsupported lifecycle, invalid relevant mapping | blocked; safe diagnostic reason; no mutation |
| 429 or transient 5xx | retry_wait until due; honor vendor hint |
| Timeout/transport failure, especially update response lost | retry_wait; confirm target before reattempting mutation |
| Salesforce 403 REQUEST_LIMIT_EXCEEDED | vendor quota exhaustion, defer using available reset/hint or operator; do not treat all 403s as retryable |
| Other auth/permission 401/403, permanent API error, exhausted transient budget | dead_letter; operationally actionable |
| Invalid canonical message/version | reject before processing and audit safe rejection; never coerce |

Three attempts including first, exponential backoff with bounded jitter (e.g. 1s, 2s, then stop), next-attempt persistence, use larger Retry-After when provided; daily quota backoff may be much longer. Fake clock/sleeper for test. Explicit operator replay for blocked/dead_letter after fixing upstream identity/config/connectivity; append actor/reason and replay generation to history, reset only the retry budget, not business identity or previous audit. Revalidate state; successful/skipped events are not force-rerun. If a new genuine transition occurs use a new event. No automatic downgrade on reopened deal. No claim that retries can undo an external mutation, and no claim of exactly-once external effects.

Production safeguards: Salesforce API daily entitlement monitoring and current-state reconciliation if CDC retention/replay checkpoint is lost; replay IDs opaque, transaction key/sequence useful where available, not a numeric total order. HubSpot per-account/rate-limit budget, separate search throttling (search can lag), avoid repeated bursts; re-check missing/ambiguous matches through reconciliation instead of creating records. Shared platform should manage backpressure, worker leases, ordering per organization and rate budgets. Neither vendor promises global causal ordering.

## Operational runbook

Use CLI examples (final names documented by implementation): pbc audit --event ID, pbc audit --organization ID, pbc replay --event ID --reason TEXT, pbc process, pbc drain-outbox. Demo locally simulates _both_ reads and the authorized downstream write. An operator can see inbox status, attempt/retry schedule, reason, mapping conflict/decision, correlation and outbox state. Structured slog JSON, safe event/org/deal refs, adapter name, duration/error class and attempt fields; do not log credentials, raw CRM payloads, email, or SQL DSNs. Counters for processed/retried/blocked/dead-letter/rate limits and backlog age; record adapter latency. No high-cardinality IDs in production metric labels. Correlation ID links calls and audit; production adds OTel spans/trace propagation, dashboards and actionable alerts for pending age/dead letters/repeated throttling/outbox lag, with assigned owners/SLOs.

- Ambiguous identity: inspect candidate counts and approved cross-reference via restricted adapter metadata; business steward fixes/approves link, then replay. Never auto-merge.
- Unknown mapping: obtain account-specific metadata and approval; deploy mapping revision with tests; replay, no fallback stage.
- Rate limit: inspect error class and schedule; wait for quota or lower throughput; avoid force replay.
- Crash: restart single processor against same durable DB and simulated vendor state, verify interrupted jobs and outbox. Re-read remote stage before repeating a write.
- Persistent auth failure: restore authorized credentials/roles in real deployment; replay after remediation.
- Outbox pending: drain/retry with stable event ID; verify consumer dedup.

Audit is append-only by application convention, not cryptographic or tamper-resistant. Production gate adds restricted roles, durable protected audit storage, retention/PII controls, real secret management, alerting/tracing, IAM, automated contract/integration tests and a maintained operational runbook. Use Fusion platform capabilities rather than duplicating them.

## Official vendor references for operational constraints

- Salesforce [API limits and monitoring](https://developer.salesforce.com/blogs/2024/11/api-limits-and-monitoring-your-api-usage), [event durability and replay](https://developer.salesforce.com/docs/platform/pub-sub-api/guide/event-message-durability.html).
- HubSpot [API usage guidelines](https://developers.hubspot.com/docs/developer-tooling/platform/usage-guidelines), [CRM search](https://developers.hubspot.com/docs/api-reference/legacy/crm/search-the-crm), [companies and lifecycle update](https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/companies/guide), [lifecycle stages](https://knowledge.hubspot.com/records/use-lifecycle-stages).
