-- The api runs a module tool's call that needs the person's yes only on
-- a yes its own decision wrote (docs/explanation/trust-rules.md): confirmed_by names the person
-- who confirmed, set by decideAssistantConfirmation alone, and spent_at
-- when the api ran the call it approved, once. The work role, which
-- writes the calls and their state, writes neither, so it cannot make
-- up a yes or use one twice. The release before writes neither: a call a
-- person confirmed through it does not run on this release's api, and
-- the answer reads that it did not.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.confirmations ADD COLUMN confirmed_by uuid, ADD COLUMN spent_at timestamptz;
GRANT UPDATE (confirmed_by, spent_at) ON assistant.confirmations TO aiyori_app;
