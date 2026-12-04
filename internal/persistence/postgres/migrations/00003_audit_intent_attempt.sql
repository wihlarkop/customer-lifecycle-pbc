-- +goose Up
ALTER TABLE audit_entries
    ADD COLUMN intent_attempt integer CHECK (intent_attempt BETWEEN 1 AND attempt);
