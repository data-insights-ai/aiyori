-- widens: attachments_state_check admits blocked, a file the malware scanner found something in; every row an earlier release wrote passes it, and after a rollback the release before refuses to download a blocked file as it refuses one still scanning, and never attaches one
--
-- The malware scan of uploads (files.Service.Scan, the scanning module).
-- scan is the scanner's word on a file: null when no scanner was set up
-- as it was stored (as before), pending while it waits for the scanner,
-- then clean, infected (state blocked), tooLarge (over the size the
-- scanner checks), encrypted (end-to-end encrypted, ciphertext to the
-- server) or unavailable (released unscanned after the scanner stayed
-- unreachable). scan_due_at is when the scan queue takes a pending file
-- next, and the lease of a scan under way; scan_attempts counts the
-- tries. threat is the scanner's name for what it found. The release
-- before reads and writes none of them: it stores files ready at once,
-- leaves a pending one scanning, and shows a blocked one as not ready.
-- The checks are validated by 00040, so this migration holds its locks
-- only for the swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.attachments DROP CONSTRAINT attachments_state_check;
ALTER TABLE chat.attachments ADD CONSTRAINT attachments_state_check
    CHECK (state IN ('scanning', 'ready', 'blocked')) NOT VALID;
ALTER TABLE chat.attachments
    ADD COLUMN scan text,
    ADD COLUMN scan_due_at timestamptz,
    ADD COLUMN scan_attempts integer NOT NULL DEFAULT 0,
    ADD COLUMN threat text;
ALTER TABLE chat.attachments ADD CONSTRAINT attachments_scan_check
    CHECK (scan IN ('pending', 'clean', 'infected', 'tooLarge', 'encrypted', 'unavailable')) NOT VALID;
ALTER TABLE chat.attachments ADD CONSTRAINT attachments_threat_check CHECK (char_length(threat) <= 200) NOT VALID;
GRANT UPDATE (scan, scan_due_at, scan_attempts, threat) ON chat.attachments TO aiyori_app;
