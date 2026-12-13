-- sign_on_refused_at: when the admins were last told of a sign-on refused
-- for the account's address (signon refused). It is set in the
-- transaction that writes their notices, at most once a day, so retries
-- do not flood the admins and an aborted request does not silence them.
-- The release before neither reads nor writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.users ADD COLUMN sign_on_refused_at timestamptz;
GRANT UPDATE (sign_on_refused_at) ON identity.users TO aiyori_app;
