-- A message a person's service account proposes, for its owner to send
-- as the account, edit or discard (scheduledmessages.Proposal). user_id
-- is the account, owner_id its owner when it proposed, key_id the key it
-- proposed with; ids are identity's and chat's, not foreign keys across
-- schemas. A sent or discarded proposal is deleted.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE scheduledmessages.proposals (
    id             uuid PRIMARY KEY,
    user_id        uuid NOT NULL,
    owner_id       uuid NOT NULL,
    key_id         uuid,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    markdown       text NOT NULL CHECK (length(markdown) BETWEEN 1 AND 40000),
    created_at     timestamptz NOT NULL
);
CREATE INDEX proposals_owner ON scheduledmessages.proposals (owner_id, created_at, id);
CREATE INDEX proposals_user ON scheduledmessages.proposals (user_id);
GRANT SELECT, INSERT, DELETE ON scheduledmessages.proposals TO aiyori_app;
