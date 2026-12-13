-- The enabled people of a role (EnabledWithRole): the admins whom a change
-- is told to, looked up at every run's end, without reading every account.
-- Not CONCURRENTLY: each migration runs in a transaction, which forbids it.

-- +goose Up
CREATE INDEX users_enabled_role ON identity.users (role, id)
    WHERE kind = 'person' AND disabled_at IS NULL AND deleted_at IS NULL;
