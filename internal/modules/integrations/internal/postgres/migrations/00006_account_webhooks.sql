-- widens: integrations_kind_check takes account, a service account's own webhook (webhooks/accounts.go); no release before v0.3.0 runs on a row of it: the upgrade to v0.3.0 stops the release before first (STOP in deploy/upgrade.env, 00007's contraction), and a rollback below v0.3.0 restores the database from before the deploy (deploy/OPERATIONS.md, "Roll back")
-- widens: integrations_check lets an account webhook go without a channel, as a command does; every row an earlier release wrote passes it
--
-- An account webhook belongs to a service account, not a channel: it
-- sends the account's direct messages, mentions and replies in its
-- threads to its owner's tool. Both checks are validated by 00007, so
-- this migration holds its lock only for the swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.integrations DROP CONSTRAINT integrations_kind_check,
    ADD CONSTRAINT integrations_kind_check CHECK (kind IN ('incoming', 'outgoing', 'command', 'account')) NOT VALID,
    DROP CONSTRAINT integrations_check,
    ADD CONSTRAINT integrations_check CHECK ((kind IN ('command', 'account')) = (channel_id IS NULL)) NOT VALID;
