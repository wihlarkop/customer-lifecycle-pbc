package cli

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/salesforce"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/application"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/persistence/postgres"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

type receipt struct {
	EventID uuid.UUID    `json:"eventId"`
	Status  ports.Status `json:"status"`
	Attempt int          `json:"attempt"`
	Reason  string       `json:"reason,omitempty"`
}

type approval struct {
	ID         uuid.UUID `json:"id"`
	Revision   int       `json:"revision"`
	ApprovedBy string    `json:"approvedBy"`
	ApprovedAt time.Time `json:"approvedAt"`
}

type fixtureState struct {
	OpportunityFlags salesforce.OutcomeFlags `json:"salesforceOpportunityFlags"`
	CompanyStage     *string                 `json:"hubSpotCompanyLifecyclestage"`
}

type fixtureTrace struct {
	Before                   fixtureState    `json:"before"`
	After                    fixtureState    `json:"after"`
	Patches                  []hubspot.Patch `json:"patches"`
	PatchCountAfterDuplicate int             `json:"patchCountAfterDuplicate"`
}

type demoReport struct {
	PreviouslyCompleted bool                    `json:"previouslyCompleted"`
	NormalizedEvent     domain.DealEvent        `json:"normalizedEvent"`
	ApprovedLink        *approval               `json:"approvedLink,omitempty"`
	Processed           receipt                 `json:"processed"`
	Duplicate           receipt                 `json:"duplicate"`
	Fixture             *fixtureTrace           `json:"fixture,omitempty"`
	Assessment          domain.Assessment       `json:"assessment"`
	CommittedOutbox     []domain.LifecycleEvent `json:"committedOutbox"`
	Audit               []ports.AuditEntry      `json:"audit"`
}

func runDemo(ctx context.Context, cfg config, logger *slog.Logger) (demoReport, error) {
	report, err := processDemo(ctx, cfg, logger)
	if err != nil {
		return demoReport{}, err
	}

	// Read the committed result through a separate connection after releasing
	// the mutation session. The reader only receives canonical IDs and scope.
	reader, err := postgres.OpenReader(ctx, cfg.databaseURL, cfg.scope)
	if err != nil {
		return demoReport{}, err
	}
	defer closeReader(reader)

	orgID := report.NormalizedEvent.Data.OrganizationID
	report.Assessment, err = reader.Assessment(ctx, orgID)
	if err != nil {
		return demoReport{}, err
	}
	report.CommittedOutbox, err = reader.Outbox(ctx, orgID)
	if err != nil {
		return demoReport{}, err
	}
	report.Audit, err = reader.Audit(ctx, report.NormalizedEvent.EventID, uuid.Nil)
	return report, err
}

func processDemo(ctx context.Context, cfg config, logger *slog.Logger) (_ demoReport, commandErr error) {
	fixture, err := newDemoFixtures(ctx, cfg.scope)
	if err != nil {
		return demoReport{}, err
	}
	session, err := postgres.Acquire(ctx, cfg.databaseURL, cfg.scope)
	if err != nil {
		return demoReport{}, err
	}
	defer func() {
		closeCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		commandErr = errors.Join(commandErr, session.Close(closeCtx))
	}()

	processor := application.New(session, cfg.scope, fixture.sales, fixture.marketing, time.Now)
	eventID := fixture.ingress.Event.EventID
	work, err := session.Work(ctx, eventID)

	missing := errors.Is(err, ports.ErrNotFound)
	if err != nil && !missing {
		return demoReport{}, err
	}
	if missing {
		if err := session.SeedLink(ctx, fixture.link); err != nil {
			return demoReport{}, err
		}
	}

	report := demoReport{PreviouslyCompleted: work.Status == ports.Succeeded}
	processable := work.Status == ports.Pending || work.Status == ports.Processing || work.Status == ports.RetryWait
	// A new CLI invocation has fresh vendor fixtures. Only work with no
	// possible outstanding effect can safely use them.
	canResume := processable && (work.Intent == nil || work.Intent.Completion == ports.CompletionNoEffect)
	if missing || canResume {
		report.Fixture = &fixtureTrace{}
		report.Fixture.Before, err = fixture.snapshot(ctx, cfg.scope)
		if err != nil {
			return demoReport{}, err
		}
		if err := fixture.sales.SetOpportunityFlags(ctx, cfg.scope, demoOpportunityRef, fixture.won); err != nil {
			return demoReport{}, err
		}
		if _, err := processor.Accept(ctx, fixture.ingress); err != nil {
			return demoReport{}, err
		}
		work, err = processor.Process(ctx, eventID)
		if err != nil {
			return demoReport{}, err
		}
		report.Fixture.After, err = fixture.snapshot(ctx, cfg.scope)
		if err != nil {
			return demoReport{}, err
		}
		report.Fixture.Patches = fixture.marketing.Patches()
	}
	logger.Info("fixture reconciliation", "event_id", eventID, "status", work.Status,
		"attempt", work.Attempt, "reason", work.Reason, "previously_completed", report.PreviouslyCompleted)
	if work.Status != ports.Succeeded {
		return demoReport{}, fmt.Errorf("fixture delivery has status %s. Inspect audit for event %s", work.Status, eventID)
	}
	report.NormalizedEvent = work.Event
	report.Processed = summarizeWork(work)
	if work.Intent != nil {
		link := work.Intent.Link
		report.ApprovedLink = &approval{
			ID: link.ID, Revision: link.Revision, ApprovedBy: link.ApprovedBy, ApprovedAt: link.ApprovedAt,
		}
	}

	duplicate, err := processor.Accept(ctx, fixture.ingress)
	if err != nil {
		return demoReport{}, err
	}
	duplicate, err = processor.Process(ctx, duplicate.Event.EventID)
	if err != nil {
		return demoReport{}, err
	}
	report.Duplicate = summarizeWork(duplicate)
	if report.Fixture != nil {
		report.Fixture.PatchCountAfterDuplicate = len(fixture.marketing.Patches())
	}
	logger.Info("fixture duplicate", "event_id", duplicate.Event.EventID, "status", duplicate.Status,
		"attempt", duplicate.Attempt)
	return report, nil
}

func summarizeWork(work ports.Work) receipt {
	return receipt{EventID: work.Event.EventID, Status: work.Status, Attempt: work.Attempt, Reason: work.Reason}
}
