package cli

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/salesforce"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

const (
	demoAccountRef     = "fixture-account-northwind"
	demoOpportunityRef = "fixture-opportunity-northwind"
	demoCompanyRef     = "fixture-company-northwind"
)

type demoFixtures struct {
	sales     *salesforce.Adapter
	marketing *hubspot.Adapter
	ingress   ports.Ingress
	link      ports.Link
	won       salesforce.OutcomeFlags
}

func newDemoFixtures(ctx context.Context, scope ports.Scope) (demoFixtures, error) {
	orgID := uuid.MustParse("b2ef27b4-38e8-4b44-b81e-23952502fd13")
	dealID := uuid.MustParse("4ce4ea8c-9a60-4a25-8e47-fd7902f4514e")
	openFlag, wonFlag := false, true
	isPersonAccount := false
	open := salesforce.OutcomeFlags{IsClosed: &openFlag, IsWon: &openFlag}
	won := salesforce.OutcomeFlags{IsClosed: &wonFlag, IsWon: &wonFlag}
	sales, err := salesforce.New(scope, map[uuid.UUID]salesforce.Account{
		orgID: {
			ID: demoAccountRef, Name: "Northwind Workshop", Website: "https://www.northwind.example/about",
			Industry: "Technology", IsPersonAccount: &isPersonAccount,
		},
	}, map[uuid.UUID]salesforce.Opportunity{
		dealID: {
			ID: demoOpportunityRef, AccountID: demoAccountRef, Name: "Northwind workshop package",
			Type: "New Business", IsClosed: open.IsClosed, IsWon: open.IsWon,
		},
	})
	if err != nil {
		return demoFixtures{}, err
	}

	lead := "lead"
	marketing, err := hubspot.New(scope, []hubspot.Company{
		{
			ID: demoCompanyRef, Name: "Northwind Workshop", Domain: "northwind.example", Industry: "TECHNOLOGY",
			Business: true, LifecycleStagePresent: true, LifecycleStage: &lead,
		},
		{
			ID: "fixture-company-northwind-unapproved", Name: "Northwind Partner", Domain: "northwind.example",
			Business: true, LifecycleStagePresent: true, LifecycleStage: &lead,
		},
		{
			ID: "fixture-company-farrier-unapproved", Name: "Farrier Services", Domain: "farrier.example",
			Business: true, LifecycleStagePresent: true, LifecycleStage: &lead,
		},
	}, map[uuid.UUID]ports.Ref{orgID: demoCompanyRef})
	if err != nil {
		return demoFixtures{}, err
	}

	occurredAt := time.Date(2025, 1, 2, 8, 0, 0, 0, time.UTC)
	ingress, err := sales.Normalize(ctx, scope, salesforce.Notification{
		DeliveryID:    "fixture-northwind-open-to-won",
		OpportunityID: demoOpportunityRef, AccountID: demoAccountRef,
		Previous: &open, Current: won, OccurredAt: occurredAt,
	})
	if err != nil {
		return demoFixtures{}, err
	}
	return demoFixtures{
		sales: sales, marketing: marketing, ingress: ingress, won: won,
		link: ports.Link{
			ID: uuid.MustParse("dd621ce8-0211-44e9-9254-2d21041f14a7"), Revision: 1, OrganizationID: orgID,
			Source: demoAccountRef, Target: demoCompanyRef, ApprovedBy: "fixture-data-steward",
			ApprovedAt: occurredAt.Add(-time.Hour),
		},
	}, nil
}

func (f demoFixtures) snapshot(ctx context.Context, scope ports.Scope) (fixtureState, error) {
	opportunity, err := f.sales.NativeOpportunity(ctx, scope, demoOpportunityRef)
	if err != nil {
		return fixtureState{}, err
	}
	company, found := f.marketing.Company(demoCompanyRef)
	if !found || !company.LifecycleStagePresent {
		return fixtureState{}, errors.New("fixture company lifecycle is unavailable")
	}
	return fixtureState{
		OpportunityFlags: salesforce.OutcomeFlags{IsClosed: opportunity.IsClosed, IsWon: opportunity.IsWon},
		CompanyStage:     company.LifecycleStage,
	}, nil
}
