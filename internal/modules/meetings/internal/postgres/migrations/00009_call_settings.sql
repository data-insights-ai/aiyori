-- What the module keeps of a call provider whose calls' transcripts come
-- in (Google Meet): the Pub/Sub topic Google publishes the calls' events
-- to, the service account its push subscription signs with, and the
-- account that posts the transcripts. Google's OAuth client is the
-- connectors module's now (connectors.installation_apps); releases 0.1.34
-- and 0.1.35 moved Google's row of meetings.apps there at start, without
-- an admin's step, and left the row for the release before. Its topic,
-- push account and posting account are copied here, so the transcripts
-- kept coming in. The release before reads neither the table nor the
-- row's copy.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE meetings.call_settings (
    tool         text PRIMARY KEY CHECK (tool IN ('google')),
    pubsub_topic text CHECK (pubsub_topic ~ '^projects/[a-z][a-z0-9-]{4,28}[a-z0-9]/topics/[A-Za-z][A-Za-z0-9._~+%-]{2,254}$'),
    push_account text CHECK (char_length(push_account) BETWEEN 3 AND 254),
    -- The service account that posts the transcripts, made once.
    account_id   uuid,
    updated_by   uuid NOT NULL,
    updated_at   timestamptz NOT NULL,
    CONSTRAINT call_settings_push_check CHECK ((pubsub_topic IS NULL) = (push_account IS NULL))
);
GRANT SELECT, INSERT, DELETE ON meetings.call_settings TO aiyori_app;
GRANT UPDATE (pubsub_topic, push_account, account_id, updated_by, updated_at) ON meetings.call_settings TO aiyori_app;

INSERT INTO meetings.call_settings (tool, pubsub_topic, push_account, account_id, updated_by, updated_at)
SELECT tool, pubsub_topic, push_account, account_id, updated_by, updated_at FROM meetings.apps
WHERE tool = 'google' AND (pubsub_topic IS NOT NULL OR account_id IS NOT NULL);
