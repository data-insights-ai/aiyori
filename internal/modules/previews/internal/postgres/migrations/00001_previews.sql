-- The link previews module (docs/adr/0017-shared-channels-and-link-previews.md,
-- docs/adr/0018-feature-modules.md): up to three links per message, by
-- position, with the title, description and site name their page gives,
-- fetched by the api through the egress client. Pending rows are the
-- queue: the outbox relay hands the module each posted, edited or
-- deleted message, and the worker claims a pending row with a lease. A
-- row names the message's channel and thread, which the realtime event of
-- a ready preview needs, so the worker reads no schema but its own. They go with their message: replaced by an edit,
-- deleted with its text, removed by retention (ON DELETE CASCADE). Page
-- metadata only: who posted the link is chat's.

-- +goose Up
CREATE SCHEMA previews;
GRANT USAGE ON SCHEMA previews TO aiyori_app;

CREATE TABLE previews.links (
    message_id      uuid NOT NULL REFERENCES chat.messages (id) ON DELETE CASCADE,
    position        smallint NOT NULL CHECK (position BETWEEN 0 AND 2),
    channel_id      uuid NOT NULL,
    thread_root_id  uuid,
    url             text NOT NULL CHECK (char_length(url) <= 2048),
    state           text NOT NULL CHECK (state IN ('pending', 'ready', 'failed', 'removed')),
    title           text NOT NULL DEFAULT '' CHECK (char_length(title) <= 300),
    description     text NOT NULL DEFAULT '' CHECK (char_length(description) <= 1000),
    site_name       text NOT NULL DEFAULT '' CHECK (char_length(site_name) <= 100),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    PRIMARY KEY (message_id, position),
    CHECK ((state = 'pending') = (next_attempt_at IS NOT NULL))
);
CREATE INDEX links_due ON previews.links (next_attempt_at) WHERE state = 'pending';
GRANT SELECT, INSERT, DELETE, UPDATE (state, title, description, site_name, attempts, next_attempt_at)
    ON previews.links TO aiyori_app;
