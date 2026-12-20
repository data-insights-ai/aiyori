-- widens: integrations_kind_check takes workflow (a workflow's own row: its webhook trigger's token and its signing secret's generation) and endpoint (a URL a workflow's call step sends to, with its bearer token), ADR 0037 Consequences; the release before reads such a row only by a delivery's or a token's id: its VerifyToken takes incoming alone, and it skips a delivery that names no message
-- widens: integrations_check lets a workflow's rows go without a channel, as a command does; every row an earlier release wrote passes it
-- widens: integrations_check2 lets a workflow's own row hold a token, as an incoming webhook does; every row an earlier release wrote passes it
-- widens: integrations_url lets a workflow's own row go without a URL, as an incoming webhook does; every row an earlier release wrote passes it
--
-- A workflow's rows name it (workflow_id) and keep the generation its
-- signing secret is derived with, which rotating counts up; created_by
-- names the workflow too, whose versions name who wrote them, and
-- account_id is the zero id, since the workflows module posts. A call's
-- delivery keeps the body it sends and the answer it got, for the step
-- that waits on it. A webhook trigger's body waits in received until
-- the workflows module started its runs. The checks of the new columns
-- are validated by 00011, so this migration holds its lock only for the
-- swap; the release before writes none of them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE integrations.integrations DROP CONSTRAINT integrations_kind_check,
    ADD CONSTRAINT integrations_kind_check
        CHECK (kind IN ('incoming', 'outgoing', 'command', 'account', 'workflow', 'endpoint')) NOT VALID,
    DROP CONSTRAINT integrations_check,
    ADD CONSTRAINT integrations_check
        CHECK ((kind IN ('command', 'account', 'workflow', 'endpoint')) = (channel_id IS NULL)) NOT VALID,
    DROP CONSTRAINT integrations_check2,
    ADD CONSTRAINT integrations_check2
        CHECK ((kind <> 'incoming' OR token_hash IS NOT NULL) AND (kind IN ('incoming', 'workflow') OR token_hash IS NULL)) NOT VALID,
    DROP CONSTRAINT integrations_url,
    ADD CONSTRAINT integrations_url CHECK (kind IN ('incoming', 'workflow') OR url IS NOT NULL) NOT VALID,
    ADD COLUMN workflow_id uuid,
    ADD COLUMN generation integer;
ALTER TABLE integrations.integrations
    ADD CONSTRAINT integrations_workflow CHECK ((kind IN ('workflow', 'endpoint')) = (workflow_id IS NOT NULL AND generation IS NOT NULL)) NOT VALID;
GRANT UPDATE (generation) ON integrations.integrations TO aiyori_app;

ALTER TABLE integrations.deliveries ADD COLUMN body bytea, ADD COLUMN answer bytea;
ALTER TABLE integrations.deliveries
    ADD CONSTRAINT deliveries_body CHECK (octet_length(body) <= 262144) NOT VALID,
    ADD CONSTRAINT deliveries_answer_size CHECK (octet_length(answer) <= 65536) NOT VALID;
GRANT UPDATE (answer) ON integrations.deliveries TO aiyori_app;

-- A webhook trigger's body, from the POST until the workflows module
-- started its runs (it deletes the row), or the delivery log's retention
-- for one nobody took.
CREATE TABLE integrations.received (
    id          uuid PRIMARY KEY,
    workflow_id uuid NOT NULL,
    body        bytea NOT NULL CHECK (octet_length(body) <= 262144),
    created_at  timestamptz NOT NULL
);
CREATE INDEX received_age ON integrations.received (created_at);
GRANT SELECT, INSERT, DELETE ON integrations.received TO aiyori_app;
