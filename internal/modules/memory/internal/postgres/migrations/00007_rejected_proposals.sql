-- A workflow's proposal that a person rejected, or whose message was
-- deleted, by its id, kept after the entry went: the run that proposes
-- it again under that fixed id (a job that runs again) gets it as
-- rejected instead of bringing it back, and its waiting entry step reads
-- it as rejected (docs/adr/0037-workflows.md, "Once"). The rows name no
-- person; every retention sweep removes those older than 31 days, when
-- no run is open that could read them, whatever the channels' periods.
-- The release before neither reads nor writes the table.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE memory.rejected_proposals (
    entry_id     uuid PRIMARY KEY,
    workflow_run uuid NOT NULL,
    channel_id   uuid NOT NULL,
    rejected_at  timestamptz NOT NULL
);
CREATE INDEX rejected_proposals_rejected_at ON memory.rejected_proposals (rejected_at);
GRANT SELECT, INSERT, DELETE ON memory.rejected_proposals TO aiyori_app;
GRANT SELECT ON memory.rejected_proposals TO aiyori_work;
