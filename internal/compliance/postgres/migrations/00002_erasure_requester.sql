-- requested_by and requested_key: the account and the API key that asked
-- for the deletion, so the sweep names them in the audit entry it writes
-- when the request could not. audited_at: when user.deleted was recorded,
-- set in the same transaction, so it is recorded once. The release before
-- neither reads nor writes them; its rows name nobody. A second request
-- for a deletion that ended nothing renews requested_at.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE compliance.erasures
    ADD COLUMN requested_by uuid,
    ADD COLUMN requested_key uuid,
    ADD COLUMN audited_at timestamptz;
GRANT UPDATE (requested_at, requested_by, requested_key, audited_at) ON compliance.erasures TO aiyori_app;
