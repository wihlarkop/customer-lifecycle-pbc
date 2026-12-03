# Codex implementation handover — closed-won vertical slice

**Status:** design approved; no application code is implied by these documents. Implement the small runnable slice, not the full capability or Fusion platform. Read [DESIGN.md](../../DESIGN.md), [CONTEXT.md](../../CONTEXT.md), [mapping appendix](PHASE-2-MAPPING.md), and [contracts/operations](CONTRACTS-OPERATIONS.md). If implementation reveals a design conflict, prefer the assignment's required narrow behavior and record the deviation. Do not add features to compensate for missing guarantees.

## Acceptance scope and constraints

- Go modular monolith; typed canonical domain; common adapter interface and capability-specific ports; two fake CRM adapters only, with both inbound mapping and outbound native translation. No vendor-native record or identifier escapes the adapter/private identity repository into business logic or public APIs.
- **PostgreSQL from day one** (not SQLite); SQL migrations and one persistence implementation. Reproducible local PostgreSQL (e.g. a small Docker Compose service or existing instance); optional Neon via DATABASE_URL supplied separately by candidate. Avoid requiring cloud/network credentials for reviewer or tests. Use dedicated disposable test DB/schema, never reset a shared DB. Never commit credentials or real customer data.
- Durable inbox and local processor, transactional outbox, audit, cross-reference, assessment. Single processor/no background scheduler or external message broker. CLI fixtures and workflow simulation, read-only canonical API, local canonical event sink.
- ONLY Salesforce Opportunity open→won triggers eligible HubSpot Company lifecycle promotion. No create/merge, no contacts/leads sync, no full bidirectional sync, no UI, no live CRM, no production auth or deployment infrastructure. Design-only scopes remain clearly marked.
- Fake adapters simulate vendor-native record shapes and realistic 429/quota, timeouts (including applied-write/lost response) and 5xx, controllable deterministically. Real vendor API calls are out of scope.

Suggested modules (adapt to Go conventions; avoid needless abstraction):
| Module | Responsibility |
|---|---|
| canonical | Named types/enums/value validation, canonical commands/events and projection |
| application | Ingress, identity policy, lifecycle workflow, retry/replay and outbox |
| ports | Canonical adapter/store/clock contracts |
| adapters/salesforce, adapters/hubspot | Private native fixtures, mappings, scoped identity lookups, error translation; common org port |
| persistence/postgres | Migrations, durable constraints and short atomic transactions |
| cmd/pbc, read API, local consumer | Composition, seed/process/drain/audit/replay, one HTTP GET |

## Incremental work plan

Timebox against the assignment's 4–6 focused hours; get the working vertical slice first. Order matters more than perfect abstractions.

### 1. Contract, fixtures and storage foundation
Define typed, validated canonical UUIDs/stages/deal outcomes, event envelopes, mapping functions and adapter ports. Set up local PG connection/migrations and fixture workspace. Persist stable source delivery keys/canonical identity links. Write focused table-driven tests for both directions of supported mappings and rejected values. Use fixture-specific industry/pipeline configuration, not global assumptions.
**Exit:** two adapters can return canonical organizations from native fixtures; Salesforce maps won evidence; HubSpot serializes the targeted canonical customer patch; tests show lossy and unknown values explicitly.

### 2. Happy-path tracer bullet
Seed synthetic Sales account/deal open, Marketing company with matching domain/earlier lifecycle; simulate open→won event through Salesforce ingress. Persist inbox, re-read current Sales deal, bind deterministic unique match, apply one lifecycle patch, confirm projection, complete inbox/audit/outbox transaction. Expose GET endpoint and drain outbox to local consumer.
**Exit:** one reproducible command demonstrates before/after, canonical API/event, stable IDs and audit; no unrelated writes or vendor ID leakage.

### 3. Reliability and conflict behavior
Implement deduplication, conflicting event content, stale/current-state checks, field-scoped conflict, unknown/ambiguous mapping, zero/multiple/prelinked identity cases, retries with persisted attempts/due timestamps, lost-response verification, recovery and controlled replay. Test database invariants and transaction rollback/restart behavior. Local publish retries preserve stable IDs. Keep one sequential processor.
**Exit:** required happy/duplicate/conflict/retry cases pass; uncertain write leads to no unnecessary repeat, durable state can be inspected/recovered, and operator can replay corrected failed work without discarding history.

### 4. Reviewer experience and verification
Make run/test commands copy-pasteable; seed only synthetic vendor-side data, never pre-insert a successful PBC assessment. Include one read API request with actual demo organization ID and independent consumer demonstration. Keep fake state across restart/replay or explicitly demonstrate persistent fake workspace. Add structured redacted slog, counters/diagnostics and runbook commands. Run formatting, Go build/test (including integration tests against local disposable PostgreSQL), and demo from clean local state. Report actual commands/results, never claim an unrun test passed.
**Exit:** README one page with setup/run/test, built/stubbed/cut, three risky assumptions, and honest tools/docs/AI disclosure. Review DESIGN.md against actual implementation; if necessary trim design to the requested roughly 2–3 pages and keep appendices as supporting planning docs, not extra mandatory deliverables.

## Test acceptance matrix

| Scenario | Observable acceptance |
|---|---|
| Happy path | open→won is normalized, one cross-reference binds to matching company; only lifecycle patch; confirmed customer, revision 1, one outbox event, audit, consumer reads canonical values |
| Duplicate delivery | Same ingress key/event ID and content; no duplicate patch/outbox/identity or revision; completed state returned |
| Same ID/different payload | Reject conflict, original preserved, audit |
| Exact normalized domain | www/case/trailing dot normalization; no fuzzy/subdomain matching; zero/multiple candidates blocked, no new company |
| Existing identity | Reuse scoped link; missing/contradictory link or target linked elsewhere blocked; never rebind |
| Field conflict | Different configured Industry observations audited, Sales authority preserved; independent valid lifecycle proceeds; neither profile overwritten |
| Enum mappings | SF flags open/won/lost, invalid flag combination rejected; custom renamed stage with valid flags; HS subscriber/lead collapse, qualified context distinction, ambiguous reverse refuses, unknown/custom stage blocked, empty distinct from unknown |
| Forward-only | Earlier/unset→customer; already customer no patch, advocate preserved; first confirmed state publishes once even without write; later same stage no event; confirmed regression blocked |
| Stale input | Current source not won or organization mismatched; no mutation, skip/block respectively |
| Both fake vendor failures | Controllable 429, 5xx, timeout on reads; classify vendor-specific quota/auth correctly; persisted bounded retry and hint-aware timing tested using fake clock |
| Uncertain update | Target applies patch then timeout; retry reads actual target; no double apply; one confirmed event |
| Retry exhaustion/replay | Durable dead_letter or blocked; operator correction then replay same ID; audit history retained; completed event replay no-op/refused |
| Crash window | Simulate failure after external write/before final transaction; restart against same state, verify target, complete once; failed local transaction leaves no half assessment/outbox |
| Outbox drain | On unacknowledged publication retry stable event ID; consumer deduplicates; org/revision uniqueness |
| HTTP | 200 canonical snapshot, 400 invalid UUID, 404 no assessment, no vendor calls or identifiers. |

Prioritize core guarantees/tests over polish. If time-box forces cuts, explicitly list them, keep the closed-won happy path and required duplicate/conflict/retry/mapping tests, and never represent design-only features as implemented. Avoid adding an ORM, registry server, broker, Kubernetes, real adapter or telemetry platform.

## Recommended demo and README outline

- Requirements: Go, PostgreSQL locally (or optional compatible DATABASE_URL), precise commands for migration/start/test.
- Example make demo / make test (or equally simple documented Go commands). Demo output should show synthetic input, explicit event transition, target before/after, canonical event, assessment and correlation audit; state how to start/read the HTTP endpoint.
- Operator commands for processing due work, audit by event/org, replay with reason, and outbox drain. Explain safe reset of only disposable local demo/test state.
- Built/stubbed/cut; three riskiest assumptions: one B2B account per organization and unique domain matching, approved won→customer policy (not signed/paid), eventual consistency and non-atomic remote writes under external concurrent changes.
- State which external docs/tools used and that AI helped design/implementation; candidate reviews decisions and can explain code. Do not imply production readiness, real connectivity or tamper-proof audit beyond verified slice.

## Interview follow-up (candidate review, not features)

Prepare to defend: least certain boundary (identity/account assumption and lifecycle approval); future Salesforce Leads and HubSpot overwriting Industry (field authority, mapping and lead policy); first two weeks stabilizing a messy script (inventory facts/owners, capture baseline failures, characterize with tests and observability, introduce adapters incrementally); two teams adopting the capability (contract/ownership alignment, compatibility and consumer tests, migration); competing customer definitions (business stewards choose policy per context, preserve signed/purchased/won evidence separately). Keep discussion grounded in actual code and explicitly documented cuts.

## Copy/paste prompt for Codex

Implement the DoiT take-home **closed-won vertical slice** in this existing private repository. Treat DESIGN.md, CONTEXT.md, docs/design/PHASE-2-MAPPING.md, CONTRACTS-OPERATIONS.md and this plan as the approved design. Use Go and PostgreSQL only; local PostgreSQL must be reproducible for reviewers, Neon optional via env. Build the small end-to-end workflow first, then required reliability/mapping tests, audit/replay/outbox and read API. Follow typed canonical contracts, common fake adapters, source-of-record boundaries, deterministic identity, forward-only lifecycle and stated guarantees. No live vendor calls, real data, new repo, hosted deployment or new feature scope. Do not expose secrets. Verify build, tests and demo, write the one-page README with honest AI/tools/stubs/cuts, and review DESIGN.md for consistency and size. Keep changes in this repository and report exact verification results and any design deviations for Wihlarko to review. Do not submit the assignment externally.
