-- The display name and emoji icon an incoming webhook posts a message
-- under, where its owner allows it (chat.Persona). The release before
-- shows such a message under the webhook's own name.

-- +goose Up
ALTER TABLE chat.messages ADD COLUMN persona jsonb
    CONSTRAINT messages_persona CHECK (persona IS NULL OR (jsonb_typeof(persona) = 'object'
        AND char_length(persona->>'name') BETWEEN 1 AND 80 AND octet_length(persona::text) <= 512));
