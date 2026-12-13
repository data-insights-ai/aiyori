-- contract: v0.1.14 expansion; the checker matches the DROP CONSTRAINT
-- A person's own connection to a meeting tool that creates video calls
-- (/meet): Google Meet first. The admin sets the tool up as the others,
-- in meetings.apps. A connection holds the person's OAuth tokens, sealed
-- under AI_KEYS_KEK bound to the connection, the person and the tool; it
-- goes with the tool's app, and the module removes it (revoking it at the
-- tool) when the person disconnects, is disabled or is deleted. The user
-- id belongs to identity and is no foreign key across schemas.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE meetings.apps DROP CONSTRAINT apps_tool_check;
ALTER TABLE meetings.apps ADD CONSTRAINT apps_tool_check CHECK (tool IN ('zoom', 'google'));

CREATE TABLE meetings.connections (
    id           uuid PRIMARY KEY,
    user_id      uuid NOT NULL,
    tool         text NOT NULL REFERENCES meetings.apps (tool) ON DELETE CASCADE,
    sealed       bytea NOT NULL,
    expires_at   timestamptz,
    -- When the tokens were last issued: the worker renews old ones before
    -- the tool lets an unused refresh token lapse.
    refreshed_at timestamptz NOT NULL,
    created_at   timestamptz NOT NULL,
    UNIQUE (user_id, tool)
);
CREATE INDEX connections_tool ON meetings.connections (tool);
CREATE INDEX connections_refresh ON meetings.connections (refreshed_at);
GRANT SELECT, INSERT, DELETE, UPDATE (id, sealed, expires_at, refreshed_at, created_at) ON meetings.connections TO aiyori_app;
