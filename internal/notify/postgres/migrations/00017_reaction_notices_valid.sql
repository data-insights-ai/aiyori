-- The check of the reaction choice, added NOT VALID in 00016, holds for
-- every row: each has the default or a value written through it.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE notify.settings VALIDATE CONSTRAINT settings_reactions_check;
