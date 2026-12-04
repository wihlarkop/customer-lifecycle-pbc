package salesforce

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

// Notification is a synthetic per-record delivery. Its stable fixture delivery
// ID is supplied by the fixture producer.
type Notification struct {
	DeliveryID    string
	OpportunityID string
	AccountID     string
	Previous      *OutcomeFlags
	Current       OutcomeFlags
	OccurredAt    time.Time
}

// Normalize translates the notification as received. The application reads
// the authoritative Opportunity separately to determine current eligibility.
func (a *Adapter) Normalize(ctx context.Context, scope ports.Scope, notice Notification) (ports.Ingress, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return ports.Ingress{}, err
	}
	if strings.TrimSpace(notice.DeliveryID) == "" || notice.OccurredAt.IsZero() {
		return ports.Ingress{}, fmt.Errorf("missing fixture delivery identity or occurrence time: %w", ports.ErrMapping)
	}
	dealID, knownDeal := a.dealIDs[notice.OpportunityID]
	organizationID, knownOrganization := a.accountIDs[notice.AccountID]
	if !knownDeal || !knownOrganization {
		return ports.Ingress{}, fmt.Errorf("notification record identity: %w", ports.ErrMapping)
	}

	outcome, err := mapOutcome(notice.Current)
	if err != nil {
		return ports.Ingress{}, err
	}
	var previous *domain.Outcome
	if notice.Previous != nil {
		value, err := mapOutcome(*notice.Previous)
		if err != nil {
			return ports.Ingress{}, err
		}
		previous = &value
	}

	// Encode identity as a tuple so delimiters within fixture IDs cannot
	// collide. Payload data never contributes to the delivery's identity.
	key, err := json.Marshal([5]string{
		"salesforce-opportunity-fixture-v1", scope.SourceAccount, scope.TargetAccount,
		notice.OpportunityID, notice.DeliveryID,
	})
	if err != nil {
		return ports.Ingress{}, fmt.Errorf("fixture delivery identity: %w", ports.ErrMapping)
	}
	event := domain.DealEvent{
		EventID:       uuid.NewSHA1(uuid.NameSpaceOID, key),
		EventType:     domain.DealOutcomeChanged,
		SchemaVersion: domain.SchemaV1,
		OccurredAt:    notice.OccurredAt.UTC(),
		Data: domain.DealOutcomeData{
			DealID:          dealID,
			OrganizationID:  organizationID,
			PreviousOutcome: previous,
			Outcome:         outcome,
		},
	}
	if err := event.Validate(); err != nil {
		return ports.Ingress{}, err
	}
	return ports.Ingress{Scope: scope, Key: string(key), Event: event}, nil
}
