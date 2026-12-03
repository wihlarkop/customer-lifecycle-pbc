package application

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func (p *Processor) dispatch(ctx context.Context, work ports.Work, link ports.Link) (ports.Work, error) {
	intent := ports.Intent{
		Link:       link,
		Policy:     domain.CustomerPolicy(),
		Desired:    domain.Customer,
		Attempt:    work.Attempt,
		Completion: ports.CompletionUnknown,
	}
	eventID := work.Event.EventID
	if err := p.store.Freeze(ctx, eventID, intent, p.instant()); err != nil {
		return ports.Work{}, err
	}
	if err := p.store.CheckSession(ctx); err != nil {
		return ports.Work{}, err
	}

	result, writeErr := p.target.SetLifecycle(ctx, p.scope, intent.Link.Target, intent.Desired)
	// Completion is supplied independently of the observed target state.
	if strings.TrimSpace(result.Evidence) == "" ||
		(result.Completion != ports.CompletionTerminal && result.Completion != ports.CompletionNoEffect &&
			result.Completion != ports.CompletionUnknown) {
		result = ports.WriteResult{Completion: ports.CompletionUnknown, Evidence: "completion_unknown"}
	}
	now := p.instant()
	disposition := ports.Disposition{Status: ports.Processing, Reason: "verify_original_target"}
	switch {
	case result.Completion == ports.CompletionTerminal && writeErr != nil:
		disposition = retry(work, now, writeErr, "verify_terminal_write")
	case result.Completion == ports.CompletionNoEffect:
		if writeErr == nil {
			writeErr = ports.ErrPermanent
		}
		disposition = failureDisposition(work, now, writeErr, "write_rejected", nil)
	}

	if err := p.store.RecordCompletion(ctx, eventID, result, disposition, now); err != nil {
		return ports.Work{}, err
	}
	if disposition.Status != ports.Processing {
		return p.store.Work(ctx, eventID)
	}
	intent.Completion, intent.Evidence = result.Completion, result.Evidence
	work.Intent = &intent
	return p.reconcile(ctx, work)
}

// reconcile reads the frozen target before looking at current source or link
// state. Verification never dispatches an additional mutation.
func (p *Processor) reconcile(ctx context.Context, work ports.Work) (ports.Work, error) {
	intent := work.Intent
	observation, err := p.target.ReadLifecycle(ctx, p.scope, intent.Link.Target)
	observedAt := p.instant()
	if err != nil {
		return p.readFailure(ctx, work, err, targetReadReason(err), nil)
	}
	if observation.Stage.Rank() < 0 {
		return p.unresolved(ctx, work, "invalid_lifecycle_mapping", nil)
	}
	stage := &observation.Stage
	if intent.Completion != ports.CompletionTerminal {
		return p.unresolved(ctx, work, "completion_unknown", stage)
	}
	if intent.Policy != domain.CustomerPolicy() || intent.Desired != domain.Customer {
		return p.unresolved(ctx, work, "intent_policy_conflict", stage)
	}
	if !observation.Stage.SatisfiesPolicy() {
		return p.unresolved(ctx, work, "target_not_satisfied", stage)
	}

	org, disposition, err := p.eligibleOrganization(ctx, work.Event)
	if err != nil {
		return p.readFailure(ctx, work, err, disposition.Reason, stage)
	}
	if disposition.Status != "" {
		return p.unresolved(ctx, work, disposition.Reason, stage)
	}

	active, err := p.store.ActiveLink(ctx, org.ID)
	if errors.Is(err, ports.ErrNotFound) {
		return p.unresolved(ctx, work, "link_changed", stage)
	}
	if err != nil {
		return ports.Work{}, err
	}
	if !sameLink(active, intent.Link) {
		return p.unresolved(ctx, work, "link_changed", stage)
	}
	valid, err := p.validLink(ctx, org.ID, active)
	if err != nil {
		return p.readFailure(ctx, work, err, "source_identity_unavailable", stage)
	}
	if !valid || domainsConflict(org.Domain, observation.Domain) {
		return p.unresolved(ctx, work, "link_conflict", stage)
	}
	current, err := p.assessment(ctx, org.ID)
	if err != nil {
		return ports.Work{}, err
	}
	if observation.Stage.Rank() < current.Stage.Rank() {
		return p.unresolved(ctx, work, "stage_regression", stage)
	}
	return p.confirm(ctx, work, observation.Stage, current, observedAt)
}

func sameLink(current, frozen ports.Link) bool {
	return current.ID == frozen.ID && current.Revision == frozen.Revision &&
		current.OrganizationID == frozen.OrganizationID && current.Source == frozen.Source &&
		current.Target == frozen.Target && current.ApprovedBy == frozen.ApprovedBy &&
		current.ApprovedAt.Equal(frozen.ApprovedAt)
}

func (p *Processor) unresolved(ctx context.Context, work ports.Work, reason string, stage *domain.Stage) (ports.Work, error) {
	return p.dispose(ctx, work, ports.Disposition{
		Status: ports.ReconciliationRequired, Reason: reason, ObservedStage: stage,
	})
}

func (p *Processor) readFailure(
	ctx context.Context, work ports.Work, err error, reason string, stage *domain.Stage,
) (ports.Work, error) {
	if ctx.Err() != nil {
		return ports.Work{}, ctx.Err()
	}
	return p.dispose(ctx, work, failureDisposition(work, p.instant(), err, reason, stage))
}

func failureDisposition(
	work ports.Work, now time.Time, err error, reason string, stage *domain.Stage,
) ports.Disposition {
	var transient *ports.Transient
	if errors.As(err, &transient) && work.Attempt < maxAttempts {
		disposition := retry(work, now, err, reason)
		disposition.ObservedStage = stage
		return disposition
	}
	if unsettledIntent(work) {
		return ports.Disposition{Status: ports.ReconciliationRequired, Reason: reason, ObservedStage: stage}
	}
	if transient != nil {
		return ports.Disposition{Status: ports.DeadLetter, Reason: "attempts_exhausted", ObservedStage: stage}
	}
	if errors.Is(err, ports.ErrMapping) || errors.Is(err, ports.ErrOutsidePolicy) ||
		errors.Is(err, ports.ErrNotFound) || errors.Is(err, ports.ErrScope) {
		return blocked(reason, stage)
	}
	return ports.Disposition{Status: ports.DeadLetter, Reason: reason, ObservedStage: stage}
}

func retry(work ports.Work, now time.Time, err error, reason string) ports.Disposition {
	// Stable event-derived jitter makes retries deterministic for a given event.
	jitter := time.Duration(work.Event.EventID[0]) * time.Millisecond
	delay := (time.Second << uint(work.Attempt-1)) + jitter
	var transient *ports.Transient
	if errors.As(err, &transient) && transient.RetryAfter > delay {
		delay = transient.RetryAfter
	}
	return ports.Disposition{Status: ports.RetryWait, Reason: reason, NextAttempt: now.Add(delay)}
}
