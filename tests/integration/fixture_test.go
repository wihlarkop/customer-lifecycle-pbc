package integration_test

import (
	"context"
	"errors"
	"maps"
	"net"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/salesforce"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/application"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/persistence/postgres"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

var (
	fixtureScope = ports.Scope{SourceAccount: "acceptance-sales", TargetAccount: "acceptance-marketing"}
	orgID        = uuid.MustParse("782b0ce0-4fb5-40d0-81c0-8acb9b51d0a1")
	otherOrgID   = uuid.MustParse("39fb37ef-c129-44a6-af5d-f3664a65091e")
	dealID       = uuid.MustParse("8748b037-fd2b-4f6a-8fb3-8f915a4ecceb")
	secondDealID = uuid.MustParse("7633da64-c8c7-4325-87f0-988d60e14fd3")
	linkID       = uuid.MustParse("53180816-9aea-4b93-beca-aa9e302a9c3d")
	startTime    = time.Date(2026, 12, 4, 8, 0, 0, 0, time.UTC)
	openFlags    = salesforce.OutcomeFlags{IsClosed: ptr(false), IsWon: ptr(false)}
	wonFlags     = salesforce.OutcomeFlags{IsClosed: ptr(true), IsWon: ptr(true)}
)

const (
	sourceOrgRef   = "account-fixture"
	otherOrgRef    = "account-unlinked"
	sourceDealRef  = "opportunity-one"
	secondDealRef  = "opportunity-two"
	targetRef      = "company-approved"
	otherTargetRef = "company-candidate"
)

func ptr[T any](value T) *T { return &value }

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// Each case migrates a unique schema in a required disposable local database.
func testDatabase(t *testing.T) (string, *pgx.Conn) {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if strings.TrimSpace(raw) == "" {
		t.Fatal("TEST_DATABASE_URL is required for PostgreSQL integration tests")
	}
	dsn, err := url.Parse(raw)
	if err != nil || (dsn.Scheme != "postgres" && dsn.Scheme != "postgresql") || dsn.Path != "/lifecycle_test" || !loopback(dsn.Hostname()) {
		t.Fatal("TEST_DATABASE_URL must point to the dedicated loopback lifecycle_test database")
	}
	cfg, err := pgx.ParseConfig(raw)
	if err != nil || cfg.Database != "lifecycle_test" || !loopback(cfg.Host) {
		t.Fatal("TEST_DATABASE_URL must resolve to the dedicated loopback lifecycle_test database")
	}
	for _, fallback := range cfg.Fallbacks {
		if !loopback(fallback.Host) {
			t.Fatal("TEST_DATABASE_URL must use only loopback hosts")
		}
	}

	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal("could not connect to PostgreSQL via TEST_DATABASE_URL")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		check(t, admin.Close(ctx))
	})
	schema := "acceptance_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	identifier := pgx.Identifier{schema}.Sanitize()
	_, err = admin.Exec(ctx, "CREATE SCHEMA "+identifier)
	check(t, err)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+identifier+" CASCADE"); err != nil {
			t.Error("could not remove test-owned schema")
		}
	})
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	scoped := dsn.String()
	check(t, postgres.Migrate(ctx, scoped))

	// Used only to induce a database failure or inspect constraints when the
	// public workflow/read interfaces do not expose those operations.
	commands, err := pgx.Connect(ctx, scoped)
	if err != nil {
		t.Fatal("could not connect to test schema")
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		check(t, commands.Close(ctx))
	})
	return scoped, commands
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || (ip != nil && ip.IsLoopback())
}

type fixture struct {
	t      *testing.T
	dsn    string
	sql    *pgx.Conn
	now    time.Time
	source *salesforce.Adapter
	target *hubspot.Adapter
	link   ports.Link
}

func newFixture(t *testing.T, person *bool, dealType string, companies []hubspot.Company) *fixture {
	t.Helper()
	dsn, commands := testDatabase(t)
	source, err := salesforce.New(fixtureScope,
		map[uuid.UUID]salesforce.Account{
			orgID:      {ID: sourceOrgRef, Name: "Acceptance business", Website: "https://www.example.test./detail", Industry: "Technology", IsPersonAccount: person},
			otherOrgID: {ID: otherOrgRef, Name: "Acceptance other business", Website: "https://another.example.test", IsPersonAccount: ptr(false)},
		},
		map[uuid.UUID]salesforce.Opportunity{
			dealID:       {ID: sourceDealRef, AccountID: sourceOrgRef, Name: "First deal", Type: dealType, IsClosed: openFlags.IsClosed, IsWon: openFlags.IsWon},
			secondDealID: {ID: secondDealRef, AccountID: sourceOrgRef, Name: "Second deal", Type: "New Business", IsClosed: openFlags.IsClosed, IsWon: openFlags.IsWon},
		},
	)
	check(t, err)
	target, err := hubspot.New(fixtureScope, companies, map[uuid.UUID]ports.Ref{orgID: targetRef})
	check(t, err)
	return &fixture{
		t: t, dsn: dsn, sql: commands, now: startTime, source: source, target: target,
		link: ports.Link{ID: linkID, Revision: 1, OrganizationID: orgID, Source: sourceOrgRef, Target: targetRef,
			ApprovedBy: "fixture-steward", ApprovedAt: startTime.Add(-time.Hour)},
	}
}

func company(ref, host string) hubspot.Company {
	return hubspot.Company{
		ID: ref, Name: "Marketing fixture", Domain: host, Industry: "FINANCIAL_SERVICES", Business: true,
		LifecycleStagePresent: true, LifecycleStage: ptr("lead"),
	}
}

func approvedFixture(t *testing.T) *fixture {
	t.Helper()
	return newFixture(t, ptr(false), "New Business", []hubspot.Company{
		company(targetRef, "example.test"), company(otherTargetRef, "www.example.test"),
	})
}

func (f *fixture) acquire() *postgres.Session {
	f.t.Helper()
	session, err := postgres.Acquire(f.t.Context(), f.dsn, fixtureScope)
	check(f.t, err)
	f.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		check(f.t, session.Close(ctx))
	})
	return session
}

func (f *fixture) reader() *postgres.Reader {
	f.t.Helper()
	reader, err := postgres.OpenReader(f.t.Context(), f.dsn, fixtureScope)
	check(f.t, err)
	f.t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		check(f.t, reader.Close(ctx))
	})
	return reader
}

func (f *fixture) processor(store *postgres.Session) *application.Processor {
	return application.New(store, fixtureScope, f.source, f.target, func() time.Time { return f.now })
}

func (f *fixture) notification(delivery, opportunity, account string) ports.Ingress {
	f.t.Helper()
	notice, err := f.source.Normalize(f.t.Context(), fixtureScope, salesforce.Notification{
		DeliveryID: delivery, OpportunityID: opportunity, AccountID: account, Previous: &openFlags, Current: wonFlags,
		OccurredAt: f.now.Add(-time.Minute),
	})
	check(f.t, err)
	return notice
}

func (f *fixture) win(opportunity string) {
	f.t.Helper()
	check(f.t, f.source.SetOpportunityFlags(f.t.Context(), fixtureScope, opportunity, wonFlags))
}

func (f *fixture) accept(processor *application.Processor, ingress ports.Ingress) ports.Work {
	f.t.Helper()
	work, err := processor.Accept(f.t.Context(), ingress)
	check(f.t, err)
	if work.Event.EventID != ingress.Event.EventID {
		f.t.Fatalf("accepted event = %v; want %v", work.Event.EventID, ingress.Event.EventID)
	}
	return work
}

func (f *fixture) process(processor *application.Processor, ingress ports.Ingress) ports.Work {
	f.t.Helper()
	work, err := processor.Process(f.t.Context(), ingress.Event.EventID)
	check(f.t, err)
	return work
}

func (f *fixture) audit(reader ports.Inspection, eventID uuid.UUID) []ports.AuditEntry {
	f.t.Helper()
	entries, err := reader.Audit(f.t.Context(), eventID, uuid.Nil)
	check(f.t, err)
	if len(entries) == 0 {
		f.t.Fatalf("no audit for accepted event %s", eventID)
	}
	return entries
}

func assertWork(t *testing.T, work ports.Work, status ports.Status, reason string, attempt int) {
	t.Helper()
	if work.Status != status || work.Reason != reason || work.Attempt != attempt {
		t.Fatalf("work disposition = %q, %q, attempt %d; want %q, %q, attempt %d",
			work.Status, work.Reason, work.Attempt, status, reason, attempt)
	}
}

func (f *fixture) assertNoConfirmation(reader ports.Inspection, org, event uuid.UUID) {
	f.t.Helper()
	if _, err := reader.Assessment(f.t.Context(), org); !errors.Is(err, ports.ErrNotFound) {
		f.t.Fatalf("projection without confirmation: %v", err)
	}
	outbox, err := reader.Outbox(f.t.Context(), org)
	check(f.t, err)
	if len(outbox) != 0 {
		f.t.Fatalf("outbox without confirmation: %+v", outbox)
	}
	for _, entry := range f.audit(reader, event) {
		if entry.Status == ports.Succeeded || entry.Action == "finalized" {
			f.t.Fatalf("success audit without confirmation: %+v", entry)
		}
	}
}

func (f *fixture) assertOnlyCustomerPatch() {
	f.t.Helper()
	patches := f.target.Patches()
	if len(patches) != 1 || patches[0].CompanyID != targetRef ||
		!maps.Equal(patches[0].Properties, map[string]string{"lifecyclestage": "customer"}) {
		f.t.Fatalf("expected exactly one targeted customer patch, got %+v", patches)
	}
}

func (f *fixture) assertConfirmation(reader ports.Inspection, ingress ports.Ingress, at time.Time) (domain.Assessment, domain.LifecycleEvent) {
	f.t.Helper()
	snapshot, err := reader.Assessment(f.t.Context(), orgID)
	check(f.t, err)
	basis := domain.Basis{Type: "deal_won", DealID: ingress.Event.Data.DealID}
	wantSnapshot := domain.Assessment{OrganizationID: orgID, Stage: domain.Customer, Revision: 1, Policy: domain.CustomerPolicy(), Basis: basis, StageConfirmedAt: at}
	if snapshot != wantSnapshot {
		f.t.Fatalf("canonical assessment = %+v; want %+v", snapshot, wantSnapshot)
	}
	events, err := reader.Outbox(f.t.Context(), orgID)
	check(f.t, err)
	if len(events) != 1 {
		f.t.Fatalf("outbox row count = %d; want 1", len(events))
	}
	event := events[0]
	wantData := domain.LifecycleData{
		OrganizationID: orgID, CurrentStage: domain.Customer, Revision: 1, Policy: domain.CustomerPolicy(), Basis: basis,
		Reason: "policy_reconciliation", StageConfirmedAt: at,
	}
	if event.EventID == uuid.Nil || event.EventType != domain.OrganizationLifecycleChanged || event.SchemaVersion != 1 ||
		event.CausationID != ingress.Event.EventID || event.Data != wantData || event.OccurredAt.Before(at) {
		f.t.Fatalf("canonical event = %+v; want revision 1 with %+v", event, wantData)
	}
	return snapshot, event
}
