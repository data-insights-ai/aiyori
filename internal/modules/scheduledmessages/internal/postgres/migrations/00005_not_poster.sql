-- contract: v0.1.30 the failure check is replaced by a wider one that only adds not_poster; every row v0.1.29 writes passes it, and after a rollback v0.1.29 shows a not_poster failure as an unknown reason, which a new time to send clears
-- A scheduled message whose channel became an announcement channel that
-- does not name its author a poster fails as not_poster when it is sent
-- (scheduledmessages.FailureNotPoster).

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE scheduledmessages.messages DROP CONSTRAINT messages_failure_check,
    ADD CONSTRAINT messages_failure_check CHECK (failure IN ('access_lost', 'account_disabled', 'channel_archived', 'thread_unavailable', 'notify_all_refused', 'recipient_deactivated', 'files_unavailable', 'not_poster'));
