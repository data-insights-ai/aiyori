-- A kept answer holds the text of the message it posted for 24 hours
-- (internal/app/idempotency). Beside it the api records which message it
-- is about and who asked, so that deleting the message or erasing the
-- person deletes the kept answer at once instead of a day later.

-- +goose Up
CREATE TABLE idempotency.kept_messages (
    key        VARCHAR(512) PRIMARY KEY,
    message_id uuid NOT NULL,
    person     uuid,
    expires_at timestamptz NOT NULL
);
CREATE INDEX kept_messages_by_message ON idempotency.kept_messages (message_id);
CREATE INDEX kept_messages_by_person ON idempotency.kept_messages (person) WHERE person IS NOT NULL;
CREATE INDEX kept_messages_by_expiry ON idempotency.kept_messages (expires_at);

GRANT SELECT, INSERT, UPDATE, DELETE ON idempotency.kept_messages TO aiyori_app;
