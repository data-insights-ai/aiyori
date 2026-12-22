-- 00010 added the check of who may ask an agent NOT VALID, so its lock
-- was short; validating it reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE invocations.envelopes VALIDATE CONSTRAINT envelopes_askers_check;
