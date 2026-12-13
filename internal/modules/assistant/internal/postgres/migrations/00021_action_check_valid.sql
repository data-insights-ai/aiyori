-- 00019 added the check of a hook's action NOT VALID, so its lock was
-- short; validating it reads the rows without stopping a writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE assistant.hooks VALIDATE CONSTRAINT hooks_action_check;
