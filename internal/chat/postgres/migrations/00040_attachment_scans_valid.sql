-- The checks 00039 added hold for every row.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.attachments VALIDATE CONSTRAINT attachments_state_check;
ALTER TABLE chat.attachments VALIDATE CONSTRAINT attachments_scan_check;
ALTER TABLE chat.attachments VALIDATE CONSTRAINT attachments_threat_check;
