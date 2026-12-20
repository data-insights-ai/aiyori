-- Groups that follow a Google Group (docs/explanation/user-groups.md): an admin links a
-- group to a Google Group's address; its members then come from the
-- Google Group alone, nested groups resolved, matched to accounts by the
-- address Google vouched for. unmatched lists the Google Group's people
-- without an account; synced_at is the last time they were read,
-- google_error why the last read failed and since when. A group is
-- managed by SCIM, a claim or a Google Group, never two of them.
-- google_watch holds the channels on which Google tells of the activity
-- of its admins and of the Google Groups app, their tokens as hashes
-- only; google_round lets one api replica at a time read the groups and
-- keeps that Google told of a change until a round read it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE groups.groups
    ADD COLUMN google_group text CHECK (length(google_group) BETWEEN 3 AND 254),
    ADD COLUMN google_unmatched text[] NOT NULL DEFAULT '{}',
    ADD COLUMN google_synced_at timestamptz,
    ADD COLUMN google_error text CHECK (google_error IN ('disconnected', 'refused', 'notFound', 'tooLarge', 'unavailable')),
    ADD COLUMN google_failed_at timestamptz,
    ADD CONSTRAINT groups_google UNIQUE (google_group),
    ADD CONSTRAINT groups_google_one_manager CHECK (google_group IS NULL OR (managed_by IS NULL AND claim_provider IS NULL));
GRANT UPDATE (google_group, google_unmatched, google_synced_at, google_error, google_failed_at) ON groups.groups TO aiyori_app;

CREATE TABLE groups.google_watch (
    app         text PRIMARY KEY CHECK (app IN ('admin', 'groups')),
    channel_id  text NOT NULL,
    token_hash  bytea NOT NULL,
    resource_id text NOT NULL,
    expires_at  timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE ON groups.google_watch TO aiyori_app;
GRANT UPDATE (channel_id, token_hash, resource_id, expires_at) ON groups.google_watch TO aiyori_app;

CREATE TABLE groups.google_round (
    id           text PRIMARY KEY CHECK (id = 'round'),
    leased_until timestamptz NOT NULL,
    pushed_at    timestamptz
);
GRANT SELECT, INSERT ON groups.google_round TO aiyori_app;
GRANT UPDATE (leased_until, pushed_at) ON groups.google_round TO aiyori_app;
