-- contract: v0.3.0 the DROP INDEX removes only deliveries_pending, which this migration builds right after: an earlier run that was interrupted leaves it invalid, and no release before v0.3.0 knows it, so a rollback loses nothing.
-- The waiting deliveries of one integration (PendingDeliveries), which
-- every queued delivery counts against the cap: the index holds only
-- them, so the count does not read the integration's whole log. An index
-- only; the release before reads past it. It is built without blocking
-- the release still serving, so the file runs without a transaction.

-- +goose NO TRANSACTION
-- squawk-disable-assume-in-transaction
-- +goose Up
SET lock_timeout = '5s';
-- A build that failed (lock_timeout) leaves an invalid index behind, so
-- the next run drops it first.
DROP INDEX CONCURRENTLY IF EXISTS integrations.deliveries_pending;
CREATE INDEX CONCURRENTLY deliveries_pending ON integrations.deliveries (integration_id) WHERE status = 'pending';
RESET lock_timeout;
