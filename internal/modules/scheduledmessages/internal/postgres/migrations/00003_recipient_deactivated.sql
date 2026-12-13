-- contract: v0.1.0 the failure check is replaced by a wider one; every row an earlier release wrote passes it, and a rollback reads recipient_deactivated as an unknown failure it shows as it is
-- A message due into a direct conversation whose other members are all
-- deactivated fails as recipient_deactivated: chat keeps such a
-- conversation read-only.

-- +goose Up
ALTER TABLE scheduledmessages.messages DROP CONSTRAINT messages_failure_check,
    ADD CONSTRAINT messages_failure_check CHECK (failure IN ('access_lost', 'account_disabled', 'channel_archived', 'thread_unavailable', 'notify_all_refused', 'recipient_deactivated'));
