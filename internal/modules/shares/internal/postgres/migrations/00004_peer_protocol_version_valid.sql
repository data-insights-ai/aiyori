-- 00003 added the check of the other side's protocol version NOT VALID,
-- so its lock was short; validating it reads the rows without stopping a
-- writer.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE shares.shares VALIDATE CONSTRAINT shares_peer_protocol_version_check;
