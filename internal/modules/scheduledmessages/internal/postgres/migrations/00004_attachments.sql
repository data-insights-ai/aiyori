-- contract: v0.1.14 the failure check is replaced by a wider one, which every row v0.1.13 wrote passes. A rollback to v0.1.13 posts a pending message's text and drops its files, its purge ignores chat.attachments.kept_until so a kept upload goes a day after it was made, and it shows files_unavailable as an unknown failure
-- A scheduled message posts with the caller's uploads to its channel
-- (chat.attachments ids; chat keeps them from its purge until send_at,
-- files.Service.KeepUploads). A new time for a message that failed as
-- files_unavailable drops the files that are gone, so the api login may
-- update the column. A file deleted before the send fails it as
-- files_unavailable.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE scheduledmessages.messages ADD COLUMN attachment_ids uuid[] NOT NULL DEFAULT '{}'
    CHECK (cardinality(attachment_ids) <= 10);
ALTER TABLE scheduledmessages.messages DROP CONSTRAINT messages_failure_check,
    ADD CONSTRAINT messages_failure_check CHECK (failure IN ('access_lost', 'account_disabled', 'channel_archived', 'thread_unavailable', 'notify_all_refused', 'recipient_deactivated', 'files_unavailable'));
GRANT UPDATE (attachment_ids) ON scheduledmessages.messages TO aiyori_app;
