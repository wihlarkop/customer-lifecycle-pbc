package postgres

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

const maxAttempts = 3

func (s *Session) Accept(ctx context.Context, input ports.Ingress, at time.Time) (ports.Work, error) {
	if input.Scope != s.scope {
		return ports.Work{}, ports.ErrScope
	}
	if strings.TrimSpace(input.Key) == "" {
		return ports.Work{}, errors.New("missing ingress identity")
	}
	input.Event.OccurredAt = input.Event.OccurredAt.UTC()
	if err := input.Event.Validate(); err != nil {
		return ports.Work{}, err
	}
	payload, err := json.Marshal(input.Event)
	if err != nil {
		return ports.Work{}, err
	}
	digest := sha256.Sum256(payload)

	var work ports.Work
	var conflict bool
	err = s.transaction(ctx, "accept lifecycle ingress", func(tx pgx.Tx) error {
		result, err := tx.Exec(ctx, `
			INSERT INTO inbox (source_account, target_account, ingress_key, event_id, organization_id, deal_id, payload, digest)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8) ON CONFLICT DO NOTHING`,
			s.scope.SourceAccount, s.scope.TargetAccount, input.Key, input.Event.EventID,
			input.Event.Data.OrganizationID, input.Event.Data.DealID, payload, digest[:])
		if err != nil {
			return err
		}
		if result.RowsAffected() == 1 {
			work = ports.Work{Event: input.Event, Status: ports.Pending}
			return appendAudit(ctx, tx, s.scope, work, at, "ingress_accepted", "", nil)
		}

		var existingID uuid.UUID
		var existingKey string
		var existingDigest []byte
		err = tx.QueryRow(ctx, `
			SELECT event_id, ingress_key, digest FROM inbox
			WHERE source_account=$1 AND target_account=$2 AND (ingress_key=$3 OR event_id=$4)
			ORDER BY (ingress_key=$3) DESC LIMIT 1`,
			s.scope.SourceAccount, s.scope.TargetAccount, input.Key, input.Event.EventID).
			Scan(&existingID, &existingKey, &existingDigest)
		if errors.Is(err, pgx.ErrNoRows) {
			// A UUID already used outside this scope provides no in-scope audit subject.
			conflict = true
			return nil
		}
		if err != nil {
			return err
		}
		work, err = readWork(ctx, tx, s.scope, existingID)
		if err != nil {
			return err
		}
		conflict = existingKey != input.Key || !bytes.Equal(existingDigest, digest[:])
		if conflict {
			return appendAudit(ctx, tx, s.scope, work, at, "ingress_conflict", "ingress_identity_conflict", nil)
		}
		return nil
	})
	if err != nil {
		return ports.Work{}, err
	}
	if conflict {
		return ports.Work{}, ports.ErrIngressConflict
	}
	return work, nil
}

func (s *Session) Work(ctx context.Context, eventID uuid.UUID) (ports.Work, error) {
	if s.conn.IsClosed() {
		return ports.Work{}, ports.ErrSessionLost
	}
	work, err := readWork(ctx, s.conn, s.scope, eventID)
	return work, s.sessionError("read lifecycle work", err)
}

func readWork(ctx context.Context, db rowQuerier, scope ports.Scope, eventID uuid.UUID) (ports.Work, error) {
	var work ports.Work
	var next *time.Time
	var linkID *uuid.UUID
	var linkVersion int
	var intent ports.Intent
	err := db.QueryRow(ctx, `
		SELECT payload, status, attempts, next_attempt_at, reason, intent_link_id,
		       COALESCE(intent_link_revision,0), COALESCE(intent_policy_id,''), COALESCE(intent_policy_version,0),
		       COALESCE(intent_desired_stage,''), COALESCE(intent_attempt,0), COALESCE(intent_completion,''), intent_evidence
		FROM inbox WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
		scope.SourceAccount, scope.TargetAccount, eventID).
		Scan(&work.Event, &work.Status, &work.Attempt, &next, &work.Reason, &linkID, &linkVersion,
			&intent.Policy.ID, &intent.Policy.Version, &intent.Desired, &intent.Attempt, &intent.Completion, &intent.Evidence)
	if err != nil {
		return ports.Work{}, err
	}
	if next != nil {
		work.NextAttempt = next.UTC()
	}
	if linkID != nil {
		intent.Link, err = linkRevision(ctx, db, scope, *linkID, linkVersion)
		if err != nil {
			return ports.Work{}, err
		}
		work.Intent = &intent
	}
	return work, nil
}

func (s *Session) BeginAttempt(ctx context.Context, eventID uuid.UUID, at time.Time) (ports.Work, error) {
	var work ports.Work
	err := s.transaction(ctx, "begin lifecycle attempt", func(tx pgx.Tx) error {
		var err error
		work, err = readWork(ctx, tx, s.scope, eventID)
		if err != nil {
			return err
		}
		if !processable(work.Status) || (work.Status == ports.RetryWait && at.Before(work.NextAttempt)) {
			return errors.New("lifecycle work is not due for an attempt")
		}
		if work.Attempt < maxAttempts {
			work.Attempt++
		} else if !unresolved(work) {
			return errors.New("lifecycle attempt budget exhausted")
		}
		// At the attempt limit, an unresolved intent permits read-only recovery.
		work.Status, work.NextAttempt, work.Reason = ports.Processing, time.Time{}, ""
		_, err = tx.Exec(ctx, `UPDATE inbox SET attempts=$4, status='processing', next_attempt_at=NULL, reason=''
			WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
			s.scope.SourceAccount, s.scope.TargetAccount, eventID, work.Attempt)
		if err != nil {
			return err
		}
		return appendAudit(ctx, tx, s.scope, work, at, "attempt_started", "", nil)
	})
	if err != nil {
		return ports.Work{}, err
	}
	return work, nil
}

func (s *Session) UnresolvedOther(ctx context.Context, organizationID, eventID uuid.UUID) (bool, error) {
	if s.conn.IsClosed() {
		return false, ports.ErrSessionLost
	}
	busy, err := unresolvedOther(ctx, s.conn, s.scope, organizationID, eventID)
	return busy, s.sessionError("check unresolved lifecycle effects", err)
}

func unresolvedOther(ctx context.Context, db rowQuerier, scope ports.Scope, organizationID, eventID uuid.UUID) (bool, error) {
	var exists bool
	err := db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM inbox WHERE source_account=$1 AND target_account=$2 AND organization_id=$3 AND event_id<>$4
			AND intent_completion IN ('unknown','terminal') AND status<>'succeeded'
	)`, scope.SourceAccount, scope.TargetAccount, organizationID, eventID).Scan(&exists)
	return exists, err
}

func (s *Session) Freeze(ctx context.Context, eventID uuid.UUID, intent ports.Intent, at time.Time) error {
	return s.transaction(ctx, "freeze lifecycle write intent", func(tx pgx.Tx) error {
		work, err := readWork(ctx, tx, s.scope, eventID)
		if err != nil {
			return err
		}
		if work.Status != ports.Processing || unresolved(work) || intent.Attempt != work.Attempt ||
			intent.Completion != ports.CompletionUnknown || intent.Evidence != "" ||
			intent.Policy != domain.CustomerPolicy() || intent.Desired != domain.Customer {
			return errors.New("invalid lifecycle write intent")
		}
		if work.Intent != nil && work.Intent.Attempt == work.Attempt {
			return errors.New("lifecycle attempt already issued a write intent")
		}

		organizationID := work.Event.Data.OrganizationID
		active, err := activeLink(ctx, tx, s.scope, organizationID)
		if err != nil {
			return err
		}
		if !sameLink(active, intent.Link) {
			return errors.New("approved lifecycle link changed before dispatch")
		}
		busy, err := unresolvedOther(ctx, tx, s.scope, organizationID, eventID)
		if err != nil {
			return err
		}
		if busy {
			return errors.New("another lifecycle effect is unresolved")
		}

		_, err = tx.Exec(ctx, `UPDATE inbox SET intent_link_id=$4, intent_link_revision=$5,
			intent_policy_id=$6, intent_policy_version=$7, intent_desired_stage=$8,
			intent_attempt=$9, intent_completion='unknown', intent_evidence=''
			WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
			s.scope.SourceAccount, s.scope.TargetAccount, eventID, active.ID, active.Revision,
			intent.Policy.ID, intent.Policy.Version, intent.Desired, intent.Attempt)
		if err != nil {
			return err
		}
		work.Intent = &intent
		return appendAudit(ctx, tx, s.scope, work, at, "intent_frozen", "", nil)
	})
}

func (s *Session) RecordCompletion(ctx context.Context, eventID uuid.UUID, result ports.WriteResult, decision ports.Disposition, at time.Time) error {
	if result.Completion != ports.CompletionUnknown &&
		((result.Completion != ports.CompletionTerminal && result.Completion != ports.CompletionNoEffect) || result.Evidence == "") {
		return errors.New("invalid lifecycle completion evidence")
	}
	return s.transaction(ctx, "record lifecycle write completion", func(tx pgx.Tx) error {
		work, err := readWork(ctx, tx, s.scope, eventID)
		if err != nil {
			return err
		}
		if work.Status != ports.Processing || work.Intent == nil || work.Intent.Attempt != work.Attempt ||
			work.Intent.Completion != ports.CompletionUnknown {
			return errors.New("lifecycle completion has no current write intent")
		}
		work.Intent.Completion, work.Intent.Evidence = result.Completion, result.Evidence
		if err := applyDecision(&work, decision); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE inbox SET intent_completion=$4, intent_evidence=$5,
			status=$6, next_attempt_at=$7, reason=$8 WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
			s.scope.SourceAccount, s.scope.TargetAccount, eventID, result.Completion, result.Evidence,
			work.Status, nullableTime(work.NextAttempt), work.Reason)
		if err != nil {
			return err
		}
		return appendAudit(ctx, tx, s.scope, work, at, "completion_recorded", work.Reason, decision.ObservedStage)
	})
}

func (s *Session) Dispose(ctx context.Context, eventID uuid.UUID, decision ports.Disposition, at time.Time) error {
	if decision.Status == ports.Processing {
		return errors.New("disposition must leave processing state")
	}
	return s.transaction(ctx, "record lifecycle disposition", func(tx pgx.Tx) error {
		work, err := readWork(ctx, tx, s.scope, eventID)
		if err != nil {
			return err
		}
		if !processable(work.Status) {
			return errors.New("lifecycle work already disposed")
		}
		if err := applyDecision(&work, decision); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE inbox SET status=$4, next_attempt_at=$5, reason=$6
			WHERE source_account=$1 AND target_account=$2 AND event_id=$3`,
			s.scope.SourceAccount, s.scope.TargetAccount, eventID, work.Status, nullableTime(work.NextAttempt), work.Reason)
		if err != nil {
			return err
		}
		return appendAudit(ctx, tx, s.scope, work, at, "disposition_recorded", work.Reason, decision.ObservedStage)
	})
}

func applyDecision(work *ports.Work, decision ports.Disposition) error {
	switch decision.Status {
	case ports.Processing, ports.RetryWait, ports.ReconciliationRequired:
	case ports.Skipped, ports.Blocked, ports.DeadLetter:
		if unresolved(*work) {
			return errors.New("unresolved lifecycle intent must be preserved")
		}
	default:
		return errors.New("invalid lifecycle disposition")
	}
	needsRetryTime := decision.Status == ports.RetryWait
	hasRetryTime := !decision.NextAttempt.IsZero()
	if needsRetryTime != hasRetryTime {
		return errors.New("invalid lifecycle retry timing")
	}
	work.Status, work.NextAttempt, work.Reason = decision.Status, decision.NextAttempt, decision.Reason
	return nil
}

func processable(status ports.Status) bool {
	return status == ports.Pending || status == ports.Processing || status == ports.RetryWait
}

func unresolved(work ports.Work) bool {
	return work.Intent != nil && work.Intent.Completion != ports.CompletionNoEffect && work.Status != ports.Succeeded
}

func nullableTime(value time.Time) *time.Time {
	if value.IsZero() {
		return nil
	}
	value = databaseTime(value)
	return &value
}
