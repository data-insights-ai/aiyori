-- contract: v0.1.23 the people's Google connections move to the connectors module: a followed call's foreign key to meetings.connections goes, and the api may no longer write that table; the release before, while it still runs during the deploy or after a rollback, cannot connect or refresh a person's Google account (its writes are refused) and no longer deletes a person's followed calls with their connection, which this release's worker ends once it finds the account no longer connected
-- Google is a built-in connector of the connectors module (docs/explanation/connectors.md,
-- step 3): a person's Google connections, several accounts each, live
-- there with their tokens, and this module asks it for a fresh token.
-- This release's worker hands each row of meetings.connections over once
-- (its tokens opened with this module's key, the account asked of
-- Google, then adopted there sealed to that account) and deletes it, so
-- no usable copy stays here; meetings.connections goes in the contract
-- step (docs/explanation/connectors.md, step 12). A followed call keeps the account it was
-- created with, which follows it: empty for a call from before, which
-- follows the person's first account.

-- A row that keeps failing to move (Google refusing an API it needs,
-- the key service away) counts its rounds, goes behind the others and
-- is given up after a bounded number; the release before reads neither
-- column.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE meetings.calls
    DROP CONSTRAINT calls_user_id_tool_fkey,
    ADD COLUMN account text NOT NULL DEFAULT '' CHECK (length(account) <= 320);
-- The api only reads the rows it hands over, counts its tries and
-- deletes them.
REVOKE INSERT, UPDATE (access, calendar_details, created_at, expires_at, id, refreshed_at, sealed) ON meetings.connections FROM aiyori_app;
ALTER TABLE meetings.connections
    ADD COLUMN move_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN move_tried_at timestamptz;
GRANT UPDATE (move_attempts, move_tried_at) ON meetings.connections TO aiyori_app;
