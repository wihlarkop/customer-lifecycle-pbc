package application

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func (p *Processor) processFresh(ctx context.Context, work ports.Work) (ports.Work, error) {
	event := work.Event
	if !event.TriggersReconciliation() {
		return p.dispose(ctx, work, ports.Disposition{Status: ports.Skipped, Reason: "unsupported_notification"})
	}

	guarded, err := p.store.UnresolvedOther(ctx, event.Data.OrganizationID, event.EventID)
	if err != nil {
		return ports.Work{}, err
	}
	if guarded {
		return p.dispose(ctx, work, blocked("unresolved_effect", nil))
	}

	org, disposition, err := p.eligibleOrganization(ctx, event)
	if err != nil {
		return p.readFailure(ctx, work, err, disposition.Reason, nil)
	}
	if disposition.Status != "" {
		return p.dispose(ctx, work, disposition)
	}

	link, err := p.store.ActiveLink(ctx, org.ID)
	if errors.Is(err, ports.ErrNotFound) {
		return p.rejectUnapproved(ctx, work, org.Domain)
	}
	if err != nil {
		return ports.Work{}, err
	}
	valid, err := p.validLink(ctx, org.ID, link)
	if err != nil {
		return p.readFailure(ctx, work, err, "source_identity_unavailable", nil)
	}
	if !valid {
		return p.dispose(ctx, work, blocked("link_conflict", nil))
	}

	observation, err := p.target.ReadLifecycle(ctx, p.scope, link.Target)
	observedAt := p.instant()
	if err != nil {
		return p.readFailure(ctx, work, err, targetReadReason(err), nil)
	}
	if observation.Stage.Rank() < 0 {
		return p.dispose(ctx, work, blocked("invalid_lifecycle_mapping", nil))
	}
	if domainsConflict(org.Domain, observation.Domain) {
		return p.dispose(ctx, work, blocked("link_conflict", &observation.Stage))
	}
	current, err := p.assessment(ctx, org.ID)
	if err != nil {
		return ports.Work{}, err
	}
	if observation.Stage.Rank() < current.Stage.Rank() {
		return p.dispose(ctx, work, blocked("stage_regression", &observation.Stage))
	}
	if observation.Stage.SatisfiesPolicy() {
		return p.confirm(ctx, work, observation.Stage, current, observedAt)
	}
	return p.dispatch(ctx, work, link)
}

// eligibleOrganization re-reads authoritative source data. The notification
// requests reconciliation; its historical transition is never used as evidence.
func (p *Processor) eligibleOrganization(
	ctx context.Context, event domain.DealEvent,
) (domain.Organization, ports.Disposition, error) {
	deal, err := p.source.GetDeal(ctx, p.scope, event.Data.DealID)
	if err != nil {
		return domain.Organization{}, blocked("source_deal_unavailable", nil), err
	}
	if deal.ID != event.Data.DealID || deal.OrganizationID != event.Data.OrganizationID {
		return domain.Organization{}, blocked("source_association_mismatch", nil), nil
	}
	org, err := p.source.GetOrganization(ctx, p.scope, event.Data.OrganizationID)
	if err != nil {
		return domain.Organization{}, blocked("source_organization_unavailable", nil), err
	}
	if org.ID != event.Data.OrganizationID {
		return domain.Organization{}, blocked("source_association_mismatch", nil), nil
	}

	if !deal.Outcome.Valid() {
		return domain.Organization{}, blocked("unknown_deal_outcome", nil), nil
	}
	switch deal.Kind {
	case domain.NewBusiness, domain.Renewal, domain.NonCommercial:
	default:
		return domain.Organization{}, blocked("unknown_deal_kind", nil), nil
	}
	switch org.Kind {
	case domain.Business, domain.Individual:
	default:
		return domain.Organization{}, blocked("unknown_organization_kind", nil), nil
	}

	switch {
	case deal.Outcome != domain.Won:
		return domain.Organization{}, ports.Disposition{Status: ports.Skipped, Reason: "source_not_won"}, nil
	case deal.Kind != domain.NewBusiness:
		return domain.Organization{}, ports.Disposition{Status: ports.Skipped, Reason: "ineligible_deal_kind"}, nil
	case org.Kind != domain.Business:
		return domain.Organization{}, ports.Disposition{Status: ports.Skipped, Reason: "ineligible_organization_kind"}, nil
	default:
		return org, ports.Disposition{}, nil
	}
}

func (p *Processor) validLink(ctx context.Context, orgID uuid.UUID, link ports.Link) (bool, error) {
	if link.OrganizationID != orgID || link.ID == uuid.Nil || link.Revision < 1 || link.Source == "" ||
		link.Target == "" || strings.TrimSpace(link.ApprovedBy) == "" || link.ApprovedAt.IsZero() {
		return false, nil
	}
	ref, err := p.source.OrganizationRef(ctx, p.scope, orgID)
	return ref == link.Source, err
}

func (p *Processor) rejectUnapproved(ctx context.Context, work ports.Work, host domain.Domain) (ports.Work, error) {
	reason := "unresolved"
	if host != "" {
		candidates, err := p.target.FindCandidates(ctx, p.scope, host)
		if err != nil {
			return p.readFailure(ctx, work, err, "candidate_lookup_failed", nil)
		}
		switch len(candidates) {
		case 0:
		case 1:
			reason = "approval_required"
		default:
			reason = "ambiguous"
		}
	}
	return p.dispose(ctx, work, blocked(reason, nil))
}

func (p *Processor) assessment(ctx context.Context, orgID uuid.UUID) (domain.Assessment, error) {
	current, err := p.store.Assessment(ctx, orgID)
	if errors.Is(err, ports.ErrNotFound) {
		return domain.Assessment{}, nil
	}
	if err == nil && (current.OrganizationID != orgID || current.Policy != domain.CustomerPolicy() ||
		current.Revision < 1 || !current.Stage.SatisfiesPolicy()) {
		return domain.Assessment{}, fmt.Errorf("%w: invalid stored assessment", ports.ErrMapping)
	}
	return current, err
}

func blocked(reason string, stage *domain.Stage) ports.Disposition {
	return ports.Disposition{Status: ports.Blocked, Reason: reason, ObservedStage: stage}
}

func domainsConflict(source, target domain.Domain) bool {
	return source != "" && target != "" && source != target
}

func targetReadReason(err error) string {
	switch {
	case errors.Is(err, ports.ErrNotFound):
		return "target_missing"
	case errors.Is(err, ports.ErrOutsidePolicy):
		return "stage_outside_policy"
	case errors.Is(err, ports.ErrMapping):
		return "invalid_lifecycle_mapping"
	default:
		return "target_lifecycle_unavailable"
	}
}
