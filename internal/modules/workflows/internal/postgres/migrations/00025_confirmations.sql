-- A version whose steps send data out of Aiyori (call) acts without
-- asking only once the person whose rights act confirmed it in a browser
-- session (docs/adr/0037-workflows.md, "Autonomy"): a channel workflow's
-- owner, a person's own workflow's person; for a workspace workflow the admin who enabled the version
-- (enablers), while they are an admin. Writing or enabling it in a
-- session confirms it; with an API key it waits until they confirm it
-- there, which it finds among what waits for it (unconfirmed). Erasing
-- the person takes theirs. The release before neither
-- reads nor writes the tables.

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

-- Who last wrote or enabled each version: the one whose yes counts.
CREATE TABLE workflows.enablers (
    workflow_id uuid NOT NULL,
    version     integer NOT NULL CHECK (version >= 1),
    enabled_by  uuid NOT NULL,
    enabled_at  timestamptz NOT NULL,
    PRIMARY KEY (workflow_id, version)
);
CREATE INDEX enablers_by ON workflows.enablers (enabled_by);
GRANT SELECT, INSERT, DELETE ON workflows.enablers TO aiyori_app;
GRANT UPDATE (enabled_by, enabled_at) ON workflows.enablers TO aiyori_app;

-- The versions whose calls wait for their confirmer's yes, so each finds
-- them among what waits for them (listProposals, kind callConfirm). A
-- row comes when a run first waits at a call of the version, and goes
-- once the version is confirmed; one whose runs all ended is left out.
CREATE TABLE workflows.unconfirmed (
    id          uuid PRIMARY KEY,
    workflow_id uuid NOT NULL,
    version     integer NOT NULL CHECK (version >= 1),
    person_id   uuid NOT NULL,
    channel_id  uuid,
    account_id  uuid NOT NULL,
    created_at  timestamptz NOT NULL,
    UNIQUE (workflow_id, version, person_id)
);
CREATE INDEX unconfirmed_person ON workflows.unconfirmed (person_id, created_at, id);
GRANT SELECT, INSERT, DELETE ON workflows.unconfirmed TO aiyori_app;
