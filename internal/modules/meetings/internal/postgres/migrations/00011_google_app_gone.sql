-- contract: v0.2.0 Google's OAuth client is the connectors module's (connectors.installation_apps) and its push settings are meetings.call_settings, so Google's row in meetings.apps goes with the push columns only it used, and the tool check admits Zoom alone; v0.2.0 reads none of them. v0.1.35 reads every column of meetings.apps: on this schema its replicas fail to list, set up or use the Zoom app (Zoom's sign-ins, events and imports) until they stop, so the api and work stop before the deploy (deploy/OPERATIONS.md); its start-up move of Google's client finds no row and does nothing. A rollback to v0.1.35 restores the backup taken before the deploy
-- The columns' grants go with them; meetings.apps keeps a meeting tool
-- whose transcripts come in with the workspace's app (Zoom).

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM meetings.apps WHERE tool = 'google';
ALTER TABLE meetings.apps
    DROP CONSTRAINT apps_push_check,
    DROP COLUMN pubsub_topic,
    DROP COLUMN push_account,
    DROP COLUMN account_id,
    DROP CONSTRAINT apps_tool_check,
    ADD CONSTRAINT apps_tool_check CHECK (tool IN ('zoom')) NOT VALID;
