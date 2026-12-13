-- A member closes a direct or group conversation in their sidebar
-- (hideConversation, Mattermost's "Close conversation", Slack's "Hide"):
-- hidden_at is when. The conversation shows again once a message is
-- posted after it, so posting writes nothing here; opening it again
-- clears it.

-- +goose Up
ALTER TABLE chat.members ADD COLUMN hidden_at timestamptz;
GRANT UPDATE (hidden_at) ON chat.members TO aiyori_app;
