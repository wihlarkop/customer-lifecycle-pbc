package ports

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
)

type Scope struct {
	SourceAccount string
	TargetAccount string
}

func (s Scope) Valid() bool { return s.SourceAccount != "" && s.TargetAccount != "" }

type OrganizationReader interface {
	GetOrganization(context.Context, Scope, uuid.UUID) (domain.Organization, error)
}

type DealReader interface {
	GetDeal(context.Context, Scope, uuid.UUID) (domain.Deal, error)
}

// Ref is private adapter metadata. It never appears in a canonical envelope.
type Ref string

type Source interface {
	OrganizationReader
	DealReader
	OrganizationRef(context.Context, Scope, uuid.UUID) (Ref, error)
}

type Candidate struct {
	Ref      Ref
	Name     string
	Domain   domain.Domain
	Industry domain.IndustryCode
}

type TargetObservation struct {
	Stage  domain.Stage
	Domain domain.Domain
}

type Completion string

const (
	CompletionUnknown  Completion = "unknown"
	CompletionTerminal Completion = "terminal"
	CompletionNoEffect Completion = "no_effect"
)

type WriteResult struct {
	Completion Completion
	Evidence   string // Safe disposition code, never vendor payload.
}

type CandidateFinder interface {
	FindCandidates(context.Context, Scope, domain.Domain) ([]Candidate, error)
}

type LifecycleReader interface {
	ReadLifecycle(context.Context, Scope, Ref) (TargetObservation, error)
}

type LifecycleWriter interface {
	SetLifecycle(context.Context, Scope, Ref, domain.Stage) (WriteResult, error)
}

type Target interface {
	CandidateFinder
	LifecycleReader
	LifecycleWriter
}

type Ingress struct {
	Scope Scope
	Key   string
	Event domain.DealEvent
}

var (
	ErrNotFound      = errors.New("not_found")
	ErrMapping       = errors.New("invalid_mapping")
	ErrOutsidePolicy = errors.New("outside_policy")
	ErrScope         = errors.New("scope_mismatch")
	ErrPermanent     = errors.New("permanent_failure")
)

type Transient struct {
	RetryAfter time.Duration
}

func (*Transient) Error() string { return "transient_failure" }
