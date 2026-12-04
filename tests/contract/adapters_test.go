package contract_test

import (
	"errors"
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/salesforce"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

var (
	adapterScope = ports.Scope{SourceAccount: "contract-sales", TargetAccount: "contract-marketing"}
	contractOrg  = uuid.MustParse("8e06b13f-f399-46f3-9d30-f308faa4e7a6")
	contractDeal = uuid.MustParse("294a64c9-a2d0-461c-a612-0f0a4d3fe704")
)

func ptr[T any](value T) *T { return &value }

func TestSalesforceReadContract(t *testing.T) {
	cases := []struct {
		name       string
		person     *bool
		nativeType string
		flags      salesforce.OutcomeFlags
		orgKind    domain.OrganizationKind
		dealKind   domain.DealKind
		outcome    domain.Outcome
	}{
		{"business_open", ptr(false), "New Business", salesforce.OutcomeFlags{IsClosed: ptr(false), IsWon: ptr(false)}, domain.Business, domain.NewBusiness, domain.Open},
		{"individual_won_renewal", ptr(true), "Renewal", salesforce.OutcomeFlags{IsClosed: ptr(true), IsWon: ptr(true)}, domain.Individual, domain.Renewal, domain.Won},
		{"business_lost_test", ptr(false), "Test", salesforce.OutcomeFlags{IsClosed: ptr(true), IsWon: ptr(false)}, domain.Business, domain.NonCommercial, domain.Lost},
		{"unknown_classification", nil, "Custom", salesforce.OutcomeFlags{IsClosed: ptr(true), IsWon: ptr(true)}, "", "", domain.Won},
		{"missing_closed", ptr(false), "New Business", salesforce.OutcomeFlags{IsWon: ptr(false)}, domain.Business, "", ""},
		{"missing_won", ptr(false), "New Business", salesforce.OutcomeFlags{IsClosed: ptr(true)}, domain.Business, "", ""},
		{"inconsistent_won", ptr(false), "New Business", salesforce.OutcomeFlags{IsClosed: ptr(false), IsWon: ptr(true)}, domain.Business, "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			adapter, err := salesforce.New(adapterScope,
				map[uuid.UUID]salesforce.Account{contractOrg: {
					ID: "acc-contract", Name: "Northwind", Website: "https://WWW.Northwind.example./products?q=1", Industry: "Financial Services", IsPersonAccount: tc.person,
				}},
				map[uuid.UUID]salesforce.Opportunity{contractDeal: {
					ID: "opp-contract", AccountID: "acc-contract", Name: "Evaluation", StageName: "Tenant-custom label", Type: tc.nativeType,
					IsClosed: tc.flags.IsClosed, IsWon: tc.flags.IsWon,
				}},
			)
			if err != nil {
				t.Fatal(err)
			}
			var organizations ports.OrganizationReader = adapter
			var deals ports.DealReader = adapter
			org, err := organizations.GetOrganization(t.Context(), adapterScope, contractOrg)
			wantOrganization := domain.Organization{ID: contractOrg, Name: "Northwind", Domain: "northwind.example", Industry: domain.FinancialServices, Kind: tc.orgKind}
			if err != nil || org != wantOrganization {
				t.Fatalf("organization = %+v, %v; want %+v", org, err, wantOrganization)
			}
			deal, err := deals.GetDeal(t.Context(), adapterScope, contractDeal)
			notice, noticeErr := adapter.Normalize(t.Context(), adapterScope, salesforce.Notification{
				DeliveryID: "contract-delivery", OpportunityID: "opp-contract", AccountID: "acc-contract",
				Current: tc.flags, OccurredAt: time.Date(2026, 12, 4, 7, 59, 0, 0, time.UTC),
			})
			if tc.outcome == "" {
				if !errors.Is(err, ports.ErrMapping) || !errors.Is(noticeErr, ports.ErrMapping) {
					t.Fatalf("malformed flags produced deal error %v and ingress error %v; want mapping errors", err, noticeErr)
				}
				return
			}
			wantDeal := domain.Deal{ID: contractDeal, OrganizationID: contractOrg, Title: "Evaluation", Outcome: tc.outcome, Kind: tc.dealKind}
			if err != nil || deal != wantDeal {
				t.Fatalf("deal = %+v, %v; want %+v", deal, err, wantDeal)
			}
			if noticeErr != nil || notice.Event.Validate() != nil || notice.Event.Data.Outcome != tc.outcome ||
				notice.Event.Data.OrganizationID != contractOrg || notice.Event.Data.DealID != contractDeal {
				t.Fatalf("notification = %+v, %v; want canonical %q outcome and association", notice.Event, noticeErr, tc.outcome)
			}
		})
	}
}

func TestHubSpotReadAndPatchContract(t *testing.T) {
	cases := []struct {
		name    string
		present bool
		value   *string
		want    domain.Stage
		err     error
	}{
		{"subscriber", true, ptr("subscriber"), domain.Prospect, nil},
		{"lead", true, ptr("lead"), domain.Prospect, nil},
		{"marketing_qualified", true, ptr("marketingqualifiedlead"), domain.Qualified, nil},
		{"sales_qualified", true, ptr("salesqualifiedlead"), domain.Qualified, nil},
		{"opportunity", true, ptr("opportunity"), domain.Evaluating, nil},
		{"customer", true, ptr("customer"), domain.Customer, nil},
		{"advocate", true, ptr("evangelist"), domain.Advocate, nil},
		{"verified_null", true, nil, domain.Unset, nil},
		{"verified_empty", true, ptr(""), domain.Unset, nil},
		{"omitted", false, nil, domain.Unset, ports.ErrMapping},
		{"custom", true, ptr("tenant-custom"), domain.Unset, ports.ErrMapping},
		{"other", true, ptr("other"), domain.Unset, ports.ErrOutsidePolicy},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			company := hubspot.Company{
				ID: "comp-22", Name: "Northwind Marketing", Domain: "WWW.Northwind.example.", Industry: "TECHNOLOGY", Business: true,
				LifecycleStagePresent: tc.present, LifecycleStage: tc.value,
			}
			adapter, err := hubspot.New(adapterScope, []hubspot.Company{company,
				{ID: "comp-10", Domain: "northwind.example"}, {ID: "comp-00", Domain: "sub.northwind.example"},
			}, map[uuid.UUID]ports.Ref{contractOrg: "comp-22"})
			if err != nil {
				t.Fatal(err)
			}
			var organizations ports.OrganizationReader = adapter
			var target ports.Target = adapter

			org, err := organizations.GetOrganization(t.Context(), adapterScope, contractOrg)
			wantOrganization := domain.Organization{ID: contractOrg, Name: company.Name, Domain: "northwind.example", Industry: domain.Technology, Kind: domain.Business}
			if err != nil || org != wantOrganization {
				t.Fatalf("organization = %+v, %v; want %+v", org, err, wantOrganization)
			}
			candidates, err := target.FindCandidates(t.Context(), adapterScope, org.Domain)
			var refs []ports.Ref
			for _, candidate := range candidates {
				refs = append(refs, candidate.Ref)
			}
			if err != nil || !slices.Equal(refs, []ports.Ref{"comp-10", "comp-22"}) {
				t.Fatalf("exact candidates = %v, %v", refs, err)
			}
			otherScope := ports.Scope{SourceAccount: adapterScope.SourceAccount, TargetAccount: "different-portal"}
			if _, err := target.ReadLifecycle(t.Context(), otherScope, "comp-22"); !errors.Is(err, ports.ErrScope) {
				t.Fatalf("read of another portal returned %v; want scope error", err)
			}

			observed, err := target.ReadLifecycle(t.Context(), adapterScope, "comp-22")
			if !errors.Is(err, tc.err) || (tc.err == nil && (observed.Stage != tc.want || observed.Domain != org.Domain)) {
				t.Fatalf("lifecycle = %+v, %v; want %q, %v", observed, err, tc.want, tc.err)
			}
			if _, err := target.SetLifecycle(t.Context(), adapterScope, "comp-22", domain.Prospect); !errors.Is(err, ports.ErrOutsidePolicy) {
				t.Fatalf("ambiguous reverse stage returned %v; want outside-policy error", err)
			}
			result, err := target.SetLifecycle(t.Context(), adapterScope, "comp-22", domain.Customer)
			patches := adapter.Patches()
			switch {
			case tc.err != nil:
				if !errors.Is(err, tc.err) || len(patches) != 0 || result.Completion != ports.CompletionNoEffect {
					t.Fatalf("unsupported mapping dispatched a patch: %+v, %v, patches=%+v", result, err, patches)
				}
			case tc.want.SatisfiesPolicy():
				after, readErr := target.ReadLifecycle(t.Context(), adapterScope, "comp-22")
				if err != nil || readErr != nil || after.Stage != tc.want || len(patches) != 0 {
					t.Fatalf("satisfied target was changed: %+v, %v, %v, patches=%+v", after, err, readErr, patches)
				}
			default:
				if err != nil || result.Completion != ports.CompletionTerminal || len(patches) != 1 ||
					patches[0].CompanyID != "comp-22" || !maps.Equal(patches[0].Properties, map[string]string{"lifecyclestage": "customer"}) {
					t.Fatalf("expected one exact Company property patch, got %+v, %v, patches=%+v", result, err, patches)
				}
				after, readErr := target.ReadLifecycle(t.Context(), adapterScope, "comp-22")
				if readErr != nil || after.Stage != domain.Customer {
					t.Fatalf("lifecycle after patch = %+v, %v", after, readErr)
				}
			}
		})
	}
}
