package ports

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
)

type Status string

const (
	Pending                Status = "pending"
	Processing             Status = "processing"
	RetryWait              Status = "retry_wait"
	Skipped                Status = "skipped"
	Blocked                Status = "blocked"
	DeadLetter             Status = "dead_letter"
	ReconciliationRequired Status = "reconciliation_required"
	Succeeded              Status = "succeeded"
)

type Link struct {
	ID             uuid.UUID
	Revision       int
	OrganizationID uuid.UUID
	Source         Ref
	Target         Ref
	ApprovedBy     string
	ApprovedAt     time.Time
}

type Intent struct {
	Link       Link
	Policy     domain.Policy
	Desired    domain.Stage
	Attempt    int
	Completion Completion
	Evidence   string
}

type Work struct {
	Event       domain.DealEvent
	Status      Status
	Attempt     int
	NextAttempt time.Time
	Reason      string
	Intent      *Intent
}

type Disposition struct {
	Status        Status
	Reason        string
	NextAttempt   time.Time
	ObservedStage *domain.Stage
}

type AuditEntry struct {
	EventID        uuid.UUID     `json:"eventId"`
	OrganizationID uuid.UUID     `json:"organizationId"`
	DealID         uuid.UUID     `json:"dealId"`
	At             time.Time     `json:"at"`
	Attempt        int           `json:"attempt"`
	Action         string        `json:"action"`
	Status         Status        `json:"status"`
	Reason         string        `json:"reason,omitempty"`
	ObservedStage  *domain.Stage `json:"observedStage,omitempty"`
	LinkID         *uuid.UUID    `json:"linkId,omitempty"`
	LinkRevision   int           `json:"linkRevision,omitempty"`
	IntentAttempt  int           `json:"intentAttempt,omitempty"`
	Completion     Completion    `json:"completion,omitempty"`
	Evidence       string        `json:"evidence,omitempty"`
}

var (
	ErrConcurrentMutator = errors.New("mutator lock already held")
	ErrIngressConflict   = errors.New("ingress identity conflicts with stored content")
	ErrSessionLost       = errors.New("mutator session lost")
)

// Mutations are scoped to the exclusively held, pinned session.
type Mutations interface {
	Scope() Scope
	Accept(context.Context, Ingress, time.Time) (Work, error)
	Work(context.Context, uuid.UUID) (Work, error)
	BeginAttempt(context.Context, uuid.UUID, time.Time) (Work, error)
	UnresolvedOther(context.Context, uuid.UUID, uuid.UUID) (bool, error) // organization, event
	ActiveLink(context.Context, uuid.UUID) (Link, error)
	Assessment(context.Context, uuid.UUID) (domain.Assessment, error)
	Freeze(context.Context, uuid.UUID, Intent, time.Time) error
	RecordCompletion(context.Context, uuid.UUID, WriteResult, Disposition, time.Time) error
	Dispose(context.Context, uuid.UUID, Disposition, time.Time) error
	// Finalize commits the assessment and event together if both are supplied.
	// Nil assessment and event finalize only the work and audit (same-stage).
	Finalize(context.Context, uuid.UUID, domain.Stage, *domain.Assessment, *domain.LifecycleEvent, time.Time) error
	CheckSession(context.Context) error
}

type Inspection interface {
	Assessment(context.Context, uuid.UUID) (domain.Assessment, error)
	Outbox(context.Context, uuid.UUID) ([]domain.LifecycleEvent, error)
	Audit(context.Context, uuid.UUID, uuid.UUID) ([]AuditEntry, error) // event OR organization
}
