// Package application reconciles eligible deal notifications against the
// current state of approved lifecycle targets.
package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

const maxAttempts = 3

// Processor uses the caller's exclusively held, pinned mutation session.
type Processor struct {
	store  ports.Mutations
	scope  ports.Scope
	source ports.Source
	target ports.Target
	now    func() time.Time
}

func New(store ports.Mutations, scope ports.Scope, source ports.Source, target ports.Target, now func() time.Time) *Processor {
	if now == nil {
		now = time.Now
	}
	return &Processor{store: store, scope: scope, source: source, target: target, now: now}
}

func (p *Processor) Accept(ctx context.Context, ingress ports.Ingress) (ports.Work, error) {
	if !p.scope.Valid() || p.scope != p.store.Scope() || ingress.Scope != p.scope {
		return ports.Work{}, ports.ErrScope
	}
	if strings.TrimSpace(ingress.Key) == "" {
		return ports.Work{}, fmt.Errorf("%w: missing ingress identity", ports.ErrMapping)
	}
	if err := ingress.Event.Validate(); err != nil {
		return ports.Work{}, fmt.Errorf("%w: %v", ports.ErrMapping, err)
	}
	return p.store.Accept(ctx, ingress, p.instant())
}

// Process handles one inbox entry. Calling it again after the due time or
// interruption resumes that entry using the state already committed locally.
func (p *Processor) Process(ctx context.Context, eventID uuid.UUID) (ports.Work, error) {
	if !p.scope.Valid() || p.scope != p.store.Scope() {
		return ports.Work{}, ports.ErrScope
	}
	if eventID == uuid.Nil {
		return ports.Work{}, fmt.Errorf("%w: missing event ID", ports.ErrMapping)
	}
	work, err := p.store.Work(ctx, eventID)
	if err != nil {
		return ports.Work{}, err
	}
	if work.Event.EventID != eventID {
		return ports.Work{}, fmt.Errorf("%w: inbox event ID mismatch", ports.ErrMapping)
	}
	if err := work.Event.Validate(); err != nil {
		return ports.Work{}, err
	}

	now := p.instant()
	switch work.Status {
	case ports.Succeeded, ports.Skipped, ports.Blocked, ports.DeadLetter, ports.ReconciliationRequired:
		return work, nil
	case ports.RetryWait:
		if now.Before(work.NextAttempt) {
			return work, nil
		}
	case ports.Pending, ports.Processing:
	default:
		return ports.Work{}, fmt.Errorf("%w: invalid inbox status", ports.ErrMapping)
	}

	// A dispatched attempt at the limit may still be verified read-only.
	if work.Attempt >= maxAttempts && !unsettledIntent(work) {
		return p.dispose(ctx, work, ports.Disposition{Status: ports.DeadLetter, Reason: "attempts_exhausted"})
	}
	work, err = p.store.BeginAttempt(ctx, eventID, now)
	if err != nil {
		return ports.Work{}, err
	}
	if unsettledIntent(work) {
		return p.reconcile(ctx, work)
	}
	return p.processFresh(ctx, work)
}

func unsettledIntent(work ports.Work) bool {
	return work.Intent != nil && work.Intent.Completion != ports.CompletionNoEffect
}

func (p *Processor) dispose(ctx context.Context, work ports.Work, disposition ports.Disposition) (ports.Work, error) {
	if err := p.store.Dispose(ctx, work.Event.EventID, disposition, p.instant()); err != nil {
		return ports.Work{}, err
	}
	return p.store.Work(ctx, work.Event.EventID)
}

func (p *Processor) instant() time.Time {
	// PostgreSQL stores instants at microsecond precision. Use the same value in
	// the persisted projection and in the canonical event.
	return p.now().UTC().Truncate(time.Microsecond)
}

func (p *Processor) confirm(
	ctx context.Context,
	work ports.Work,
	stage domain.Stage,
	current domain.Assessment,
	observedAt time.Time,
) (ports.Work, error) {
	if !stage.SatisfiesPolicy() || stage.Rank() < current.Stage.Rank() {
		return ports.Work{}, fmt.Errorf("%w: invalid confirmed stage", ports.ErrMapping)
	}
	var assessment *domain.Assessment
	var event *domain.LifecycleEvent
	now := p.instant()
	if current.Revision == 0 || current.Stage != stage {
		assessment, event = nextRevision(work.Event, current, stage, observedAt, now)
	}
	if err := p.store.Finalize(ctx, work.Event.EventID, stage, assessment, event, now); err != nil {
		return ports.Work{}, err
	}
	return p.store.Work(ctx, work.Event.EventID)
}

func nextRevision(
	source domain.DealEvent,
	current domain.Assessment,
	stage domain.Stage,
	observedAt, now time.Time,
) (*domain.Assessment, *domain.LifecycleEvent) {
	var previous *domain.Stage
	if current.Revision > 0 {
		previous = &current.Stage
	}
	assessment := &domain.Assessment{
		OrganizationID:   source.Data.OrganizationID,
		Stage:            stage,
		Revision:         current.Revision + 1,
		Policy:           domain.CustomerPolicy(),
		Basis:            domain.Basis{Type: "deal_won", DealID: source.Data.DealID},
		StageConfirmedAt: observedAt,
	}
	eventName := fmt.Sprintf("%s/%s/%d/%d", domain.OrganizationLifecycleChanged,
		assessment.Policy.ID, assessment.Policy.Version, assessment.Revision)
	event := &domain.LifecycleEvent{
		EventID:       uuid.NewSHA1(assessment.OrganizationID, []byte(eventName)),
		EventType:     domain.OrganizationLifecycleChanged,
		SchemaVersion: domain.SchemaV1,
		OccurredAt:    now,
		CausationID:   source.EventID,
		Data: domain.LifecycleData{
			OrganizationID:   assessment.OrganizationID,
			PreviousStage:    previous,
			CurrentStage:     assessment.Stage,
			Revision:         assessment.Revision,
			Policy:           assessment.Policy,
			Basis:            assessment.Basis,
			Reason:           "policy_reconciliation",
			StageConfirmedAt: assessment.StageConfirmedAt,
		},
	}
	return assessment, event
}
