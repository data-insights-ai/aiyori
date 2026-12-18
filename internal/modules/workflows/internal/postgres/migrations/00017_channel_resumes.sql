-- channel_resumes: when an admin last resumed a workspace workflow in one
-- channel it paused in alone (docs/adr/0037-workflows.md, "A label as a
-- place"): its failed runs in a row there count from then, as a whole
-- workflow's count from enabled_at. A new table, which the release before
-- neither reads nor writes; its failures count from enabled_at alone.

-- +goose Up
SET LOCAL lock_timeout = '5s';

CREATE TABLE workflows.channel_resumes (
    workflow_id uuid NOT NULL REFERENCES workflows.workflows (id) ON DELETE CASCADE,
    channel_id  uuid NOT NULL,
    resumed_at  timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, channel_id)
);
GRANT SELECT, INSERT ON workflows.channel_resumes TO aiyori_app;
GRANT UPDATE (resumed_at) ON workflows.channel_resumes TO aiyori_app;
