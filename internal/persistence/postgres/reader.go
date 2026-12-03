package postgres

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/domain"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

// Reader uses a separate connection and does not acquire the mutator lock.
type Reader struct {
	conn  *pgx.Conn
	scope ports.Scope
}

var _ ports.Inspection = (*Reader)(nil)

func OpenReader(ctx context.Context, dsn string, scope ports.Scope) (*Reader, error) {
	conn, err := openConnection(ctx, dsn, scope)
	if err != nil {
		return nil, err
	}
	if _, _, err := pinSchema(ctx, conn); err != nil {
		closeConnection(conn)
		return nil, err
	}
	return &Reader{conn: conn, scope: scope}, nil
}

func (r *Reader) Close(ctx context.Context) error {
	return databaseError("close PostgreSQL reader", r.conn.Close(ctx))
}

func (r *Reader) Assessment(ctx context.Context, org uuid.UUID) (domain.Assessment, error) {
	value, err := readAssessment(ctx, r.conn, r.scope, org)
	return value, databaseError("read lifecycle assessment", err)
}

func (r *Reader) Outbox(ctx context.Context, org uuid.UUID) ([]domain.LifecycleEvent, error) {
	rows, err := r.conn.Query(ctx, `SELECT payload FROM outbox
		WHERE source_account=$1 AND target_account=$2 AND organization_id=$3 ORDER BY revision`,
		r.scope.SourceAccount, r.scope.TargetAccount, org)
	if err != nil {
		return nil, databaseError("read committed lifecycle events", err)
	}
	events, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (domain.LifecycleEvent, error) {
		var event domain.LifecycleEvent
		err := row.Scan(&event)
		return event, err
	})
	return events, databaseError("read committed lifecycle events", err)
}

func (r *Reader) Audit(ctx context.Context, eventID, org uuid.UUID) ([]ports.AuditEntry, error) {
	if (eventID == uuid.Nil) == (org == uuid.Nil) {
		return nil, errors.New("audit requires one event or organization ID")
	}
	rows, err := r.conn.Query(ctx, `SELECT event_id, organization_id, deal_id, recorded_at, attempt, action,
		status, reason, observed_stage, link_id, COALESCE(link_revision,0), COALESCE(intent_attempt,0), completion, evidence
		FROM audit_entries WHERE source_account=$1 AND target_account=$2
			AND (event_id=$3 OR organization_id=$4) ORDER BY audit_id`,
		r.scope.SourceAccount, r.scope.TargetAccount, nullableID(eventID), nullableID(org))
	if err != nil {
		return nil, databaseError("read lifecycle audit", err)
	}
	entries, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (ports.AuditEntry, error) {
		var entry ports.AuditEntry
		err := row.Scan(&entry.EventID, &entry.OrganizationID, &entry.DealID, &entry.At, &entry.Attempt, &entry.Action,
			&entry.Status, &entry.Reason, &entry.ObservedStage, &entry.LinkID, &entry.LinkRevision, &entry.IntentAttempt, &entry.Completion, &entry.Evidence)
		entry.At = entry.At.UTC()
		return entry, err
	})
	return entries, databaseError("read lifecycle audit", err)
}

func nullableID(id uuid.UUID) *uuid.UUID {
	if id == uuid.Nil {
		return nil
	}
	return &id
}
