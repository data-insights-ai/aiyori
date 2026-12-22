-- Who may ask an external agent where it is no member, its owner's choice
-- with the opt-in (docs/explanation/agents.md, "Mention without
-- membership"): owner, members or, for the organization's agent,
-- everyone. An opt-in from before, and one the release before writes
-- after a rollback, keeps members, which is what it allowed. The check
-- comes NOT VALID, so its lock is short; 00011 validates it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE invocations.envelopes ADD COLUMN askers text NOT NULL DEFAULT 'members',
    ADD CONSTRAINT envelopes_askers_check CHECK (askers IN ('owner', 'members', 'everyone')) NOT VALID;
GRANT UPDATE (askers) ON invocations.envelopes TO aiyori_app;
