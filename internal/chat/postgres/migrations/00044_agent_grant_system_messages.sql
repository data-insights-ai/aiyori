-- widens: messages_system admits agentGrant, the line a channel shows when its owners set or reset what an agent that is no member reads there (docs/explanation/agents.md, "In a channel"); every row an earlier release wrote passes it, and after a rollback the release before shows such a row as a message without text
--
-- An agentGrant record names the agent (userId) and the grant it reads
-- now (to), empty when it went back to the default. The check is
-- validated by 00045, so this migration holds its lock only for the swap.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages DROP CONSTRAINT messages_system;
ALTER TABLE chat.messages ADD CONSTRAINT messages_system
    CHECK (system IS NULL OR (jsonb_typeof(system) = 'object' AND system ? 'kind'
        AND system->>'kind' IN ('joined', 'left', 'added', 'removed', 'renamed', 'topic', 'description', 'archived', 'unarchived', 'agentGrant')
        AND octet_length(system::text) <= 4096 AND thread_root_id IS NULL)) NOT VALID;
