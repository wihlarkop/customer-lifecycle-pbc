# Customer Identity & Lifecycle

A Go and PostgreSQL take-home slice that reconciles an eligible Salesforce deal win into HubSpot company lifecycle stage under the provisional `customer-lifecycle` v1 policy. Both CRMs use synthetic in-memory fixtures. An approved scoped identity link authorizes the promotion. Domain matches require steward approval.

## Run the demo

Use Docker with the Compose plugin. Run these commands from the repository root. Compose starts the required local databases and builds the Go code in containers.

```sh
docker compose run --build --rm app migrate
docker compose run --rm app demo
docker compose run --rm app read --org b2ef27b4-38e8-4b44-b81e-23952502fd13
docker compose run --rm app audit --event 4020bbba-8245-5e78-80d5-e347304162b7
docker compose run --build --rm tests
```

Use `docker compose run --rm --no-deps app --help` to list commands once the image is built. Successful data commands emit JSON on stdout. Diagnostics go to stderr.

On a fresh demo database, the report shows the native deal moving from open to won and the company from lead to customer. It includes the approved link, one `lifecyclestage` PATCH, and five audit entries from intake through finalization. The duplicate returns the same receipt and leaves the PATCH count at one. An independent PostgreSQL connection reads customer revision 1 and committed outbox event `dd8f9476-22df-5171-b03e-ad2ed00a761b`. A completed demo rerun reads the stored result. The demo can resume work before dispatch. Inspect audit for an interrupted run with a possible outstanding write because native fixture state lives within each invocation.

## Run with host Go

Use a patched Go 1.26 or newer. These commands use PowerShell.

```powershell
docker compose up -d --wait db test-db
if (!(Test-Path .env)) { Copy-Item .env.example .env }
go run . migrate
go run . demo
go run . read --org b2ef27b4-38e8-4b44-b81e-23952502fd13
go run . audit --event 4020bbba-8245-5e78-80d5-e347304162b7
```

In a POSIX shell use `cp .env.example .env` for first-time setup. Environment variables override `.env`. Run migrations before starting the processor. The mutator requires a direct PostgreSQL session.

Compose publishes the demo and test databases on loopback ports 55433 and 55434. If a port is occupied, set `LIFECYCLE_DEMO_PORT` or `LIFECYCLE_TEST_PORT` and use the matching port in your host connection URL.

## Verify with host Go

```powershell
go mod verify
go build -mod=readonly ./...
go vet -mod=readonly ./...
$env:TEST_DATABASE_URL = 'postgresql://lifecycle:lifecycle_local@127.0.0.1:55434/lifecycle_test?sslmode=disable'
go test -mod=readonly -count=1 ./...
```

In a POSIX shell set the same URL with `export TEST_DATABASE_URL=...`. The integration suite requires the separate loopback `lifecycle_test` database, migrates a fresh schema per case, and fails explicitly if the database is unavailable. The Compose test runner connects over loopback inside the test database's network namespace. The suites exercise mapping, idempotency, eligibility, identity conflicts, uncertain effects, PostgreSQL rollback and recovery, and two-session lock loss.

The Compose run passed the adapter contract suite and all seven PostgreSQL integration tests with Go 1.26.11 and PostgreSQL 16.16. The same run verified the fresh demo, canonical read, both audit selectors and the completed-demo rerun.

## Scope and assumptions

The slice includes canonical CLI reads, scoped intake and deduplication, a pinned mutator session, durable write-intent and completion evidence, and atomic assessment, inbox, audit, and outbox writes. REST, broker delivery, live CRM connectors, general replay, and production operations stay in the [design](DESIGN.md). Recovery tests use a fresh processor with the same in-memory CRM fixture state. The outbox records committed events for inspection.

- One business account maps to an organization in this scope. Data stewards need independent evidence to approve its scoped cross-reference.
- A current eligible won deal permits marketing-stage promotion under the provisional policy. Signatures and purchases need their own evidence.
- The scripted terminal marker is fixture-only. Real vendor uncertainty and portal automation need a live reconciliation and approval process before enabling writes.

ChatGPT helped draft the design, and independent AI reviewers examined it. Codex implemented the slice and ran the checks above. Candidate review is pending.
