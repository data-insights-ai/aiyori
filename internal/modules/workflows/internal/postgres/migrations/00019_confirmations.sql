-- A version whose steps send data out of Aiyori (call) acts without
-- asking only once the person whose rights act confirmed it in a browser
-- session (docs/adr/0037-workflows.md, "Autonomy"): its owner, for a
-- workspace workflow an admin. Writing or enabling it in a session
-- confirms it; with an API key it waits until they confirm it there. A
-- new owner's version counts only with their own confirmation. Erasing
-- the person takes theirs. The release before neither reads nor writes
-- the table.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE workflows.confirmations (
    workflow_id  uuid NOT NULL,
    version      integer NOT NULL CHECK (version >= 1),
    confirmed_by uuid NOT NULL,
    confirmed_at timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, version, confirmed_by)
);
CREATE INDEX confirmations_by ON workflows.confirmations (confirmed_by);
GRANT SELECT, INSERT, DELETE ON workflows.confirmations TO aiyori_app;
