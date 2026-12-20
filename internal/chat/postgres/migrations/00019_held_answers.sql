-- contract: v0.1.18 the answer_waiting_for check is replaced by a wider one; nothing is removed, and after a rollback the release before shows an answer that waits for review as waiting
-- An assistant's answer whose run read the asking person's own data
-- (their calendar, Drive or mail) in a conversation others read is held
-- for that person (docs/explanation/assistants.md#who-pays): answer_held_for names them, its state is
-- waiting for review, and its text reaches the conversation only once
-- they post it. The api alone sets and clears the hold, and writes the
-- text they post; the work role, which runs the model, may write no text
-- for a held answer (the trigger), so neither a model nor a message in
-- the conversation telling it to can post what it read. SECURITY
-- INVOKER, so current_user is the role that writes. The release before
-- sets no hold.

-- +goose Up
SET LOCAL lock_timeout = '5s';
ALTER TABLE chat.messages ADD COLUMN answer_held_for uuid;
GRANT UPDATE (answer_held_for) ON chat.messages TO aiyori_app;
ALTER TABLE chat.messages DROP CONSTRAINT messages_answer_waiting_for_check;
ALTER TABLE chat.messages ADD CONSTRAINT messages_answer_waiting_for_check
    CHECK (answer_waiting_for IN ('confirmation', 'sandbox', 'review'));

-- +goose StatementBegin
CREATE FUNCTION chat.keep_held_answers() RETURNS trigger
LANGUAGE plpgsql SET search_path = pg_catalog AS $$
BEGIN
    IF current_user = 'aiyori_work' AND EXISTS (
        SELECT 1 FROM chat.messages WHERE id = NEW.message_id AND answer_held_for IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'the answer is held for the person who asked'
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.keep_held_answers() FROM PUBLIC;

CREATE TRIGGER message_versions_held
    BEFORE INSERT OR UPDATE ON chat.message_versions
    FOR EACH ROW EXECUTE FUNCTION chat.keep_held_answers();
