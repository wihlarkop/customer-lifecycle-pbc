package integration_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/salesforce"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/application"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/persistence/postgres"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func TestPostgreSQLSessionLockAndLoss(t *testing.T) {
	f := approvedFixture(t)
	ctx := t.Context()
	first := f.acquire()
	reader := f.reader()
	check(t, first.SeedLink(ctx, f.link))
	f.target.SetWriteScript(hubspot.WriteScenario{Outcome: hubspot.WriteAppliedResponseLost})
	f.win(sourceDealRef)
	delivery := f.notification("session-locked-win", sourceDealRef, sourceOrgRef)
	processor := f.processor(first)
	f.accept(processor, delivery)
	waiting := f.process(processor, delivery)
	assertWork(t, waiting, ports.RetryWait, "verify_terminal_write", 1)
	f.now = waiting.NextAttempt
	interrupted, err := first.BeginAttempt(ctx, delivery.Event.EventID, f.now)
	check(t, err)
	assertWork(t, interrupted, ports.Processing, "", 2)
	if interrupted.Intent == nil || interrupted.Intent.Completion != ports.CompletionTerminal {
		t.Fatalf("fixture must reach locally finalizable work before session loss: %+v", interrupted)
	}

	contender, err := postgres.Acquire(ctx, f.dsn, fixtureScope)
	if contender != nil {
		check(t, contender.Close(ctx))
	}
	if !errors.Is(err, ports.ErrConcurrentMutator) {
		t.Fatalf("competing pinned session returned %v; want lock rejection", err)
	}
	check(t, first.Close(ctx))
	second := f.acquire()
	check(t, second.CheckSession(ctx))

	basis := domain.Basis{Type: "deal_won", DealID: dealID}
	policy := domain.CustomerPolicy()
	snapshot := domain.Assessment{OrganizationID: orgID, Stage: domain.Customer, Revision: 1, Policy: policy, Basis: basis, StageConfirmedAt: f.now}
	event := domain.LifecycleEvent{
		EventID: uuid.MustParse("44fb99c2-8107-4db7-840f-78036072564d"), EventType: domain.OrganizationLifecycleChanged,
		SchemaVersion: 1, OccurredAt: f.now, CausationID: delivery.Event.EventID,
		Data: domain.LifecycleData{OrganizationID: orgID, CurrentStage: domain.Customer, Revision: 1, Policy: policy,
			Basis: basis, Reason: "policy_reconciliation", StageConfirmedAt: f.now},
	}
	if err := first.Finalize(ctx, delivery.Event.EventID, domain.Customer, &snapshot, &event, f.now); !errors.Is(err, ports.ErrSessionLost) {
		t.Fatalf("stale session finalization returned %v; want session loss", err)
	}
	if _, err := processor.Process(ctx, delivery.Event.EventID); !errors.Is(err, ports.ErrSessionLost) {
		t.Fatalf("stale processor returned %v; want session loss", err)
	}
	f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
	stillInterrupted, err := second.Work(ctx, delivery.Event.EventID)
	check(t, err)
	assertWork(t, stillInterrupted, ports.Processing, "", 2)
	assertWork(t, f.process(f.processor(second), delivery), ports.Succeeded, "observed_satisfied", 3)
	f.assertOnlyCustomerPatch()
	f.assertConfirmation(reader, delivery, f.now)
}

func TestProcessorRejectsMismatchedSessionScope(t *testing.T) {
	f := approvedFixture(t)
	ctx := t.Context()
	session := f.acquire()
	reader := f.reader()
	check(t, session.SeedLink(ctx, f.link))
	delivery := f.notification("wrong-session-scope", sourceDealRef, sourceOrgRef)
	f.accept(f.processor(session), delivery)

	otherScope := ports.Scope{SourceAccount: "other-sales", TargetAccount: "other-marketing"}
	source, err := salesforce.New(otherScope, map[uuid.UUID]salesforce.Account{
		orgID: {ID: sourceOrgRef, Website: "https://example.test", IsPersonAccount: ptr(false)},
	}, map[uuid.UUID]salesforce.Opportunity{
		dealID: {ID: sourceDealRef, AccountID: sourceOrgRef, Type: "New Business", IsClosed: wonFlags.IsClosed, IsWon: wonFlags.IsWon},
	})
	check(t, err)
	target, err := hubspot.New(otherScope, []hubspot.Company{company(targetRef, "example.test")}, map[uuid.UUID]ports.Ref{orgID: targetRef})
	check(t, err)
	misconfigured := application.New(session, otherScope, source, target, func() time.Time { return startTime })
	if _, err := misconfigured.Process(ctx, delivery.Event.EventID); !errors.Is(err, ports.ErrScope) {
		t.Fatalf("processor in a different CRM pair reused the pending event: %v", err)
	}
	after, err := session.Work(ctx, delivery.Event.EventID)
	check(t, err)
	assertWork(t, after, ports.Pending, "", 0)
	if len(target.Patches()) != 0 || len(f.target.Patches()) != 0 {
		t.Fatal("scope mismatch reached either target")
	}
	f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
}
