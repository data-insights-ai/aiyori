-- The kind check 00018 widened holds for every notice.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE identity.account_notices VALIDATE CONSTRAINT account_notices_kind_check;
