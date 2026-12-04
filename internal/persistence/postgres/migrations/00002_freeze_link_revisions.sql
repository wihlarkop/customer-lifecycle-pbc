-- +goose Up

-- Retained link revisions are the private target of outstanding write intents.
-- Stewards can retire a revision by changing active and record a new revision.
-- +goose StatementBegin
CREATE FUNCTION preserve_identity_link_revision() RETURNS trigger
LANGUAGE plpgsql AS $$
BEGIN
    IF (to_jsonb(OLD) - 'active') IS DISTINCT FROM (to_jsonb(NEW) - 'active') THEN
        RAISE EXCEPTION 'identity link revision evidence is immutable'
            USING ERRCODE = 'check_violation';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER identity_link_revision_immutable
    BEFORE UPDATE ON identity_links
    FOR EACH ROW EXECUTE FUNCTION preserve_identity_link_revision();
