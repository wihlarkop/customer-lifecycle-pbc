-- +goose Up
CREATE TABLE identity_links (
    source_account text NOT NULL CHECK (source_account <> ''),
    target_account text NOT NULL CHECK (target_account <> ''),
    link_id uuid NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    organization_id uuid NOT NULL,
    source_ref text NOT NULL CHECK (source_ref <> ''),
    target_ref text NOT NULL CHECK (target_ref <> ''),
    approved_by text NOT NULL CHECK (approved_by <> ''),
    approved_at timestamptz NOT NULL,
    active boolean NOT NULL DEFAULT true,
    PRIMARY KEY (source_account, target_account, link_id, revision)
);

CREATE UNIQUE INDEX identity_links_active_organization
    ON identity_links (source_account, target_account, organization_id) WHERE active;
CREATE UNIQUE INDEX identity_links_active_source
    ON identity_links (source_account, target_account, source_ref) WHERE active;
CREATE UNIQUE INDEX identity_links_active_target
    ON identity_links (source_account, target_account, target_ref) WHERE active;

CREATE TABLE inbox (
    event_id uuid PRIMARY KEY,
    source_account text NOT NULL,
    target_account text NOT NULL,
    ingress_key text NOT NULL CHECK (ingress_key <> ''),
    organization_id uuid NOT NULL,
    deal_id uuid NOT NULL,
    payload jsonb NOT NULL,
    digest bytea NOT NULL CHECK (octet_length(digest) = 32),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN (
        'pending', 'processing', 'retry_wait', 'skipped', 'blocked', 'dead_letter',
        'reconciliation_required', 'succeeded'
    )),
    attempts integer NOT NULL DEFAULT 0 CHECK (attempts BETWEEN 0 AND 3),
    next_attempt_at timestamptz,
    reason text NOT NULL DEFAULT '',
    intent_link_id uuid,
    intent_link_revision integer,
    intent_policy_id text CHECK (intent_policy_id = 'customer-lifecycle'),
    intent_policy_version integer CHECK (intent_policy_version = 1),
    intent_desired_stage text CHECK (intent_desired_stage = 'customer'),
    intent_attempt integer CHECK (intent_attempt BETWEEN 1 AND attempts),
    intent_completion text CHECK (intent_completion IN ('unknown', 'terminal', 'no_effect')),
    intent_evidence text NOT NULL DEFAULT '',
    UNIQUE (source_account, target_account, ingress_key),
    FOREIGN KEY (source_account, target_account, intent_link_id, intent_link_revision)
        REFERENCES identity_links (source_account, target_account, link_id, revision),
    CHECK ((status = 'retry_wait') = (next_attempt_at IS NOT NULL)),
    CHECK (num_nonnulls(intent_link_id, intent_link_revision, intent_policy_id, intent_policy_version,
        intent_desired_stage, intent_attempt, intent_completion) IN (0, 7)),
    CHECK (intent_completion NOT IN ('terminal', 'no_effect') OR intent_evidence <> ''),
    CHECK (intent_completion IS DISTINCT FROM 'unknown' OR status <> 'succeeded'),
    CHECK (intent_completion NOT IN ('unknown', 'terminal') OR status IN (
        'processing', 'retry_wait', 'reconciliation_required', 'succeeded'
    ))
);

CREATE INDEX inbox_unresolved_organization
    ON inbox (source_account, target_account, organization_id)
    WHERE intent_completion IN ('unknown', 'terminal') AND status <> 'succeeded';

CREATE TABLE lifecycle_assessments (
    source_account text NOT NULL,
    target_account text NOT NULL,
    organization_id uuid NOT NULL,
    stage text NOT NULL CHECK (stage IN ('customer', 'advocate')),
    revision integer NOT NULL CHECK (revision > 0),
    policy_id text NOT NULL CHECK (policy_id = 'customer-lifecycle'),
    policy_version integer NOT NULL CHECK (policy_version = 1),
    basis_deal_id uuid NOT NULL,
    stage_confirmed_at timestamptz NOT NULL,
    PRIMARY KEY (source_account, target_account, organization_id)
);

CREATE TABLE audit_entries (
    audit_id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    source_account text NOT NULL,
    target_account text NOT NULL,
    event_id uuid NOT NULL REFERENCES inbox (event_id),
    organization_id uuid NOT NULL,
    deal_id uuid NOT NULL,
    recorded_at timestamptz NOT NULL,
    attempt integer NOT NULL,
    action text NOT NULL,
    status text NOT NULL,
    reason text NOT NULL DEFAULT '',
    observed_stage text CHECK (observed_stage IN ('', 'prospect', 'qualified', 'evaluating', 'customer', 'advocate')),
    link_id uuid,
    link_revision integer,
    completion text NOT NULL DEFAULT '',
    evidence text NOT NULL DEFAULT ''
);

CREATE INDEX audit_entries_event ON audit_entries (source_account, target_account, event_id, audit_id);
CREATE INDEX audit_entries_organization ON audit_entries (source_account, target_account, organization_id, audit_id);

CREATE TABLE outbox (
    event_id uuid PRIMARY KEY,
    source_account text NOT NULL,
    target_account text NOT NULL,
    organization_id uuid NOT NULL,
    revision integer NOT NULL CHECK (revision > 0),
    payload jsonb NOT NULL,
    created_at timestamptz NOT NULL,
    UNIQUE (source_account, target_account, organization_id, revision),
    FOREIGN KEY (source_account, target_account, organization_id)
        REFERENCES lifecycle_assessments (source_account, target_account, organization_id)
);
