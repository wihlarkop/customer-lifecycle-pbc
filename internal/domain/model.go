package domain

import (
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

type OrganizationKind string

const (
	Business   OrganizationKind = "business"
	Individual OrganizationKind = "individual"
)

type IndustryCode string

const (
	Technology        IndustryCode = "technology"
	FinancialServices IndustryCode = "financial_services"
)

type Domain string

// NormalizeDomain extracts the exact DNS host used as candidate evidence.
func NormalizeDomain(value string) Domain {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if !strings.Contains(value, "://") && !strings.HasPrefix(value, "//") {
		value = "//" + value
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed.User != nil || (parsed.Scheme != "" && parsed.Scheme != "http" && parsed.Scheme != "https") {
		return ""
	}
	host := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(parsed.Hostname()), "."), "www.")
	if len(host) > 253 || net.ParseIP(host) != nil || !strings.Contains(host, ".") {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, char := range label {
			if !(char >= 'a' && char <= 'z' || char >= '0' && char <= '9' || char == '-') {
				return ""
			}
		}
	}
	return Domain(host)
}

type Organization struct {
	ID       uuid.UUID
	Name     string
	Domain   Domain           // Empty when unverified.
	Industry IndustryCode     // Empty when unmapped.
	Kind     OrganizationKind // Empty when unverified.
}

type DealKind string

const (
	NewBusiness   DealKind = "new_business"
	Renewal       DealKind = "renewal"
	NonCommercial DealKind = "non_commercial"
)

type Outcome string

const (
	Open Outcome = "open"
	Won  Outcome = "won"
	Lost Outcome = "lost"
)

func (o Outcome) Valid() bool { return o == Open || o == Won || o == Lost }

type Deal struct {
	ID             uuid.UUID
	OrganizationID uuid.UUID
	Title          string
	Outcome        Outcome
	Kind           DealKind // Empty when unverified.
}

type Stage string

const (
	Unset      Stage = "" // Only for a verified empty property. Unknown reads return an error.
	Prospect   Stage = "prospect"
	Qualified  Stage = "qualified"
	Evaluating Stage = "evaluating"
	Customer   Stage = "customer"
	Advocate   Stage = "advocate"
)

func (s Stage) Rank() int {
	return slices.Index([]Stage{Unset, Prospect, Qualified, Evaluating, Customer, Advocate}, s)
}

func (s Stage) SatisfiesPolicy() bool { return s == Customer || s == Advocate }

type Policy struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

func CustomerPolicy() Policy { return Policy{ID: "customer-lifecycle", Version: 1} }

type Basis struct {
	Type   string    `json:"type"`
	DealID uuid.UUID `json:"dealId"`
}

type Assessment struct {
	OrganizationID   uuid.UUID `json:"organizationId"`
	Stage            Stage     `json:"stage"`
	Revision         int       `json:"revision"`
	Policy           Policy    `json:"policy"`
	Basis            Basis     `json:"basis"`
	StageConfirmedAt time.Time `json:"stageConfirmedAt"`
}

const (
	DealOutcomeChanged           = "DealOutcomeChanged"
	OrganizationLifecycleChanged = "OrganizationLifecycleChanged"
	SchemaV1                     = 1
)

type DealOutcomeData struct {
	DealID          uuid.UUID `json:"dealId"`
	OrganizationID  uuid.UUID `json:"organizationId"`
	PreviousOutcome *Outcome  `json:"previousOutcome"`
	Outcome         Outcome   `json:"outcome"`
}

type DealEvent struct {
	EventID       uuid.UUID       `json:"eventId"`
	EventType     string          `json:"eventType"`
	SchemaVersion int             `json:"schemaVersion"`
	OccurredAt    time.Time       `json:"occurredAt"`
	Data          DealOutcomeData `json:"data"`
}

func (e DealEvent) Validate() error {
	if e.EventID == uuid.Nil || e.EventType != DealOutcomeChanged || e.SchemaVersion != SchemaV1 ||
		e.OccurredAt.IsZero() || e.Data.DealID == uuid.Nil || e.Data.OrganizationID == uuid.Nil ||
		!e.Data.Outcome.Valid() || (e.Data.PreviousOutcome != nil && !e.Data.PreviousOutcome.Valid()) {
		return errors.New("invalid DealOutcomeChanged v1")
	}
	return nil
}

func (e DealEvent) TriggersReconciliation() bool {
	return e.Data.PreviousOutcome != nil && *e.Data.PreviousOutcome == Open && e.Data.Outcome == Won
}

type LifecycleData struct {
	OrganizationID   uuid.UUID `json:"organizationId"`
	PreviousStage    *Stage    `json:"previousStage"`
	CurrentStage     Stage     `json:"currentStage"`
	Revision         int       `json:"revision"`
	Policy           Policy    `json:"policy"`
	Basis            Basis     `json:"basis"`
	Reason           string    `json:"reason"`
	StageConfirmedAt time.Time `json:"stageConfirmedAt"`
}

type LifecycleEvent struct {
	EventID       uuid.UUID     `json:"eventId"`
	EventType     string        `json:"eventType"`
	SchemaVersion int           `json:"schemaVersion"`
	OccurredAt    time.Time     `json:"occurredAt"`
	CausationID   uuid.UUID     `json:"causationId"`
	Data          LifecycleData `json:"data"`
}
