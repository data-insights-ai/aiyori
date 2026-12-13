-- A proposal being sent keeps the id its message is posted with, whether
-- that text is the owner's edit, and how long that send holds it
-- (scheduledmessages.Proposal.MessageID, Edited, ClaimedUntil): the
-- proposal is deleted only once chat has the message, and a send after
-- one that failed midway first asks chat for that id, so it is posted
-- once. The release before reads and writes none of the columns.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE scheduledmessages.proposals ADD COLUMN message_id uuid, ADD COLUMN claimed_until timestamptz,
    ADD COLUMN edited boolean NOT NULL DEFAULT false;
GRANT UPDATE (message_id, claimed_until, edited) ON scheduledmessages.proposals TO aiyori_app;
