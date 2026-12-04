# AGENTS.md

## Mission and start gate

Keep changes within the implemented DoiT take-home minimum runnable slice. The approved stack includes Cobra and Docker-based local execution as documented in the implementation plan. New implementation requires the candidate's explicit request.

Read these documents before writing code:
- [DESIGN.md](DESIGN.md)
- [CONTEXT.md](CONTEXT.md)
- [Architecture decisions](docs/design/architecture-decisions.md) and [Canonical model and vendor mapping](docs/design/canonical-model-and-mapping.md)
- [Contracts and operations](docs/design/contracts-and-operations.md)
- [Implementation scope and development guide](docs/development/implementation-plan.md), including its acceptance matrix

The implementation plan defines the runnable scope; production-only designs are not a feature backlog. Timebox the take-home to 4–6 focused hours. Do not broaden scope or change agreed domain semantics.

## Parallel implementation and ownership

- The primary Codex agent is the coordinator. Use parallel subagents where independent work is possible, each with its own git worktree/branch and disjoint file ownership. Follow the dependency waves in the implementation plan.
- Wave 0: coordinator establishes approved dependencies, canonical types, ports, fixture contracts and constructor/package boundaries. Freeze the shared contracts before launching dependents.
- Wave 1: concurrently delegate Salesforce adapter, HubSpot adapter, PostgreSQL persistence/migrations, and application workflow. Each worker implements only its assigned lane through the shared ports.
- Wave 2: after integrating the core lanes, concurrently delegate CLI/demo wiring (sole root `main.go`) and automated acceptance tests. Keep test fixtures isolated from mutable demo state.
- Wave 3: coordinator integrates and verifies the complete slice, handles blockers, updates documentation and reports actual evidence.
- Coordinator alone owns shared interfaces and module/dependency files. No independent edits to another lane's files, split-brain APIs, mass rewrites, or new dependencies. Report interface blockers and synchronize approved shared changes before continuing. Do not parallelize dependent work prematurely.
- Keep commits focused and reviewable on a single integration branch; do not merge implementation into main until independent review and candidate approval. Use the existing repository, never a new one. Report commit SHA, changed files, commands, observed results and any remaining gaps.

## Runtime invariants / scope

- Go + PostgreSQL; one configured scope, fixture-only CRM adapters. No real CRM calls/credentials, deployment, broker/dispatcher, general replay CLI, production telemetry stack or extra domain sync.
- Typed canonical contracts and common read port with narrow typed capabilities. Keep vendor-native data at adapter/private identity boundaries.
- Only an existing approved scoped cross-reference authorizes mutation. Domain is candidate evidence, never write authority. Current-state reconciliation; do not assume notification ordering or historical transition proof.
- Use a direct, pinned PostgreSQL session advisory lock for the single cooperating mutator; short transactions, no lock-session reconnect or finalization after losing ownership. No external fencing/atomicity promise.
- Freeze exact target and policy intent durably before dispatch. Distinguish credible terminal completion from observed desired stage. Read the original target first on recovery; block unresolved effects and never blind retry/redirect/downgrade.
- Atomic local finalization of assessment, inbox, audit and committed outbox; no claim of delivery. Same-stage observations preserve stage revision, basis and stageConfirmedAt.
- Required CLI consumer demonstration; HTTP remains design-only unless the candidate explicitly expands scope.

## Test strategy and verification

No standalone unit-test suite, helper-level tests, or coverage target. Implementation lanes do not create separate unit tests. The test lane owns automated adapter contract/mapping tests through public ports and real PostgreSQL workflow integration tests covering the required matrix. Do not omit PDF-required automated evidence, especially native mappings (lossy/unknown/eligibility), happy path, duplicate, conflict, retry/reconciliation, real rollback/recovery and two-session lock/session loss. Use fakes only for CRM, not persistence.

Use a disposable local test DB with TEST_DATABASE_URL, never fall back to demo/hosted DATABASE_URL or reset a shared database. Make the required suite fail explicitly if its database is unavailable. Keep tests deterministic. Coordinator runs formatting/build/checks, the required automated suites, and the actual demo; report commands and results honestly. A design claim is not a test result.

## Dependencies and security

- Use the approved dependency table in the implementation plan. It includes native pgx/v5 with parameterized raw SQL, Goose v3, google/uuid, Cobra, Viper, log/slog, testing and manual constructor injection. Additional libraries require candidate approval.
- Root `main.go` is the **only executable entry point**. Define Cobra's `migrate`, `demo`, `read` and `audit` commands in `internal/cli/`. Preserve JSON output, structured diagnostics and help without database access. Keep business logic in the existing workflow packages.
- Docker Compose is the default local reviewer path. Run the app as a one-shot non-root container and keep the test database separate. The test runner shares the test database's network namespace so the loopback-only guard still applies. Retain the host-Go path.
- Explicit Goose migration command; use the pgx stdlib bridge for migration only, not for the pinned session mutator. No runtime auto-migrations, destructive reset or concurrent migration and processing. Local tests use the same migration files on a dedicated test DB.
- Load configuration through a single Viper instance with explicit bound keys; optional local .env, environment overrides, typed validation. Keep real .env files out of git and never log DSNs.
- Coordinator verifies supported, security-patched compatible versions and pins exact module versions in go.mod/go.sum in wave 0. Do not install packages or add new direct dependencies before the implementation start gate; subsequent dependency additions require candidate approval. Do not commit tokens, URLs containing credentials, or real customer data. Local reviewer setup must not depend on Neon or a hosted account.

## Final handoff

Keep README concise: working demo/test commands, built/stubbed/cut items, three riskiest assumptions, truthful AI/tools disclosure, observed test outcomes and any limitations. Align design with implemented behavior. Preserve time for the candidate to understand and defend the design. No external submission.
