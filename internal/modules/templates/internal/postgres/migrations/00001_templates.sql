-- The templates module (docs/adr/0039-assistant-templates.md): what a
-- person applied. parameter_values are the values it was applied with,
-- parts per part its kind, the id of what it created or used and the hash
-- of its content as written. owner_id is the person whose assistant it
-- is, NULL for the organization's; applied_by is NULL once the applier's
-- account was deleted. Ids are other modules' and identity's, no
-- foreign keys across schemas. Only the api reads and writes it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA templates;
GRANT USAGE ON SCHEMA templates TO aiyori_app;

CREATE TABLE templates.applied (
    id               uuid PRIMARY KEY,
    template_id      text NOT NULL CHECK (length(template_id) BETWEEN 1 AND 64),
    source           text NOT NULL CHECK (source IN ('shipped', 'written')),
    version          integer NOT NULL CHECK (version >= 1),
    parameter_values jsonb NOT NULL,
    applied_by       uuid,
    owner_id         uuid,
    applied_at       timestamptz NOT NULL,
    parts            jsonb NOT NULL
);
CREATE INDEX applied_owner ON templates.applied (owner_id, id);
CREATE INDEX applied_by ON templates.applied (applied_by, id);
GRANT SELECT, INSERT, UPDATE (applied_by), DELETE ON templates.applied TO aiyori_app;
