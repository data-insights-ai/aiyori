-- The work role, which runs the models, writes only assistants' answers
-- (docs/explanation/assistants.md#who-pays): a model a message fooled, or a compromised work process,
-- must not post as a person, into another channel, or change a person's
-- text. Its grants allow inserting any message and updating any
-- version's text, so these triggers narrow them to what its code does:
-- - it inserts an answer row only: the observer's queued reply to a
--   message of its channel (ObserveAnswer), or a long job's reply beside
--   an open, unheld answer of the same assistant for the same person there (or
--   for itself, an event rule's run)
--   (OpenTaskAnswer); never a system line, a quote, cards or a copy in
--   the channel;
-- - it updates only answer rows, never opens a closed answer again, and
--   adds no step to a held one, which everyone reads;
-- - it writes text only to an open answer (00019 refuses a held one).
-- SECURITY INVOKER, so current_user is the role that writes; the api's
-- writes and the SECURITY DEFINER thread triggers pass. The release
-- before writes the same rows, so it runs on this schema. Creating a trigger
-- locks the table; it waits at most a few seconds behind a running query
-- and otherwise fails without a change, so a deploy stops before the new
-- release starts.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- +goose StatementBegin
CREATE FUNCTION chat.work_inserts_answers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user <> 'aiyori_work' THEN
        RETURN NEW;
    END IF;
    IF NEW.answer_state IS NOT NULL AND NEW.deleted_at IS NULL AND NEW.answer_held_for IS NULL
        AND NOT NEW.also_in_channel AND NOT NEW.imported AND NOT NEW.request_ack
        AND NEW.system IS NULL AND NEW.cards IS NULL AND NEW.persona IS NULL AND NEW.priority IS NULL
        AND NEW.quote_of IS NULL AND NEW.origin_id IS NULL AND NEW.origin_author_id IS NULL AND NEW.edited_at IS NULL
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
REVOKE ALL ON FUNCTION chat.work_inserts_answers() FROM PUBLIC;

CREATE TRIGGER messages_work_inserts_answers
    BEFORE INSERT ON chat.messages
    FOR EACH ROW EXECUTE FUNCTION chat.work_inserts_answers();

-- +goose StatementBegin
CREATE FUNCTION chat.work_updates_answers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user = 'aiyori_work' AND (OLD.answer_state IS NULL
        OR OLD.answer_state IN ('done', 'failed') AND NEW.answer_state NOT IN ('done', 'failed')
        OR OLD.answer_held_for IS NOT NULL AND NEW.answer_steps IS DISTINCT FROM OLD.answer_steps) THEN
        RAISE EXCEPTION 'the work role changes only open assistants'' answers'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.work_updates_answers() FROM PUBLIC;

CREATE TRIGGER messages_work_updates_answers
    BEFORE UPDATE ON chat.messages
    FOR EACH ROW EXECUTE FUNCTION chat.work_updates_answers();

-- +goose StatementBegin
CREATE FUNCTION chat.work_writes_open_answers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user = 'aiyori_work' AND NOT EXISTS (
        SELECT 1 FROM chat.messages
        WHERE id = NEW.message_id AND answer_state IN ('queued', 'writing', 'waiting') AND deleted_at IS NULL
    ) THEN
        RAISE EXCEPTION 'the work role writes only the text of open assistants'' answers'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.work_writes_open_answers() FROM PUBLIC;

CREATE TRIGGER message_versions_work_open_answers
    BEFORE INSERT OR UPDATE ON chat.message_versions
    FOR EACH ROW EXECUTE FUNCTION chat.work_writes_open_answers();
