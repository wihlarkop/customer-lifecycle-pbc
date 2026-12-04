# Customer Identity & Lifecycle

A Go/PostgreSQL PBC that reconciles an eligible Salesforce deal win into HubSpot company lifecycle stage under the provisional `customer-lifecycle` v1 policy. Both CRM adapters use synthetic in-memory fixtures; only an approved scoped identity link authorizes a write.

## Run and verify

From the repository root, with Docker and the Compose plugin:

```sh
docker compose run --build --rm app migrate
docker compose run --rm app demo
docker compose run --rm app read --org b2ef27b4-38e8-4b44-b81e-23952502fd13
docker compose run --rm app audit --event 4020bbba-8245-5e78-80d5-e347304162b7
docker compose run --build --rm tests
```

Help: `docker compose run --rm --no-deps app --help` after building. Data commands emit JSON on stdout, diagnostics on stderr. If database startup interrupts migration, wait for `db` to be healthy and rerun `migrate` before `demo`.

A fresh demo shows open → won, lead → customer, one approved link, one fixture PATCH, five audit entries, customer revision 1 and one committed outbox event. Duplicate delivery returns the same receipt; a completed rerun reads stored results. The CLI can resume before dispatch. Inspect the audit for a possibly outstanding write after interruption: each CLI invocation has fresh CRM fixture state.

### Host Go alternative (PowerShell)

Use a patched Go 1.26 or newer.

```powershell
docker compose up -d --wait db test-db
if (!(Test-Path .env)) { Copy-Item .env.example .env }
go run . migrate
go run . demo
go mod verify
go build -mod=readonly ./...
go vet -mod=readonly ./...
$env:TEST_DATABASE_URL = 'postgresql://lifecycle:lifecycle_local@127.0.0.1:55434/lifecycle_test?sslmode=disable'
go test -mod=readonly -count=1 ./...
```

POSIX: use `cp .env.example .env` for first-time setup and `export TEST_DATABASE_URL=...`. Use the same read/audit flags as above with `go run .`. Environment overrides `.env`; the mutator needs a direct session. Default loopback ports are 55433 (demo) and 55434 (test); override with `LIFECYCLE_DEMO_PORT` / `LIFECYCLE_TEST_PORT` and match host connection URLs.

Tests require a separate local `lifecycle_test` database, apply migrations in isolated per-test schemas and fail if unavailable. Build, vet, module checks, adapter contract tests and seven PostgreSQL integration tests passed; the Compose demo, reads, audit and rerun were verified with Go 1.26.11 and PostgreSQL 16.16.

## Scope

- **Built:** typed adapters, approved identity resolution, durable inbox/deduplication, pinned mutator, frozen write intent and completion evidence, atomic assessment/audit/outbox finalization, CLI consumer.
- **Stubbed:** CRM API behavior (including response loss); recovery uses a fresh processor sharing the same fake CRM state, not persistent vendor fixtures across OS process restarts.
- **Cut:** REST transport, broker delivery, live connectors, general replay, profile/contact/lead sync and production infrastructure. Outbox rows are not proof of delivery.

## Three riskiest assumptions

1. One managed B2B account per organization; a steward must verify identity evidence before approving a link.
2. An eligible current won deal permits promotion under the provisional policy; signatures and purchases need distinct evidence.
3. The fake terminal-completion marker is fixture-only. Live uncertainty and portal automation need approved reconciliation and sandbox validation.

## Design and AI disclosure

Start with [DESIGN.md](DESIGN.md) and [CONTEXT.md](CONTEXT.md). Further detail: [decisions](docs/design/architecture-decisions.md), [model and mappings](docs/design/canonical-model-and-mapping.md), [contracts and operations](docs/design/contracts-and-operations.md), [implementation guide](docs/development/implementation-plan.md).

The candidate made and discussed the design decisions with ChatGPT; independent AI reviewers examined the design and implementation. Codex implemented the slice and ran the checks above. The candidate personally ran the Docker Compose demo twice and the automated test suite in an isolated Compose project, confirming one fixture PATCH after duplicate delivery, unchanged revision and outbox on rerun, and passing contract and PostgreSQL integration tests.
