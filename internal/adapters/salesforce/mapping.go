package salesforce

import (
	"fmt"

	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func mapOrganizationKind(personAccount *bool) domain.OrganizationKind {
	switch {
	case personAccount == nil:
		return ""
	case *personAccount:
		return domain.Individual
	default:
		return domain.Business
	}
}

func mapIndustry(value string) domain.IndustryCode {
	switch value {
	case "Technology":
		return domain.Technology
	case "Financial Services":
		return domain.FinancialServices
	default:
		return ""
	}
}

func mapDealKind(value string) domain.DealKind {
	switch value {
	case "New Business":
		return domain.NewBusiness
	case "Renewal":
		return domain.Renewal
	case "Test":
		return domain.NonCommercial
	default:
		return ""
	}
}

func mapOutcome(flags OutcomeFlags) (domain.Outcome, error) {
	switch {
	case flags.IsClosed == nil || flags.IsWon == nil:
		return "", fmt.Errorf("missing opportunity outcome flags: %w", ports.ErrMapping)
	case *flags.IsWon && !*flags.IsClosed:
		return "", fmt.Errorf("inconsistent opportunity outcome flags: %w", ports.ErrMapping)
	case *flags.IsWon:
		return domain.Won, nil
	case *flags.IsClosed:
		return domain.Lost, nil
	default:
		return domain.Open, nil
	}
}
