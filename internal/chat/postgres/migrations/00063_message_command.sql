-- The command a person typed that a workflow's message or an assistant's
-- answer comes from (chat.Command), {"userId", "text",
-- "workflow"}: readers see what was typed, by whom, and the workflow's
-- name as it was then. Like the message's text it goes when the message
-- is deleted; a hold keeps it (chat.held_messages). The release before
-- shows the message without it and never writes the column: a message it
-- deletes keeps the words in the row, which no answer shows, and a hold
-- keeps that message without them. The checks come NOT VALID, so the
-- locks are short; 00064 validates them.
--
-- The work role posts assistants' answers alone, never one a workflow
-- asked for: its trigger refuses the column too. Replacing the function
-- locks no table, only the function.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN command jsonb;
ALTER TABLE chat.messages ADD CONSTRAINT messages_command CHECK (command IS NULL OR (jsonb_typeof(command) = 'object'
    AND (command->>'userId') IS NOT NULL AND char_length(command->>'text') BETWEEN 2 AND 5000
    AND char_length(command->>'workflow') BETWEEN 1 AND 80)) NOT VALID;
GRANT UPDATE (command) ON chat.messages TO aiyori_app;
ALTER TABLE chat.held_messages ADD COLUMN command jsonb;
ALTER TABLE chat.held_messages ADD CONSTRAINT held_messages_command CHECK (command IS NULL OR jsonb_typeof(command) = 'object') NOT VALID;
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION chat.work_inserts_answers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user <> 'aiyori_work' THEN
        RETURN NEW;
    END IF;
    IF NEW.answer_state IS NOT NULL AND NEW.deleted_at IS NULL AND NEW.answer_held_for IS NULL
        AND NOT NEW.also_in_channel AND NOT NEW.imported AND NOT NEW.request_ack
        AND NEW.system IS NULL AND NEW.cards IS NULL AND NEW.persona IS NULL AND NEW.priority IS NULL
        AND NEW.quote_of IS NULL AND NEW.origin_id IS NULL AND NEW.origin_author_id IS NULL AND NEW.edited_at IS NULL
        AND NEW.read_grant IS NULL AND NEW.read_grant_documents IS NULL AND NEW.automation IS NULL AND NEW.command IS NULL
        AND (
            (NEW.answer_state = 'queued' AND NEW.answer_to IS NOT NULL
                AND EXISTS (SELECT 1 FROM chat.channels c
                    WHERE c.id = NEW.channel_id AND c.assistant_mode = 'observe' AND c.observer_id = NEW.author_id)
                AND EXISTS (SELECT 1 FROM chat.messages m WHERE m.id = NEW.answer_to AND m.channel_id = NEW.channel_id))
            OR
            (NEW.answer_state = 'writing'
                AND EXISTS (SELECT 1 FROM chat.messages m
                    WHERE m.channel_id = NEW.channel_id AND m.author_id = NEW.author_id
                        -- an event rule's run answers nobody and names its assistant
                        AND (m.answer_for IS NOT DISTINCT FROM NEW.answer_for OR NEW.answer_for = NEW.author_id)
                        AND m.answer_state IN ('queued', 'writing', 'waiting') AND m.deleted_at IS NULL
                        AND m.answer_held_for IS NULL))
        )
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'the work role inserts only assistants'' answers'
        USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd
