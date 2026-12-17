-- Validates the check 00003 added NOT VALID; every row before is NULL.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE memory.entries VALIDATE CONSTRAINT entries_by_kind;
