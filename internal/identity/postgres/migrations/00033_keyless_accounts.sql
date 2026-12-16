-- keyless_accounts are service accounts that never hold an API key or an
-- OAuth grant: a workflow's (docs/adr/0037-workflows.md, "Identity"),
-- which only the workflows module acts as, through PrincipalOf without a
-- key. Issuing them a key is refused, and a key that reached one anyway
-- authenticates nothing. A release before reads it not and creates no
-- such account.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE identity.keyless_accounts (
    user_id    uuid PRIMARY KEY REFERENCES identity.users (id) ON DELETE CASCADE,
    created_at timestamptz NOT NULL
);
GRANT SELECT, INSERT ON identity.keyless_accounts TO aiyori_app;
