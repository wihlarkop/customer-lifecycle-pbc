package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func (s *Session) Finalize(ctx context.Context, eventID uuid.UUID, observed domain.Stage, assessment *domain.Assessment, event *domain.LifecycleEvent, at time.Time) error {
	return s.transaction(ctx, "finalize lifecycle work", func(tx pgx.Tx) error {
		work, err := readWork(ctx, tx, s.scope, eventID)
		if err != nil {
			return err
		}
		if work.Status != ports.Processing || !observed.SatisfiesPolicy() {
			return errors.New("lifecycle work is not ready to finalize")
		}
		org := work.Event.Data.OrganizationID
		if unresolved(work) {
			if work.Intent.Completion != ports.CompletionTerminal {
				return errors.New("lifecycle write completion is unknown")
			}
			current, err := activeLink(ctx, tx, s.scope, org)
			if err != nil {
				return err
			}
			if !sameLink(current, work.Intent.Link) {
				return errors.New("approved lifecycle link changed after dispatch")
			}
		}

		prior, err := readAssessment(ctx, tx, s.scope, org)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if err := validateRevision(work, observed, prior, assessment, event); err != nil {
			return err
		}
		reason := "observed_same_stage"
		if assessment != nil {
			if err := saveAssessment(ctx, tx, s.scope, *assessment); err != nil {
				return err
			}
			reason = "observed_satisfied"
		}

		_, err = tx.Exec(ctx, `UPDATE inbox SET status='succeeded', next_attempt_at=NULL, reason=$4
			WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
			s.scope.SourceAccount, s.scope.TargetAccount, eventID, reason)
		if err != nil {
			return err
		}
		work.Status = ports.Succeeded
		if err := appendAudit(ctx, tx, s.scope, work, at, "finalized", reason, &observed); err != nil {
			return err
		}
		if event != nil {
			return appendOutbox(ctx, tx, s.scope, *event)
		}
		return nil
	})
}

func validateRevision(work ports.Work, observed domain.Stage, prior domain.Assessment, assessment *domain.Assessment, event *domain.LifecycleEvent) error {
	if observed.Rank() < prior.Stage.Rank() {
		return errors.New("cannot finalize a regressed lifecycle stage")
	}
	if prior.Revision > 0 && prior.Stage == observed {
		if assessment == nil && event == nil {
			return nil
		}
		return errors.New("same-stage observation must preserve its revision")
	}
	if assessment == nil || event == nil {
		return errors.New("changed stage requires assessment and event")
	}
	data := work.Event.Data
	if assessment.OrganizationID != data.OrganizationID || assessment.Stage != observed ||
		assessment.Revision != prior.Revision+1 || assessment.Policy != domain.CustomerPolicy() ||
		assessment.Basis.Type != "deal_won" || assessment.Basis.DealID != data.DealID || assessment.StageConfirmedAt.IsZero() {
		return errors.New("invalid lifecycle assessment")
	}
	if event.EventID == uuid.Nil || event.EventType != domain.OrganizationLifecycleChanged ||
		event.SchemaVersion != domain.SchemaV1 || event.CausationID != work.Event.EventID || event.OccurredAt.IsZero() ||
		event.Data.OrganizationID != data.OrganizationID || event.Data.CurrentStage != observed ||
		event.Data.Revision != assessment.Revision || event.Data.Policy != assessment.Policy ||
		event.Data.Basis != assessment.Basis || event.Data.Reason != "policy_reconciliation" ||
		!event.Data.StageConfirmedAt.Equal(assessment.StageConfirmedAt) {
		return errors.New("invalid lifecycle event")
	}
	if prior.Revision == 0 {
		if event.Data.PreviousStage != nil {
			return errors.New("first lifecycle revision cannot have a previous stage")
		}
	} else if event.Data.PreviousStage == nil || *event.Data.PreviousStage != prior.Stage {
		return errors.New("lifecycle event previous stage does not match the last revision")
	}
	return nil
}

func saveAssessment(ctx context.Context, tx pgx.Tx, scope ports.Scope, assessment domain.Assessment) error {
	updated, err := tx.Exec(ctx, `INSERT INTO lifecycle_assessments (
		source_account, target_account, organization_id, stage, revision, policy_id, policy_version,
		basis_deal_id, stage_confirmed_at
	) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
	ON CONFLICT (source_account, target_account, organization_id) DO UPDATE SET
		stage=EXCLUDED.stage, revision=EXCLUDED.revision, policy_id=EXCLUDED.policy_id,
		policy_version=EXCLUDED.policy_version, basis_deal_id=EXCLUDED.basis_deal_id,
		stage_confirmed_at=EXCLUDED.stage_confirmed_at
	WHERE lifecycle_assessments.revision=EXCLUDED.revision-1`,
		scope.SourceAccount, scope.TargetAccount, assessment.OrganizationID, assessment.Stage, assessment.Revision,
		assessment.Policy.ID, assessment.Policy.Version, assessment.Basis.DealID, databaseTime(assessment.StageConfirmedAt))
	if err == nil && updated.RowsAffected() != 1 {
		return errors.New("assessment revision changed before finalization")
	}
	return err
}

func appendOutbox(ctx context.Context, tx pgx.Tx, scope ports.Scope, event domain.LifecycleEvent) error {
	event.OccurredAt = databaseTime(event.OccurredAt)
	event.Data.StageConfirmedAt = databaseTime(event.Data.StageConfirmedAt)
	_, err := tx.Exec(ctx, `INSERT INTO outbox (source_account, target_account, event_id, organization_id, revision, payload, created_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7)`, scope.SourceAccount, scope.TargetAccount, event.EventID,
		event.Data.OrganizationID, event.Data.Revision, event, event.OccurredAt)
	return err
}

func appendAudit(ctx context.Context, tx pgx.Tx, scope ports.Scope, work ports.Work, at time.Time, action, reason string, observed *domain.Stage) error {
	var linkID *uuid.UUID
	var linkRevision, intentAttempt *int
	var completion ports.Completion
	var evidence string
	if work.Intent != nil {
		linkID = &work.Intent.Link.ID
		linkRevision = &work.Intent.Link.Revision
		intentAttempt = &work.Intent.Attempt
		completion = work.Intent.Completion
		evidence = work.Intent.Evidence
	}
	_, err := tx.Exec(ctx, `INSERT INTO audit_entries (source_account, target_account, event_id, organization_id, deal_id,
		recorded_at, attempt, action, status, reason, observed_stage, link_id, link_revision, intent_attempt, completion, evidence)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)`,
		scope.SourceAccount, scope.TargetAccount, work.Event.EventID, work.Event.Data.OrganizationID, work.Event.Data.DealID,
		databaseTime(at), work.Attempt, action, work.Status, reason, observed, linkID, linkRevision, intentAttempt, completion, evidence)
	return err
}

func (s *Session) Assessment(ctx context.Context, org uuid.UUID) (domain.Assessment, error) {
	if s.conn.IsClosed() {
		return domain.Assessment{}, ports.ErrSessionLost
	}
	value, err := readAssessment(ctx, s.conn, s.scope, org)
	return value, s.sessionError("read lifecycle assessment", err)
}

func readAssessment(ctx context.Context, db rowQuerier, scope ports.Scope, org uuid.UUID) (domain.Assessment, error) {
	value := domain.Assessment{OrganizationID: org, Basis: domain.Basis{Type: "deal_won"}}
	err := db.QueryRow(ctx, `SELECT stage, revision, policy_id, policy_version, basis_deal_id, stage_confirmed_at
		FROM lifecycle_assessments WHERE source_account=$1 AND target_account=$2 AND organization_id=$3`,
		scope.SourceAccount, scope.TargetAccount, org).Scan(&value.Stage, &value.Revision, &value.Policy.ID,
		&value.Policy.Version, &value.Basis.DealID, &value.StageConfirmedAt)
	if err != nil {
		return domain.Assessment{}, err
	}
	value.StageConfirmedAt = value.StageConfirmedAt.UTC()
	return value, nil
}
