-- The kill switches of the feature modules and their parts
-- (internal/app/switches): a row is a switch an admin set, one without a
-- row is on. Who set it is in the audit log, not here. The api lists and
-- sets them; the work role reads which are off.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA switches;
GRANT USAGE ON SCHEMA switches TO aiyori_app, aiyori_work;
CREATE TABLE switches.switches (
    name       text PRIMARY KEY,
    is_on      boolean NOT NULL,
    changed_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE ON switches.switches TO aiyori_app;
GRANT SELECT ON switches.switches TO aiyori_work;
