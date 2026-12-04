// Package salesforce adapts synthetic Account and Opportunity records to the
// canonical read ports. The fixture has no vendor client or credentials.
package salesforce

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

type Account struct {
	ID              string
	Name            string
	Website         string
	Industry        string
	IsPersonAccount *bool
}

type Opportunity struct {
	ID        string
	AccountID string
	Name      string
	StageName string
	Type      string
	IsClosed  *bool
	IsWon     *bool
}

type OutcomeFlags struct {
	IsClosed *bool
	IsWon    *bool
}

type Adapter struct {
	scope       ports.Scope
	accountRefs map[uuid.UUID]string
	accounts    map[string]Account
	accountIDs  map[string]uuid.UUID
	dealRefs    map[uuid.UUID]string
	dealIDs     map[string]uuid.UUID

	mu            sync.RWMutex
	opportunities map[string]Opportunity
}

var _ ports.Source = (*Adapter)(nil)

// New seeds scoped, one-to-one identity lookups independently of record
// contents. Incomplete native fields are checked when reading the fixture.
func New(scope ports.Scope, accounts map[uuid.UUID]Account, opportunities map[uuid.UUID]Opportunity) (*Adapter, error) {
	if !scope.Valid() {
		return nil, ports.ErrScope
	}
	adapter := &Adapter{
		scope:         scope,
		accountRefs:   make(map[uuid.UUID]string, len(accounts)),
		accounts:      make(map[string]Account, len(accounts)),
		accountIDs:    make(map[string]uuid.UUID, len(accounts)),
		dealRefs:      make(map[uuid.UUID]string, len(opportunities)),
		dealIDs:       make(map[string]uuid.UUID, len(opportunities)),
		opportunities: make(map[string]Opportunity, len(opportunities)),
	}
	for canonicalID, record := range accounts {
		if canonicalID == uuid.Nil || record.ID == "" || adapter.accountIDs[record.ID] != uuid.Nil {
			return nil, fmt.Errorf("fixture account identity: %w", ports.ErrMapping)
		}
		record.IsPersonAccount = copyFlag(record.IsPersonAccount)
		adapter.accountRefs[canonicalID] = record.ID
		adapter.accountIDs[record.ID] = canonicalID
		adapter.accounts[record.ID] = record
	}
	for canonicalID, record := range opportunities {
		if canonicalID == uuid.Nil || record.ID == "" || adapter.dealIDs[record.ID] != uuid.Nil {
			return nil, fmt.Errorf("fixture opportunity identity: %w", ports.ErrMapping)
		}
		record.IsClosed = copyFlag(record.IsClosed)
		record.IsWon = copyFlag(record.IsWon)
		adapter.dealRefs[canonicalID] = record.ID
		adapter.dealIDs[record.ID] = canonicalID
		adapter.opportunities[record.ID] = record
	}
	return adapter, nil
}

func (a *Adapter) GetOrganization(ctx context.Context, scope ports.Scope, id uuid.UUID) (domain.Organization, error) {
	ref, err := a.OrganizationRef(ctx, scope, id)
	if err != nil {
		return domain.Organization{}, err
	}
	record := a.accounts[string(ref)]
	return domain.Organization{
		ID:       id,
		Name:     record.Name,
		Domain:   domain.NormalizeDomain(record.Website),
		Industry: mapIndustry(record.Industry),
		Kind:     mapOrganizationKind(record.IsPersonAccount),
	}, nil
}

func (a *Adapter) OrganizationRef(ctx context.Context, scope ports.Scope, id uuid.UUID) (ports.Ref, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return "", err
	}
	ref, ok := a.accountRefs[id]
	if !ok {
		return "", ports.ErrNotFound
	}
	return ports.Ref(ref), nil
}

func (a *Adapter) GetDeal(ctx context.Context, scope ports.Scope, id uuid.UUID) (domain.Deal, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return domain.Deal{}, err
	}
	ref, ok := a.dealRefs[id]
	if !ok {
		return domain.Deal{}, ports.ErrNotFound
	}
	record, err := a.NativeOpportunity(ctx, scope, ref)
	if err != nil {
		return domain.Deal{}, err
	}
	organizationID, ok := a.accountIDs[record.AccountID]
	if !ok {
		return domain.Deal{}, fmt.Errorf("opportunity account association: %w", ports.ErrMapping)
	}
	outcome, err := mapOutcome(OutcomeFlags{IsClosed: record.IsClosed, IsWon: record.IsWon})
	if err != nil {
		return domain.Deal{}, err
	}
	return domain.Deal{
		ID:             id,
		OrganizationID: organizationID,
		Title:          record.Name,
		Outcome:        outcome,
		Kind:           mapDealKind(record.Type),
	}, nil
}

// SetOpportunityFlags acts as Sales in the fixture. It supplies authoritative
// native state for a later read independently of any delivered notification.
func (a *Adapter) SetOpportunityFlags(ctx context.Context, scope ports.Scope, ref string, flags OutcomeFlags) error {
	if err := a.checkScope(ctx, scope); err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	record, ok := a.opportunities[ref]
	if !ok {
		return ports.ErrNotFound
	}
	record.IsClosed = copyFlag(flags.IsClosed)
	record.IsWon = copyFlag(flags.IsWon)
	a.opportunities[ref] = record
	return nil
}

// NativeOpportunity exposes a copy of a synthetic record for demo inspection.
func (a *Adapter) NativeOpportunity(ctx context.Context, scope ports.Scope, ref string) (Opportunity, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return Opportunity{}, err
	}
	a.mu.RLock()
	record, ok := a.opportunities[ref]
	a.mu.RUnlock()
	if !ok {
		return Opportunity{}, ports.ErrNotFound
	}
	record.IsClosed = copyFlag(record.IsClosed)
	record.IsWon = copyFlag(record.IsWon)
	return record, nil
}

func (a *Adapter) checkScope(ctx context.Context, scope ports.Scope) error {
	if scope != a.scope {
		return ports.ErrScope
	}
	return ctx.Err()
}

func copyFlag(value *bool) *bool {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
