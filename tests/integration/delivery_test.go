package integration_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/adapters/hubspot"
	"github.com/wihlarkop/customer-lifecycle-pbc/internal/ports"
)

func TestLifecycleDelivery(t *testing.T) {
	f := approvedFixture(t)
	ctx := t.Context()
	session := f.acquire()
	reader := f.reader()
	check(t, session.SeedLink(ctx, f.link))
	processor := f.processor(session)

	before, ok := f.target.Company(targetRef)
	if !ok || before.LifecycleStage == nil || *before.LifecycleStage != "lead" {
		t.Fatalf("unexpected starting Company fixture: %+v", before)
	}
	f.win(sourceDealRef)
	delivery := f.notification("original-win", sourceDealRef, sourceOrgRef)
	if !delivery.Event.TriggersReconciliation() {
		t.Fatalf("expected exact open-to-won delivery: %+v", delivery.Event.Data)
	}
	first := f.accept(processor, delivery)
	assertWork(t, first, ports.Pending, "", 0)
	confirmed := f.process(processor, delivery)
	assertWork(t, confirmed, ports.Succeeded, "observed_satisfied", 1)
	snapshot, event := f.assertConfirmation(reader, delivery, f.now)
	f.assertOnlyCustomerPatch()
	after, ok := f.target.Company(targetRef)
	if !ok || after.LifecycleStage == nil || *after.LifecycleStage != "customer" ||
		after.Name != before.Name || after.Domain != before.Domain || after.Industry != before.Industry ||
		after.Business != before.Business {
		t.Fatalf("unexpected Company profile after patch: %+v", after)
	}
	twin, ok := f.target.Company(otherTargetRef)
	if !ok || twin.LifecycleStage == nil || *twin.LifecycleStage != "lead" {
		t.Fatalf("unapproved same-domain Company changed: %+v", twin)
	}

	beforeDuplicate := f.audit(reader, delivery.Event.EventID)
	duplicate := f.accept(processor, f.notification("original-win", sourceDealRef, sourceOrgRef))
	assertWork(t, duplicate, ports.Succeeded, "observed_satisfied", 1)
	assertWork(t, f.process(processor, delivery), ports.Succeeded, "observed_satisfied", 1)
	if afterDuplicate := f.audit(reader, delivery.Event.EventID); len(afterDuplicate) != len(beforeDuplicate) {
		t.Fatalf("duplicate added audit entries: %d -> %d", len(beforeDuplicate), len(afterDuplicate))
	}
	f.assertOnlyCustomerPatch()

	f.now = f.now.Add(time.Hour)
	changed := f.notification("original-win", sourceDealRef, sourceOrgRef)
	if changed.Key != delivery.Key || changed.Event.EventID != delivery.Event.EventID ||
		changed.Event.OccurredAt.Equal(delivery.Event.OccurredAt) {
		t.Fatalf("changed-content fixture must reuse the delivery identity with different content")
	}
	if _, err := processor.Accept(ctx, changed); !errors.Is(err, ports.ErrIngressConflict) {
		t.Fatalf("same delivery ID with changed content returned %v; want conflict", err)
	}
	work, err := session.Work(ctx, delivery.Event.EventID)
	check(t, err)
	assertWork(t, work, ports.Succeeded, "observed_satisfied", 1)
	if !work.Event.OccurredAt.Equal(delivery.Event.OccurredAt) {
		t.Fatalf("conflict replaced stored event content: %s", work.Event.OccurredAt)
	}
	entries := f.audit(reader, delivery.Event.EventID)
	if len(entries) != len(beforeDuplicate)+1 || entries[len(entries)-1].Action != "ingress_conflict" {
		t.Fatalf("conflict audit = %+v", entries)
	}
	active, err := session.ActiveLink(ctx, orgID)
	check(t, err)
	if active != f.link {
		t.Fatalf("duplicate/conflict modified the approved link: %+v", active)
	}
	var linkCount int
	check(t, f.sql.QueryRow(ctx, "SELECT count(*) FROM identity_links").Scan(&linkCount))
	if linkCount != 1 {
		t.Fatalf("approved link row count = %d; want 1", linkCount)
	}

	f.win(secondDealRef)
	laterDelivery := f.notification("later-win", secondDealRef, sourceOrgRef)
	if laterDelivery.Event.EventID == delivery.Event.EventID || laterDelivery.Event.Data.DealID != secondDealID {
		t.Fatalf("later fixture must have a distinct causation and basis: %+v", laterDelivery.Event)
	}
	f.accept(processor, laterDelivery)
	assertWork(t, f.process(processor, laterDelivery), ports.Succeeded, "observed_same_stage", 1)
	afterSnapshot, afterEvent := f.assertConfirmation(reader, delivery, startTime)
	if afterSnapshot != snapshot || afterEvent != event {
		t.Fatalf("same-stage observation modified the stored snapshot or event")
	}
	laterAudit := f.audit(reader, laterDelivery.Event.EventID)
	last := laterAudit[len(laterAudit)-1]
	if last.Action != "finalized" || last.Status != ports.Succeeded || last.DealID != secondDealID ||
		!last.At.Equal(f.now) || last.ObservedStage == nil || *last.ObservedStage != snapshot.Stage {
		t.Fatalf("same-stage audit = %+v", last)
	}
	f.assertOnlyCustomerPatch()
}

func TestUnapprovedDomainCandidatesNeverAuthorizeMutation(t *testing.T) {
	twins := []hubspot.Company{company(targetRef, "example.test"), company(otherTargetRef, "https://WWW.example.test./path")}
	cases := []struct {
		reason    string
		companies []hubspot.Company
	}{
		{"unresolved", []hubspot.Company{company(otherTargetRef, "sub.example.test")}},
		{"approval_required", twins[:1]},
		{"ambiguous", twins},
	}
	for _, tc := range cases {
		t.Run(tc.reason, func(t *testing.T) {
			f := newFixture(t, ptr(false), "New Business", tc.companies)
			session := f.acquire()
			reader := f.reader()
			processor := f.processor(session)
			f.win(sourceDealRef)
			delivery := f.notification("unapproved-win", sourceDealRef, sourceOrgRef)
			f.accept(processor, delivery)
			work := f.process(processor, delivery)
			assertWork(t, work, ports.Blocked, tc.reason, 1)
			if work.Intent != nil {
				t.Fatalf("unapproved event created an intent: %+v", work.Intent)
			}
			if _, err := session.ActiveLink(t.Context(), orgID); !errors.Is(err, ports.ErrNotFound) {
				t.Fatalf("candidate lookup created an active link: %v", err)
			}
			entries := f.audit(reader, delivery.Event.EventID)
			if last := entries[len(entries)-1]; last.Status != ports.Blocked || last.Reason != tc.reason {
				t.Fatalf("candidate block audit = %+v", last)
			}
			if patches := f.target.Patches(); len(patches) != 0 {
				t.Fatalf("unapproved candidate caused mutation: %+v", patches)
			}
			f.assertNoConfirmation(reader, orgID, delivery.Event.EventID)
		})
	}
}

func TestNativeEligibilityBeforeDispatch(t *testing.T) {
	cases := []struct {
		name   string
		person *bool
		kind   string
		win    bool
		orgRef string
		status ports.Status
		reason string
	}{
		{"renewal", ptr(false), "Renewal", true, sourceOrgRef, ports.Skipped, "ineligible_deal_kind"},
		{"test_deal", ptr(false), "Test", true, sourceOrgRef, ports.Skipped, "ineligible_deal_kind"},
		{"individual", ptr(true), "New Business", true, sourceOrgRef, ports.Skipped, "ineligible_organization_kind"},
		{"not_currently_won", ptr(false), "New Business", false, sourceOrgRef, ports.Skipped, "source_not_won"},
		{"deal_kind_unknown", ptr(false), "Custom", true, sourceOrgRef, ports.Blocked, "unknown_deal_kind"},
		{"organization_kind_unknown", nil, "New Business", true, sourceOrgRef, ports.Blocked, "unknown_organization_kind"},
		{"association_mismatch", ptr(false), "New Business", true, otherOrgRef, ports.Blocked, "source_association_mismatch"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t, tc.person, tc.kind, []hubspot.Company{company(targetRef, "example.test")})
			session := f.acquire()
			reader := f.reader()
			check(t, session.SeedLink(t.Context(), f.link))
			processor := f.processor(session)
			if tc.win {
				f.win(sourceDealRef)
			}
			delivery := f.notification("eligibility-check", sourceDealRef, tc.orgRef)
			f.accept(processor, delivery)
			work := f.process(processor, delivery)
			assertWork(t, work, tc.status, tc.reason, 1)
			if work.Intent != nil || len(f.target.Patches()) != 0 {
				t.Fatalf("ineligible input reached dispatch: %+v", work.Intent)
			}
			f.assertNoConfirmation(reader, delivery.Event.Data.OrganizationID, delivery.Event.EventID)
			entries := f.audit(reader, delivery.Event.EventID)
			if last := entries[len(entries)-1]; last.Status != tc.status || last.Reason != tc.reason || last.EventID == uuid.Nil {
				t.Fatalf("ineligible input disposition audit = %+v", last)
			}
		})
	}
}
