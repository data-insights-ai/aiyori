-- The compliance module (docs/adr/0016-retention-and-personal-data.md):
-- the workspace's retention policy, the channels' own shorter ones, and
-- the account deletions not yet finished, which the sweep completes.

-- +goose Up
CREATE SCHEMA compliance;
GRANT USAGE ON SCHEMA compliance TO aiyori_app;

-- One row: how long messages (0 for ever) and notifications are kept.
CREATE TABLE compliance.policy (
    id                     boolean PRIMARY KEY DEFAULT true CHECK (id),
    message_days           integer NOT NULL CHECK (message_days BETWEEN 0 AND 36500),
    notification_read_days integer NOT NULL,
    notification_days      integer NOT NULL CHECK (notification_days BETWEEN 1 AND 3650),
    updated_at             timestamptz NOT NULL,
    CHECK (notification_read_days BETWEEN 1 AND notification_days)
);
GRANT SELECT, INSERT, UPDATE ON compliance.policy TO aiyori_app;

CREATE TABLE compliance.channel_policies (
    channel_id   uuid PRIMARY KEY,
    message_days integer NOT NULL CHECK (message_days BETWEEN 1 AND 36500),
    updated_at   timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE, DELETE ON compliance.channel_policies TO aiyori_app;

-- A deletion of an account that has begun; the row goes once every
-- module removed its part. visitor marks a demo visitor's, whose erasure
-- also removes what the visitor left in chat and the account itself, also
-- when the sweep finishes it later. kept is what each module's part read
-- before the account ended (internal/module.Personal.Prepare), as JSON by
-- module: the assistants a person owned, say, which identity hands to the
-- organization.
CREATE TABLE compliance.erasures (
    user_id      uuid PRIMARY KEY,
    requested_at timestamptz NOT NULL,
    visitor      boolean NOT NULL DEFAULT false,
    kept         jsonb NOT NULL DEFAULT '{}'
);
GRANT SELECT, INSERT, DELETE ON compliance.erasures TO aiyori_app;
