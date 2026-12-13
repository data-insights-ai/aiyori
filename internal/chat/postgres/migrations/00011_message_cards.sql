-- The structured blocks under a message's text that incoming webhooks and
-- imports give it (rich.Card: Mattermost's message attachments, Slack's
-- legacy attachments), and their text in the search index. The release
-- before shows such a message without them. The index function, which
-- this one replaces, read the newest text alone; a message of cards
-- alone has no text, so it is indexed when it is inserted too. A deleted
-- message keeps no cards and leaves the index (a hold keeps its cards
-- with its versions, in chat.held_messages), and a removed one leaves the
-- index before its row goes.

-- +goose Up
ALTER TABLE chat.messages ADD COLUMN cards jsonb
    CONSTRAINT messages_cards CHECK (cards IS NULL OR (jsonb_typeof(cards) = 'array'
        AND jsonb_array_length(cards) BETWEEN 1 AND 10 AND octet_length(cards::text) <= 262144));
-- Deleting a message clears its cards (MarkDeleted).
GRANT UPDATE (cards) ON chat.messages TO aiyori_app;
ALTER TABLE chat.held_messages ADD COLUMN cards jsonb
    CONSTRAINT held_messages_cards CHECK (cards IS NULL OR jsonb_typeof(cards) = 'array');

-- +goose StatementBegin
-- Indexes a message's current text (its newest version) with the text of
-- its cards, or leaves it out while it is an open answer or in an
-- encrypted channel.
CREATE OR REPLACE FUNCTION chat.index_message(uuid) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    INSERT INTO chat.message_search (message_id, document)
    SELECT m.id, to_tsvector('chat.search'::regconfig, concat_ws(' ', v.markdown, (
        SELECT string_agg(concat_ws(' ', card->>'pretext', card->>'authorName', card->>'title', card->>'text', card->>'footer', (
            SELECT string_agg(concat_ws(' ', field->>'title', field->>'value'), ' ')
            FROM jsonb_array_elements(CASE jsonb_typeof(card->'fields') WHEN 'array' THEN card->'fields' ELSE '[]'::jsonb END) field)), ' ')
        FROM jsonb_array_elements(coalesce(m.cards, '[]'::jsonb)) card)))
    FROM chat.messages m
    JOIN chat.channels c ON c.id = m.channel_id
    LEFT JOIN LATERAL (
        SELECT markdown FROM chat.message_versions
        WHERE message_id = m.id ORDER BY version DESC LIMIT 1
    ) v ON true
    WHERE m.id = $1 AND m.deleted_at IS NULL AND NOT c.encrypted
      AND (m.answer_state IS NULL OR m.answer_state NOT IN ('queued', 'writing'))
      AND (v.markdown IS NOT NULL OR m.cards IS NOT NULL)
    ON CONFLICT (message_id) DO UPDATE SET document = EXCLUDED.document;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.index_message_cards() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM chat.index_message(NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.index_message_cards() FROM PUBLIC;

CREATE TRIGGER messages_search_cards
    AFTER INSERT ON chat.messages
    FOR EACH ROW WHEN (NEW.cards IS NOT NULL)
    EXECUTE FUNCTION chat.index_message_cards();

-- +goose StatementBegin
-- A message leaves the index once deleted, a message of cards alone too,
-- which has no version whose removal would take it out; and before its
-- row goes (retention, an erased visitor), which the index's key would
-- otherwise refuse. An AFTER trigger ignores the row it returns.
CREATE FUNCTION chat.unindex_message() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM chat.message_search WHERE message_id = OLD.id;
    RETURN OLD;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.unindex_message() FROM PUBLIC;

CREATE TRIGGER messages_search_deleted
    AFTER UPDATE OF deleted_at ON chat.messages
    FOR EACH ROW WHEN (NEW.deleted_at IS NOT NULL AND OLD.deleted_at IS NULL)
    EXECUTE FUNCTION chat.unindex_message();
CREATE TRIGGER messages_search_removed
    BEFORE DELETE ON chat.messages
    FOR EACH ROW EXECUTE FUNCTION chat.unindex_message();
