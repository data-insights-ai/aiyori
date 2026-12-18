-- An assistant's create_poll makes its open answer the poll, from the
-- work role, where assistants answer (polls.ShowPoll), as show_form puts
-- a form on it: the work role stores the poll, and of an anonymous one
-- only that it is one. The poll's secret comes with the first vote, in
-- the api; the work role reads none of an anonymous poll's tables
-- (00053).
--
-- A trigger keeps the work role to its assistants' open answers, as
-- chat.work_inserts_answers does for messages (00052): a poll put on a
-- person's form would show its answers to the channel, or, anonymous,
-- hide them. Grants and new triggers on tables the release before does
-- not write for the work role take no lock it waits on.

-- +goose Up
SET LOCAL lock_timeout = '5s';
-- +goose StatementBegin
CREATE FUNCTION chat.work_inserts_polls() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user <> 'aiyori_work' THEN
        RETURN NEW;
    END IF;
    IF EXISTS (SELECT 1 FROM chat.messages m
            WHERE m.id = NEW.message_id AND m.answer_state = 'writing'
                AND m.deleted_at IS NULL AND m.answer_held_for IS NULL)
        AND (TG_TABLE_NAME = 'polls' OR EXISTS (SELECT 1 FROM chat.polls p
            WHERE p.message_id = NEW.message_id AND p.ballot = 'anonymous'))
    THEN
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'the work role puts polls only on assistants'' open answers'
        USING ERRCODE = 'insufficient_privilege';
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.work_inserts_polls() FROM PUBLIC;
CREATE TRIGGER work_inserts_polls BEFORE INSERT ON chat.polls
    FOR EACH ROW EXECUTE FUNCTION chat.work_inserts_polls();
CREATE TRIGGER work_inserts_polls BEFORE INSERT ON chat.anonymous_polls
    FOR EACH ROW EXECUTE FUNCTION chat.work_inserts_polls();
GRANT INSERT ON chat.polls TO aiyori_work;
GRANT INSERT (message_id) ON chat.anonymous_polls TO aiyori_work;
