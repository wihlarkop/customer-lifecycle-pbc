package integration_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/application"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

const terminalEvidence = "fixture_completed_before_response_loss"

func TestTerminalWriteRecoversAfterPostgreSQLRollback(t *testing.T) {
	f := approvedFixture(t)
	ctx := t.Context()
	first := f.acquire()
	reader := f.reader()
	check(t, first.SeedLink(ctx, f.link))
	f.target.SetWriteScript(hubspot.WriteScenario{Outcome: hubspot.WriteAppliedResponseLost})
	f.win(sourceDealRef)
	delivery := f.notification("timeout-and-rollback", sourceDealRef, sourceOrgRef)
	processor := f.processor(first)
	f.accept(processor, delivery)
	waiting := f.process(processor, delivery)
	assertWork(t, waiting, ports.RetryWait, "verify_terminal_write", 1)
	if waiting.Intent == nil || waiting.Intent.Link != f.link || waiting.Intent.Policy != domain.CustomerPolicy() ||
		waiting.Intent.Desired != domain.Customer || waiting.Intent.Attempt != 1 ||
		waiting.Intent.Completion != ports.CompletionTerminal || waiting.Intent.Evidence != terminalEvidence ||
		!waiting.NextAttempt.After(f.now) {
		t.Fatalf("missing durable exact intent, completion evidence, or retry: %+v", waiting)
	}
	remote, err := f.target.ReadLifecycle(ctx, fixtureScope, targetRef)
	check(t, err)
	if remote.Stage != domain.Customer {
		t.Fatalf("fixture write did not apply before simulated response loss: %+v", remote)
	}
	f.assertOnlyCustomerPatch()
	f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
	early := f.process(processor, delivery)
	assertWork(t, early, ports.RetryWait, "verify_terminal_write", 1)

	// A deferred PostgreSQL trigger aborts COMMIT, after every local write in
	// the finalization transaction has run.
	_, err = f.sql.Exec(ctx, `CREATE FUNCTION reject_test_outbox() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'acceptance forced rollback'; END;
		$$`)
	check(t, err)
	_, err = f.sql.Exec(ctx, `CREATE CONSTRAINT TRIGGER reject_test_outbox
		AFTER INSERT ON outbox DEFERRABLE INITIALLY DEFERRED
		FOR EACH ROW EXECUTE FUNCTION reject_test_outbox()`)
	check(t, err)
	f.now = waiting.NextAttempt
	check(t, first.Close(ctx))
	second := f.acquire()
	var calls []string
	recovery := application.New(second, fixtureScope, tracedSource{f.source, &calls}, tracedTarget{f.target, &calls}, func() time.Time { return f.now })
	if _, err := recovery.Process(ctx, delivery.Event.EventID); err == nil || !strings.Contains(err.Error(), "SQLSTATE P0001") {
		t.Fatalf("expected deferred PostgreSQL commit failure, got %v", err)
	}
	assertReadOrder(t, calls)
	rolledBack, err := second.Work(ctx, delivery.Event.EventID)
	check(t, err)
	assertWork(t, rolledBack, ports.Processing, "", 2)
	if rolledBack.Intent == nil || *rolledBack.Intent != *waiting.Intent {
		t.Fatalf("rollback discarded or changed committed intent: %+v", rolledBack.Intent)
	}
	f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
	var froze, completed bool
	for _, entry := range f.audit(reader, delivery.Event.EventID) {
		if entry.LinkID != nil && *entry.LinkID == f.link.ID && entry.LinkRevision == f.link.Revision && entry.IntentAttempt == 1 {
			froze = froze || (entry.Action == "intent_frozen" && entry.Completion == ports.CompletionUnknown)
			completed = completed || (entry.Action == "completion_recorded" && entry.Completion == ports.CompletionTerminal && entry.Evidence == terminalEvidence)
		}
	}
	if !froze || !completed {
		t.Fatalf("rollback lost the durable freeze or completion audit: freeze=%v completion=%v", froze, completed)
	}

	_, err = f.sql.Exec(ctx, "UPDATE identity_links SET target_ref=$1 WHERE link_id=$2", otherTargetRef, f.link.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Fatalf("expected PostgreSQL to reject rebinding the frozen link revision, got %v", err)
	}
	_, err = f.sql.Exec(ctx, "DROP TRIGGER reject_test_outbox ON outbox")
	check(t, err)
	check(t, second.Close(ctx))

	third := f.acquire()
	calls = nil
	recovery = application.New(third, fixtureScope, tracedSource{f.source, &calls}, tracedTarget{f.target, &calls}, func() time.Time { return f.now })
	assertWork(t, f.process(recovery, delivery), ports.Succeeded, "observed_satisfied", 3)
	assertReadOrder(t, calls)
	f.assertConfirmation(reader, delivery, f.now)
	f.assertOnlyCustomerPatch()
	successes := 0
	for _, entry := range f.audit(reader, delivery.Event.EventID) {
		if entry.Action == "finalized" && entry.Status == ports.Succeeded {
			successes++
		}
	}
	if successes != 1 {
		t.Fatalf("committed finalization entries = %d; want 1", successes)
	}
}

type tracedSource struct {
	ports.Source
	calls *[]string
}

func (s tracedSource) GetDeal(ctx context.Context, scope ports.Scope, id uuid.UUID) (domain.Deal, error) {
	*s.calls = append(*s.calls, "source")
	return s.Source.GetDeal(ctx, scope, id)
}

type tracedTarget struct {
	ports.Target
	calls *[]string
}

func (h tracedTarget) ReadLifecycle(ctx context.Context, scope ports.Scope, ref ports.Ref) (ports.TargetObservation, error) {
	*h.calls = append(*h.calls, "target:"+string(ref))
	return h.Target.ReadLifecycle(ctx, scope, ref)
}

func assertReadOrder(t *testing.T, calls []string) {
	t.Helper()
	want := []string{"target:" + targetRef, "source"}
	if !slices.Equal(calls, want) {
		t.Fatalf("recovery reads = %v; want %v", calls, want)
	}
}

func TestUnresolvedEffectsRetainMutationGuard(t *testing.T) {
	cases := []struct {
		name       string
		outcome    hubspot.WriteOutcome
		completion ports.Completion
		evidence   string
		reason     string
		attempt    int
	}{
		{"source_reopened", hubspot.WriteAppliedResponseLost, ports.CompletionTerminal, terminalEvidence, "source_not_won", 2},
		{"completion_unknown_despite_customer", hubspot.WriteUnknownCompletionApplied, ports.CompletionUnknown, "fixture_completion_unknown", "completion_unknown", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := approvedFixture(t)
			ctx := t.Context()
			session := f.acquire()
			reader := f.reader()
			check(t, session.SeedLink(ctx, f.link))
			processor := f.processor(session)
			f.target.SetWriteScript(hubspot.WriteScenario{Outcome: tc.outcome})
			f.win(sourceDealRef)
			delivery := f.notification("unresolved-effect", sourceDealRef, sourceOrgRef)
			f.accept(processor, delivery)
			work := f.process(processor, delivery)
			if tc.completion == ports.CompletionTerminal {
				assertWork(t, work, ports.RetryWait, "verify_terminal_write", 1)
				f.now = work.NextAttempt
				check(t, f.source.SetOpportunityFlags(ctx, fixtureScope, sourceDealRef, openFlags))
				check(t, session.Close(ctx))
				session = f.acquire()
				var calls []string
				traced := application.New(session, fixtureScope, tracedSource{f.source, &calls}, tracedTarget{f.target, &calls}, func() time.Time { return f.now })
				work = f.process(traced, delivery)
				assertReadOrder(t, calls)
				processor = f.processor(session)
			}
			assertWork(t, work, ports.ReconciliationRequired, tc.reason, tc.attempt)
			if work.Intent == nil || work.Intent.Link != f.link || work.Intent.Completion != tc.completion ||
				work.Intent.Evidence != tc.evidence {
				t.Fatalf("unresolved intent was discarded or settled: %+v", work.Intent)
			}
			entries := f.audit(reader, delivery.Event.EventID)
			last := entries[len(entries)-1]
			if last.Status != ports.ReconciliationRequired || last.ObservedStage == nil || *last.ObservedStage != domain.Customer ||
				last.Completion != tc.completion || last.Evidence != tc.evidence || last.IntentAttempt != 1 {
				t.Fatalf("unresolved effect audit = %+v", last)
			}
			assertWork(t, f.process(processor, delivery), ports.ReconciliationRequired, tc.reason, tc.attempt)
			f.win(secondDealRef)
			next := f.notification("fresh-win-with-unresolved-effect", secondDealRef, sourceOrgRef)
			f.accept(processor, next)
			blocked := f.process(processor, next)
			assertWork(t, blocked, ports.Blocked, "unresolved_effect", 1)
			if blocked.Intent != nil {
				t.Fatalf("guarded notification froze a new intent: %+v", blocked.Intent)
			}
			f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
			f.assertNoConfirmation(reader, orgID, next.Event.EventID)
			f.assertOnlyCustomerPatch()
		})
	}
}
