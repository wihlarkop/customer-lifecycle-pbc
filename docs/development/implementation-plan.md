# Implementation scope and development guide

This guide records the approved runnable boundary, development conventions and acceptance criteria for the delivered fixture-only implementation. See the [README](../../README.md) for actual verification results. Read the [main design](../../DESIGN.md), [glossary](../../CONTEXT.md), [canonical model and vendor mapping](../design/canonical-model-and-mapping.md), and [contracts and operations](../design/contracts-and-operations.md). Design-only features are not a development backlog.

## Hard scope / non-goals

- Go modular monolith, validated typed canonical domain, two fake CRM adapters behind common OrganizationReader port plus narrow DealReader/LifecycleWriter/candidate operations. Both adapter translations to/from canonical values; raw vendor payloads/IDs confined to adapter/private cross-reference metadata.
- PostgreSQL only; simple migrations, local disposable DB (Compose or pre-existing local Postgres), optional user-provided Neon direct non-pooled DATABASE_URL. Never commit credentials; avoid hosted dependency in tests and destructive shared DB reset.
- Single configured Salesforce org–HubSpot portal pair and provisional policy customer-lifecycle v1; one explicit open→won fixture. Sales adapter maps fixture Account.IsPersonAccount and Opportunity.Type to typed canonical Organization.kind/Deal.kind; eligibility is business + new_business + won with valid association/scope. Seed existing approved scoped identity link (not completed business state), plus unlinked test candidates. Domain is evidence only; even one unapproved candidate blocks mutation.
- Thin workflow: accept/dedup inbox, acquire direct PostgreSQL session lock, reread current authoritative deal, approved identity, read target, persist frozen write intent before one direct Company lifecycle patch, durably record credible terminal completion when available before finalization, verify/reconcile effect against original target first, commit assessment/inbox/audit/outbox atomically. Unknown request completion remains reconciliation_required even when target is customer; no blind retry, skip or new-target write. Block fresh mutations until safe settlement (terminal evidence plus valid satisfied observation, or definitive no effect) or authorized resolution. Retry definite transient failure within bounded budget. No downgrade.
- Local CLI consumer inspects canonical projection/event and satisfies the runnable read demonstration. Read-only HTTP GET remains design-only. Persist committed outbox; do not claim delivery/ack or implement dispatcher. Simple audit/status query and structured log. No general replay CLI, full OS-process restart simulation, extensive telemetry, production quota management, CDC connector/durable malformed-input quarantine (demo safe rejection/diagnostic), real vendor integration, UI, auth, deployment, contact/lead sync, Industry divergence reporting/profile reconciliation or new services.

## Development ownership and dependency waves

For subsequent approved implementation, use Codex as an implementation coordinator with subagents running concurrently **only when their dependencies are ready**. Each worker gets an isolated git worktree/branch, a bounded task, and explicit file ownership. The coordinator integrates changes on one implementation branch, owns shared contracts and dependency files, and resolves interface changes before workers continue. Do not create another repository or merge implementation into main before independent review.

| Wave / lane | Depends on | Owner / deliverable |
|---|---|---|
| 0 — Foundation | Approved dependency stack | Coordinator: Go module and shared canonical models, event validation, ports, fixture contracts, constructors and package/file ownership. Freeze compilable contracts before fan-out. |
| 1A — Salesforce adapter | 0 | `internal/adapters/salesforce/`: native fixture shapes, mapping, eligibility and current authoritative deal read. |
| 1B — HubSpot adapter | 0 | `internal/adapters/hubspot/`: native fixture mapping, candidate and lifecycle operations, exact patch, controlled terminal/uncertain-effect fake behavior. |
| 1C — PostgreSQL persistence | 0 | `internal/persistence/postgres/` and migrations: approved cross-reference, inbox, intent, completion, projection, audit, outbox, constraints, direct session lock and transactional finalization. |
| 1D — Application workflow | 0 | `internal/application/`: canonical orchestration via ports; deterministic eligibility, identity, retries, reconciliation and immutable stage revision semantics; no native CRM types or direct SQL. |
| 2A — CLI/demo | Integrated 1A–1D | root `main.go` (sole executable entry point), `internal/cli/`, composition/config/seed fixtures and local demo setup; one actual consumer read, never seed the resulting projection/event. |
| 2B — Automated acceptance | Integrated 1A–1D | Dedicated test owner: adapter contract/mapping and PostgreSQL integration tests, public entry points only. Test-owned fixtures and disposable DB; no dependence on CLI internals. |
| 3 — Integration and verification | 2A, 2B | Coordinator: integrate, fix critical failures, run actual required suite/demo, finish one-page README, align design with actual cuts, report exact commit/results. HTTP remains design-only unless the candidate explicitly changes scope. |

Package paths are the proposed ownership boundaries; the coordinator may adjust them at wave 0 and communicate the final paths before fan-out. Wave 1 has four independent implementation lanes once interfaces are frozen. Wave 2 has two independent lanes. Workers must not independently edit shared canonical types/ports, module files, another lane's files, or change domain semantics. Raise contract blockers to the coordinator; synchronize and rebuild after shared changes. Prefer narrow commits and integration after each completed lane; do not launch dependent tasks against missing contracts.

Budget wall-clock time using parallelism: foundation ~30–45 min; concurrent core lanes ~90–120 min; CLI and acceptance ~60–90 min; integration, reviewer experience and verification ~45–60 min. Estimates are planning targets, not measured elapsed times. Reserve time for candidate review. Preserve the required runtime slice and evidence, not optional features.

## Approved dependency and project conventions

The delivered slice uses a small, explicitly approved stack. Target Go 1.26 or newer with a supported patched toolchain and PostgreSQL 16 or newer. Docker Compose is the reviewer default for both the Go commands and PostgreSQL. Host Go with local PostgreSQL remains supported.

| Component | Selected dependency / approach |
|---|---|
| PostgreSQL runtime | `github.com/jackc/pgx/v5` native API; explicit parameterized raw SQL, no SQL generation or ORM. Single mutator uses one direct, dedicated `*pgx.Conn` for the session lock and all mutation transactions. |
| SQL migrations | `github.com/pressly/goose/v3` with numbered SQL files and transaction-enabled Up migrations, embedded via `embed.FS`. Use a separate short-lived `database/sql` connection via `pgx/v5/stdlib` solely for migrations. Explicit migration command; no automatic destructive reset/rollback or concurrent migration with processing. Close migration connection before runtime processing. |
| UUIDs | `github.com/google/uuid` for canonical UUID generation/parsing; never use raw vendor IDs as canonical IDs. |
| Configuration | `github.com/spf13/viper` (v1); one instance at startup, explicit `BindEnv` for known keys, optional local `.env` read as envfile, actual environment variables take precedence. Validate required fields; pass typed config to constructors, no Viper globals in domain/workflow. Commit only `.env.example` with placeholders/local non-secret examples; ignore real `.env` and never log the DSN. |
| REST (future, not installed) | `github.com/go-chi/chi/v5` with standard `net/http` handlers and `encoding/json`. Read-only canonical GET defined in DESIGN.md, bind locally by default. Add Chi to go.mod only if implementing the HTTP transport is separately approved. No new write endpoints. |
| CLI / entrypoint | Root `main.go` is the sole executable entry point. `github.com/spf13/cobra` defines `migrate`, `demo`, `read --org` and `audit --event` in `internal/cli/`, with argument validation and help available without database access. |
| Local execution | Multi-stage Docker build with a non-root app image and one-shot Compose app and tests services. Tests share the test DB network namespace and connect over loopback to a database separate from the demo. |
| Logging | Standard `log/slog`, structured event/operation status and correlation fields with secrets excluded. |
| Automated acceptance | Standard `testing`; real PostgreSQL integration and fake CRM adapter contracts, no separate unit-test suite, Testify or Testcontainers. |
| Dependency injection | Manual constructor injection; no DI framework. |

Root `main.go` delegates to `internal/cli/`, which selects the command, loads typed Viper configuration for database operations and wires dependencies. Keep queries and business logic in the existing packages. Run `docker compose run --build --rm app migrate` before `docker compose run --rm app demo`. Run the existing suites with `docker compose run --build --rm tests`. The integration suite applies the same migrations to schemas in its dedicated local test database. The README documents canonical reads, audit and host-Go commands.

Foundation coordinator must verify supported/security-patched release tags and pin compatible exact versions in go.mod/go.sum (including transitive resolution; do not use floating latest in reproducible commands), run module resolution and share the resulting dependency baseline. Use the approved libraries only. Do not introduce sqlc, ORM, additional PostgreSQL drivers, new frameworks, broker, telemetry stack or other dependencies without candidate approval. The foundation is established only after the candidate explicitly directs implementation.

## Testing policy

No standalone helper/function-level unit test suite or coverage target. Instead, the dedicated test lane implements the PDF-required automated **adapter contract tests** (exercise native fixture inputs through actual adapter public ports and validate canonical output/lossy/unknown mapping) and **workflow integration tests** exercising the real application, real local PostgreSQL and deterministic fake CRM adapters. This is not permission to skip mapping tests, use mocked persistence, or replace automated evidence with a manual demo. The required acceptance matrix below is the test scope; application/adapter/persistence workers do not need separate unit test files. Use deterministic clocks and failure scripts.

Use a dedicated disposable local PostgreSQL test database with `TEST_DATABASE_URL`, separate from the demo's `DATABASE_URL`, with no fallback to a shared/hosted database. The documented required integration test command must fail clearly if the test DB is unavailable, not silently skip. Never use production data or credentials. The coordinator documents exact build, format/check, adapter contract test and integration test commands, and actual results. No broad coverage goals or additional infrastructure.

## Required automated acceptance (minimal, combine table-driven cases)

| Case | Observable acceptance |
|---|---|
| Mapping / eligibility | SF maps open/won/lost, rejects missing/inconsistent flags; fixture Account.IsPersonAccount and Opportunity.Type map canonical kinds; business/new_business/won eligible, other known kinds skip, unknown blocks. HS subscriber/lead collapse (lossy), unknown/custom or omitted not unset; native translation confined to adapters. |
| Happy path | Explicit open→won event; authoritative eligible current win; approved scoped link; one native property PATCH; confirmed observed customer, revision 1, one stable canonical outbox row, no unrelated direct write; independent consumer reads canonical data only. |
| Duplicate | Same delivery twice resolves same event ID and state; no additional PATCH, link, revision or outbox. Same ID/different content rejected. A distinct eligible same-stage notification at a later clock finalizes inbox/audit but preserves revision, basis and stageConfirmedAt, no new event. |
| Blocking conflict / matching | Existing approved link selected deterministically; unlinked multi-domain-match blocked (one candidate also approval_required); no mutation/new link, observable reason. |
| Retry / uncertain write | Controlled fake completes applied customer write before simulated response loss and returns fixture-only terminal marker; durable intent/completion and retry state; original target verified first on fresh invocation, eligible Sales reread, no second PATCH, one assessment/outbox. |
| Unresolved effect variants | Completed-write/response-lost but Sales reopened; separately unknown-completion timeout with target observed customer. Both reconciliation_required; preserve intent/audit, block new mutation, no skip, success, downgrade or false event. |
| PostgreSQL rollback + recovery (required) | Combine with applied-timeout recovery test if desired: after known-terminal write, force abort the real PG finalization transaction after local writes; no partial assessment, success audit, inbox completion or outbox, original durable intent/completion survives. Fresh processor against same fake state recovers once, no second PATCH. |
| PostgreSQL two-session lock + loss (required) | Second mutator rejected while first holds lock; close first pinned session, second obtains lock, old processor fails to finalize on closed session/no silent reconnect. No external fencing claim. |

Use injected clock/failure script to make retries deterministic. One realistic failure is required by PDF; applied timeout meets it. If time permits test pre-write 429 retry, stale non-won before dispatch, customer no-op/advocate preservation, blocked unknown stage, changed link after dispatch and minimal GET. These are supplementary; required rollback/recovery and two-session lock checks are not optional. Do not promise unverified tests. If implementation time runs short, preserve correctness invariants and PDF-required cases; document every cut honestly. A design claim is not a test result.

## Final handoff requirements

- Copy-pasteable Docker Compose commands and a host-Go alternative. Use dedicated local demo and test databases.
- Show native fixture state before/after, normalized event, approved link, audit/status/intent, stable committed canonical event and consumer read. State that HTTP transport is designed and the CLI demonstrates the contract.
- Built, stubbed, cut; three riskiest assumptions: approved scoped identity evidence and one B2B account per org; provisional won policy / no contract-payment assertion; consistency and uncertainty of external mutations, including portal automation. Fakes only.
- Honest tools/documentation/AI note (ChatGPT design collaboration, independent AI review, Codex implementation; candidate review status stated accurately). State actual test commands/results, not simulated claims. Review DESIGN.md and appendix for any deviating implementation, including runtime cut.
