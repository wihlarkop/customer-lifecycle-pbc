package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

// SeedLink installs an approved fixture link once. It never changes or
// reactivates an existing link revision.
func (s *Session) SeedLink(ctx context.Context, link ports.Link) error {
	if link.ID == uuid.Nil || link.OrganizationID == uuid.Nil || link.Revision < 1 ||
		link.Source == "" || link.Target == "" || link.ApprovedBy == "" || link.ApprovedAt.IsZero() {
		return errors.New("invalid approved fixture link")
	}
	link.ApprovedAt = databaseTime(link.ApprovedAt)
	return s.transaction(ctx, "seed approved fixture link", func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `
			INSERT INTO identity_links (source_account, target_account, link_id, revision,
				organization_id, source_ref, target_ref, approved_by, approved_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (source_account, target_account, link_id, revision) DO NOTHING`,
			s.scope.SourceAccount, s.scope.TargetAccount, link.ID, link.Revision,
			link.OrganizationID, link.Source, link.Target, link.ApprovedBy, link.ApprovedAt)
		if err != nil {
			return err
		}
		existing, err := activeLink(ctx, tx, s.scope, link.OrganizationID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !sameLink(existing, link)) {
			return errors.New("approved fixture link conflicts with stored revision")
		}
		return err
	})
}

func (s *Session) ActiveLink(ctx context.Context, organizationID uuid.UUID) (ports.Link, error) {
	if s.conn.IsClosed() {
		return ports.Link{}, ports.ErrSessionLost
	}
	link, err := activeLink(ctx, s.conn, s.scope, organizationID)
	return link, s.sessionError("read active approved link", err)
}

const linkFields = `link_id, revision, organization_id, source_ref, target_ref, approved_by, approved_at`

func activeLink(ctx context.Context, db rowQuerier, scope ports.Scope, organizationID uuid.UUID) (ports.Link, error) {
	// In a transaction, keep an approved revision active through the commit.
	return scanLink(db.QueryRow(ctx, `SELECT `+linkFields+` FROM identity_links
		WHERE source_account=$1 AND target_account=$2 AND organization_id=$3 AND active FOR SHARE`,
		scope.SourceAccount, scope.TargetAccount, organizationID))
}

func linkRevision(ctx context.Context, db rowQuerier, scope ports.Scope, id uuid.UUID, revision int) (ports.Link, error) {
	return scanLink(db.QueryRow(ctx, `SELECT `+linkFields+` FROM identity_links
		WHERE source_account=$1 AND target_account=$2 AND link_id=$3 AND revision=$4`,
		scope.SourceAccount, scope.TargetAccount, id, revision))
}

func scanLink(row pgx.Row) (ports.Link, error) {
	var link ports.Link
	err := row.Scan(&link.ID, &link.Revision, &link.OrganizationID, &link.Source, &link.Target,
		&link.ApprovedBy, &link.ApprovedAt)
	link.ApprovedAt = link.ApprovedAt.UTC()
	return link, err
}

func sameLink(first, second ports.Link) bool {
	return first.ID == second.ID && first.Revision == second.Revision && first.OrganizationID == second.OrganizationID &&
		first.Source == second.Source && first.Target == second.Target && first.ApprovedBy == second.ApprovedBy &&
		databaseTime(first.ApprovedAt).Equal(databaseTime(second.ApprovedAt))
}

func databaseTime(t time.Time) time.Time { return t.UTC().Truncate(time.Microsecond) }
