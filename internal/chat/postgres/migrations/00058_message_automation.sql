-- A message a person's own workflow posted for them (ADR 0037,
-- "Identity"): its author is the person, and automation names the
-- workflow, {"workflowId", "name"}, so readers see "for Ann, by workflow
-- X" and no workflow starts from it (chat.Automation). The name is kept
-- as it was at posting: readers may not read the person's workflow. The
-- release before shows such a message as the person's own and never
-- writes the column. The check comes NOT VALID, so the lock is short;
-- 00059 validates it.
--
-- The work role posts assistants' answers alone (00052), never a
-- workflow's message: its trigger refuses the column too. Replacing the
-- function locks no table, only the function.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN automation jsonb;
ALTER TABLE chat.messages ADD CONSTRAINT messages_automation CHECK (automation IS NULL OR (jsonb_typeof(automation) = 'object'
    AND char_length(automation->>'name') BETWEEN 1 AND 80 AND (automation->>'workflowId') IS NOT NULL
    AND octet_length(automation::text) <= 512)) NOT VALID;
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
        AND NEW.read_grant IS NULL AND NEW.read_grant_documents IS NULL AND NEW.automation IS NULL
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
