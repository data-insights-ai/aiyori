-- The drafts module: one draft per person and place (a channel, or a
-- thread in it). Channel and user ids are chat's and identity's; they are
-- not foreign keys across schemas. The text is the person's own until it
-- is posted, and never kept for an end-to-end encrypted channel (chat
-- refuses those places).

-- +goose Up
CREATE SCHEMA drafts;
GRANT USAGE ON SCHEMA drafts TO aiyori_app;

CREATE TABLE drafts.drafts (
    id             uuid PRIMARY KEY,
    user_id        uuid NOT NULL,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    markdown       text NOT NULL CHECK (length(markdown) BETWEEN 1 AND 40000),
    updated_at     timestamptz NOT NULL,
    CONSTRAINT drafts_place UNIQUE NULLS NOT DISTINCT (user_id, channel_id, thread_root_id)
);
GRANT SELECT, INSERT, UPDATE (markdown, updated_at), DELETE ON drafts.drafts TO aiyori_app;
