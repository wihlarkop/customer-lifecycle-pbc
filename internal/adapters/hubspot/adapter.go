// Package hubspot implements the fixture-only HubSpot Company boundary.
package hubspot

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

const lifecycleProperty = "lifecyclestage"

var errResponseLost = errors.New("fixture response lost")

// Company carries native fixture values. A present nil LifecycleStage models
// an explicit null. An absent property models an unreadable lifecycle stage.
type Company struct {
	ID                    string  `json:"id"`
	Name                  string  `json:"name"`
	Domain                string  `json:"domain"`
	Industry              string  `json:"industry"`
	Business              bool    `json:"businessFixture"`
	LifecycleStagePresent bool    `json:"lifecycleStagePresent"`
	LifecycleStage        *string `json:"lifecyclestage"`
}

type Patch struct {
	CompanyID  string            `json:"companyId"`
	Properties map[string]string `json:"properties"`
}

type WriteOutcome uint8

const (
	WriteSucceeded WriteOutcome = iota
	WriteAppliedResponseLost
	WriteUnknownCompletionApplied
	WriteTransientRejection
)

type WriteScenario struct {
	Outcome    WriteOutcome
	RetryAfter time.Duration
}

type Adapter struct {
	scope ports.Scope
	links map[uuid.UUID]ports.Ref

	mu        sync.RWMutex
	companies map[ports.Ref]Company
	script    []WriteScenario
	patches   []Patch
}

var (
	_ ports.OrganizationReader = (*Adapter)(nil)
	_ ports.Target             = (*Adapter)(nil)
)

// New configures canonical read lookups and native fixture records for one CRM
// pair. The workflow's approved link governs authorization for a lifecycle call.
func New(scope ports.Scope, companies []Company, links map[uuid.UUID]ports.Ref) (*Adapter, error) {
	if !scope.Valid() {
		return nil, ports.ErrScope
	}
	adapter := &Adapter{
		scope:     scope,
		links:     maps.Clone(links),
		companies: make(map[ports.Ref]Company, len(companies)),
	}
	for _, company := range companies {
		ref := ports.Ref(company.ID)
		if strings.TrimSpace(company.ID) == "" {
			return nil, ports.ErrMapping
		}
		if _, exists := adapter.companies[ref]; exists {
			return nil, ports.ErrMapping
		}
		adapter.companies[ref] = cloneCompany(company)
	}

	seen := make(map[ports.Ref]bool, len(links))
	for id, ref := range adapter.links {
		if id == uuid.Nil || strings.TrimSpace(string(ref)) == "" || seen[ref] {
			return nil, ports.ErrMapping
		}
		seen[ref] = true
	}
	return adapter, nil
}

func (a *Adapter) GetOrganization(ctx context.Context, scope ports.Scope, id uuid.UUID) (domain.Organization, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return domain.Organization{}, err
	}
	ref, ok := a.links[id]
	if !ok {
		return domain.Organization{}, ports.ErrNotFound
	}
	company, ok := a.Company(string(ref))
	if !ok {
		return domain.Organization{}, ports.ErrNotFound
	}
	var kind domain.OrganizationKind
	if company.Business {
		kind = domain.Business
	}
	return domain.Organization{
		ID:       id,
		Name:     company.Name,
		Domain:   domain.NormalizeDomain(company.Domain),
		Industry: industryCode(company.Industry),
		Kind:     kind,
	}, nil
}

func (a *Adapter) FindCandidates(ctx context.Context, scope ports.Scope, exactDomain domain.Domain) ([]ports.Candidate, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return nil, err
	}
	if exactDomain == "" {
		return nil, nil
	}
	a.mu.RLock()
	defer a.mu.RUnlock()

	var candidates []ports.Candidate
	for ref, company := range a.companies {
		if domain.NormalizeDomain(company.Domain) == exactDomain {
			candidates = append(candidates, ports.Candidate{
				Ref: ref, Name: company.Name, Domain: exactDomain, Industry: industryCode(company.Industry),
			})
		}
	}
	slices.SortFunc(candidates, func(left, right ports.Candidate) int {
		return strings.Compare(string(left.Ref), string(right.Ref))
	})
	return candidates, nil
}

func (a *Adapter) ReadLifecycle(ctx context.Context, scope ports.Scope, ref ports.Ref) (ports.TargetObservation, error) {
	if err := a.checkScope(ctx, scope); err != nil {
		return ports.TargetObservation{}, err
	}
	company, ok := a.Company(string(ref))
	if !ok {
		return ports.TargetObservation{}, ports.ErrNotFound
	}
	stage, err := lifecycleStage(company)
	if err != nil {
		return ports.TargetObservation{}, err
	}
	return ports.TargetObservation{Stage: stage, Domain: domain.NormalizeDomain(company.Domain)}, nil
}

func (a *Adapter) SetLifecycle(ctx context.Context, scope ports.Scope, ref ports.Ref, desired domain.Stage) (ports.WriteResult, error) {
	noDispatch := ports.WriteResult{Completion: ports.CompletionNoEffect, Evidence: "fixture_not_dispatched"}
	a.mu.Lock()
	defer a.mu.Unlock()

	if err := a.checkScope(ctx, scope); err != nil {
		return noDispatch, err
	}
	if desired != domain.Customer {
		return noDispatch, ports.ErrOutsidePolicy
	}
	company, ok := a.companies[ref]
	if !ok {
		return noDispatch, ports.ErrNotFound
	}
	stage, err := lifecycleStage(company)
	if err != nil {
		return noDispatch, err
	}
	if stage.SatisfiesPolicy() {
		return ports.WriteResult{Completion: ports.CompletionTerminal, Evidence: "fixture_already_satisfied"}, nil
	}

	scenario := WriteScenario{}
	if len(a.script) > 0 {
		scenario = a.script[0]
		a.script = a.script[1:]
	}

	patch := Patch{CompanyID: company.ID, Properties: map[string]string{lifecycleProperty: "customer"}}
	switch scenario.Outcome {
	case WriteTransientRejection:
		a.patches = append(a.patches, patch)
		return ports.WriteResult{Completion: ports.CompletionNoEffect, Evidence: "fixture_rejected"},
			&ports.Transient{RetryAfter: scenario.RetryAfter}
	case WriteSucceeded, WriteAppliedResponseLost, WriteUnknownCompletionApplied:
		a.patches = append(a.patches, patch)
		value := patch.Properties[lifecycleProperty]
		company.LifecycleStage = &value
		company.LifecycleStagePresent = true
		a.companies[ref] = company
	default:
		return noDispatch, ports.ErrPermanent
	}

	switch scenario.Outcome {
	case WriteAppliedResponseLost:
		return ports.WriteResult{
			Completion: ports.CompletionTerminal,
			Evidence:   "fixture_completed_before_response_loss",
		}, errResponseLost
	case WriteUnknownCompletionApplied:
		return ports.WriteResult{
			Completion: ports.CompletionUnknown,
			Evidence:   "fixture_completion_unknown",
		}, errResponseLost
	default:
		return ports.WriteResult{Completion: ports.CompletionTerminal, Evidence: "write_acknowledged"}, nil
	}
}

// SetWriteScript replaces the pending scenarios. Each sent PATCH consumes one
// entry. Further requests use the default successful outcome.
func (a *Adapter) SetWriteScript(scenarios ...WriteScenario) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.script = slices.Clone(scenarios)
}

// PutCompany changes the native fixture state independently of the workflow.
func (a *Adapter) PutCompany(company Company) error {
	if strings.TrimSpace(company.ID) == "" {
		return ports.ErrMapping
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.companies[ports.Ref(company.ID)] = cloneCompany(company)
	return nil
}

// Company returns a detached native fixture snapshot for demo and test evidence.
func (a *Adapter) Company(id string) (Company, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	company, ok := a.companies[ports.Ref(id)]
	return cloneCompany(company), ok
}

// Patches returns the sent native patch attempts, including scripted rejections.
func (a *Adapter) Patches() []Patch {
	a.mu.RLock()
	defer a.mu.RUnlock()
	patches := make([]Patch, len(a.patches))
	for i, patch := range a.patches {
		patches[i] = Patch{CompanyID: patch.CompanyID, Properties: maps.Clone(patch.Properties)}
	}
	return patches
}

func (a *Adapter) checkScope(ctx context.Context, scope ports.Scope) error {
	if scope != a.scope {
		return ports.ErrScope
	}
	return ctx.Err()
}

func cloneCompany(company Company) Company {
	if company.LifecycleStage != nil {
		value := *company.LifecycleStage
		company.LifecycleStage = &value
	}
	return company
}

func industryCode(value string) domain.IndustryCode {
	switch value {
	case "TECHNOLOGY":
		return domain.Technology
	case "FINANCIAL_SERVICES":
		return domain.FinancialServices
	default:
		return ""
	}
}

func lifecycleStage(company Company) (domain.Stage, error) {
	if !company.LifecycleStagePresent {
		return domain.Unset, ports.ErrMapping
	}
	if company.LifecycleStage == nil {
		return domain.Unset, nil
	}
	switch *company.LifecycleStage {
	case "":
		return domain.Unset, nil
	case "subscriber", "lead":
		return domain.Prospect, nil
	case "marketingqualifiedlead", "salesqualifiedlead":
		return domain.Qualified, nil
	case "opportunity":
		return domain.Evaluating, nil
	case "customer":
		return domain.Customer, nil
	case "evangelist":
		return domain.Advocate, nil
	case "other":
		return domain.Unset, ports.ErrOutsidePolicy
	default:
		return domain.Unset, ports.ErrMapping
	}
}
