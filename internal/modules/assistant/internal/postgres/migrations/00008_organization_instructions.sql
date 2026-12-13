-- The organization's instructions, which admins set once and every
-- assistant follows in every run, after Aiyori's rules and before its
-- own instructions. At most one row; without one there are none. The
-- api reads and writes them, the work role reads them for its runs.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE assistant.organization_instructions (
    id           boolean PRIMARY KEY DEFAULT true CHECK (id),
    instructions text NOT NULL CHECK (char_length(instructions) <= 20000),
    updated_by   uuid NOT NULL,
    updated_at   timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (instructions, updated_by, updated_at) ON assistant.organization_instructions TO aiyori_app;
GRANT SELECT ON assistant.organization_instructions TO aiyori_work;
