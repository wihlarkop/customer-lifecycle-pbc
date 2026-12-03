# Phase 2 — Architecture Decision Log (working draft)

Source of truth: DoiT Lead Integration Engineer take-home assignment, Task_.pdf (six pages). This is planning material, not the final submission. Deliver a small, runnable slice within 4–6 focused hours.

## Agreed decisions

| Decision | Outcome | Rationale |
|---|---|---|
| Capability boundary | Customer Identity & Lifecycle | Business-recognizable capability; owns identity references and customer lifecycle policy, not a generic sync platform or the entire CRM. |
| Working slice | Closed-won | Demonstrates identity, lifecycle, conflicts, mapping, retries, and idempotency without implementing record creation. |
| Ownership | Field-level authority | Sales owns commercial facts and Industry; Marketing owns qualification and engagement; the PBC owns identity links, operational state, and the agreed lifecycle projection. |
| Customer semantics | Contextual facts and classifications | Won deal, signed contract, and completed purchase are different facts. Sales and Marketing definitions are explicit and not collapsed into a universal boolean. Exercise policy promotes the marketing lifecycle after an eligible won deal. |
| Organization matching | Existing cross-reference, then exact normalized domain | Only a unique eligible candidate may establish a link. No automatic creation or merge for zero/multiple matches; record conflicts for investigation. |
| Lifecycle conflict policy | Forward-only | Promote earlier recognized stages, no-op on Customer, preserve later recognized stages, and quarantine unsupported/ambiguous stages or conflicting identity. Never silently overwrite unrelated fields. |
| Persistence | Minimal SQLite | Durable identity cross-references, inbox state, outbox records, and operator-facing audit. Single local database; no deployment infrastructure. |
| Event-driven processing | Minimal durable inbox and local processor; transactional outbox if kept within timebox | Separate durable ingestion from business processing. Commit local state and outgoing event together where implemented; do not introduce an external broker. |
| Organization vs Account | Organization only | Treat account as the commercial relationship in the glossary, and assume one managed sales account per organization for this B2B slice. Multiple-account relationships require explicit future modeling. |
| Canonical lifecycle | Coarse business stages | Use prospect, qualified, evaluating, customer, and advocate. Distinguish sales/marketing qualification facts separately; unknown mappings must not become a valid stage. |
| Canonical identity | PBC-owned opaque UUIDs (recommended) | Stable across vendor changes, with vendor IDs confined to adapter-private cross-references. |
| Consumer contract | Minimal HTTP read API plus demo | Demonstrate a consumer interacting with the capability without vendor knowledge, not full CRUD. |
| Conflict scope | Field-scoped | Record divergence in unrelated fields without overwriting; continue lifecycle when identity and lifecycle evidence are independently valid. Block relevant identity or lifecycle conflicts. |
| Published event semantics | Canonical state change | Publish when a confirmed canonical lifecycle assessment is first established or its stage changes, not merely when an external vendor property is written. An already-confirmed unchanged stage and duplicate delivery do not publish again. |

## Proposed implementation details (to validate during planning)

- Go, small modular monolith, ports and adapters; fake Salesforce and HubSpot implementations.
- Inbound adapter normalizes a vendor change to a canonical event. Ingestion durably accepts/deduplicates it, then an explicitly invoked processor handles pending work. There is no background scheduler in the slice.
- The processor checks authoritative current deal state when necessary, resolves identity, reads destination lifecycle, and performs a targeted idempotent update. Stale, unknown, or ambiguous inputs do not cause destructive writes.
- Retry transient failures with bounded attempts and backoff, respecting available rate-limit hints. After an uncertain write, re-read the desired target state before attempting another write. No distributed transaction spans SQLite and the external vendor.
- A successful local transaction records the business decision and planned publication in the outbox. Publication is at least once in the production design; consumers deduplicate stable event IDs. Demo publication is local and does not simulate broker durability.
- Proposed public read: GET /v1/organizations/{organizationId}/lifecycle; return the confirmed canonical lifecycle assessment, policy/version, and timestamp. No direct vendor IDs.
- Proposed consumed event: DealOutcomeChanged (canonical deal/organization IDs, outcome, event ID, schema version and occurrence time). Proposed published event: OrganizationLifecycleChanged (canonical organization ID, previous/current stage, policy, reason, stable event ID). First establishment may publish a change from no prior canonical assessment; a previously confirmed unchanged stage is a genuine no-op. Contract details remain to be finalized.
- The canonical design includes Organization, Person, Affiliation, Lead, Deal, and LifecycleAssessment, together with separate commercial evidence facts; the runnable workflow uses only the fields necessary for closed-won. Salesforce-owned profile values are not overwritten by marketing input; marketing qualification is independent.
- Map recognized vendor stages into coarse lifecycle and deal outcomes; preserve differences as qualification facts where available. Maps that cannot be reversed without additional context remain unsupported or explicitly lossy. Unknown vendor enum values are not silently mapped into a known stage.
- Job-description alignment: the PBC uses the same concepts as shared orchestration, canonical schema governance, event backbone, idempotency, safe replay, and operational readiness; the assignment does not require building the whole platform.
- Treat ordered source versions as authoritative where available; do not compare vendor replay IDs numerically. Reconcile from current state after retention gaps. Production scheduling, distributed workers, and full resynchronization are described, not built.

## Scope constraints

The working code implements only closed-won. Contact and lead semantics, mappings, and evolution are documented; no bidirectional full sync, CRM user interface, production authentication, real credentials, infrastructure, or real customer data. Explicitly disclose AI use and all stubs/cuts.

Detailed schema, ownership, vendor mappings, and governance are recorded in PHASE-2-MAPPING.md (working design).
