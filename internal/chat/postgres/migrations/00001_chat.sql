-- The chat module: channels, their members and messages, and what hangs
-- on messages. A message's metadata and its text are stored apart
-- (docs/adr/0006-end-to-end-encryption.md): every reader of the text goes
-- through the service's body reader, which refuses encrypted channels.
-- People are identity's; user ids here are not foreign keys across
-- schemas. The work role reads, as an assistant, the conversation it
-- answers in, writes its answer (the reply's text and state), observes
-- channels (docs/explanation/assistants.md#who-pays), closes answers left open and purges the files of
-- deleted attachments. Retention removes the messages a policy no longer
-- keeps, thread by thread, with what hangs on them; a deleted account's
-- channels get admins as owners (docs/adr/0016-retention-and-personal-data.md).

-- +goose Up
CREATE SCHEMA chat;
GRANT USAGE ON SCHEMA chat TO aiyori_app, aiyori_work;

-- A channel's description, whether every new member of the workspace
-- joins it (a default channel, public only), and its kind becoming
-- private (public to private only; the service refuses the way back,
-- which would open the history). What assistants do in it (docs/explanation/assistants.md#who-pays):
-- answer no one ('off'), answer mentions ('mention'), or have one
-- assistant, the observer, read every new message ('observe'). Direct and
-- encrypted conversations stay at 'mention'. The observer is an account
-- of identity. The work role pauses observing at a cap or a refusal of
-- billing, which sets only the pause.
CREATE TABLE chat.channels (
    id                      uuid PRIMARY KEY,
    kind                    text NOT NULL CHECK (kind IN ('public', 'private', 'direct')),
    -- Direct conversations have no name; channels have a unique one.
    name                    text CHECK (name ~ '^[a-z0-9][a-z0-9_-]{0,79}$'),
    topic                   text NOT NULL DEFAULT '' CHECK (length(topic) <= 250),
    -- The sorted member ids of a direct conversation, so opening it again
    -- finds the same one.
    direct_key              text UNIQUE,
    encrypted               boolean NOT NULL DEFAULT false,
    created_by              uuid NOT NULL,
    created_at              timestamptz NOT NULL,
    archived_at             timestamptz,
    description             text NOT NULL DEFAULT '' CHECK (length(description) <= 1000),
    is_default              boolean NOT NULL DEFAULT false,
    assistant_mode          text NOT NULL DEFAULT 'mention' CHECK (assistant_mode IN ('off', 'mention', 'observe')),
    observer_id             uuid,
    -- When the observer reads again and why it paused (a cap of the hour,
    -- a spending limit, another refusal of billing); NULL when it never
    -- paused.
    observe_paused_until    timestamptz,
    observe_pause_reason    text CHECK (observe_pause_reason IN ('cap', 'spendingLimit', 'billing')),
    -- When a pause for billing was last lifted (a change that could pay,
    -- or an admin resuming): a refusal of billing from before it pauses no
    -- more.
    observe_pause_lifted_at timestamptz,
    CHECK ((kind = 'direct') = (name IS NULL)),
    CHECK ((kind = 'direct') = (direct_key IS NOT NULL)),
    CONSTRAINT channels_default_public CHECK (NOT is_default OR kind = 'public'),
    CONSTRAINT channels_observer CHECK ((assistant_mode = 'observe') = (observer_id IS NOT NULL)),
    CONSTRAINT channels_observe_shared CHECK (assistant_mode = 'mention' OR (kind <> 'direct' AND NOT encrypted))
);
CREATE UNIQUE INDEX channels_name ON chat.channels (name);
CREATE INDEX channels_default ON chat.channels (id) WHERE is_default;
-- The channels an account observes, found when it is disabled.
CREATE INDEX channels_observer_id ON chat.channels (observer_id) WHERE observer_id IS NOT NULL;
GRANT SELECT, INSERT, UPDATE (name, topic, archived_at, kind, description, is_default, assistant_mode, observer_id,
    observe_paused_until, observe_pause_reason, observe_pause_lifted_at) ON chat.channels TO aiyori_app;
GRANT SELECT, UPDATE (observe_paused_until, observe_pause_reason) ON chat.channels TO aiyori_work;

-- last_read_id is the newest channel message a member has read: messages
-- after it, from others, are unread. Only the API moves it, forward.
CREATE TABLE chat.members (
    channel_id   uuid NOT NULL REFERENCES chat.channels (id),
    user_id      uuid NOT NULL,
    role         text NOT NULL CHECK (role IN ('owner', 'member')),
    joined_at    timestamptz NOT NULL,
    last_read_id uuid,
    PRIMARY KEY (channel_id, user_id)
);
CREATE INDEX members_user ON chat.members (user_id);
GRANT SELECT, INSERT, DELETE, UPDATE (last_read_id, role) ON chat.members TO aiyori_app;
GRANT SELECT ON chat.members TO aiyori_work;

-- Metadata only. The id is a UUIDv7, so ordering by id is ordering by
-- time.
--
-- Threads: a reply names the message that started its thread. A thread
-- has one level; a reply shows in the channel too when its author chose
-- so.
--
-- An assistant's answer to a mention (AI-2) is a reply of the assistant
-- that exists before its text: the message that mentions it opens the
-- reply in its own transaction (queued), the job writes the text into it
-- as it streams (writing) and closes it (done or failed); it waits
-- (waiting) for the person it is for to confirm a tool call (AI-10) or
-- for a sandbox to run a skill's script, and while that run is queued its
-- place, 1 for the next. answer_problem says why it failed or was cut
-- off; the web app translates it. answer_for is the person whose mention
-- opened it (notify tells them when it closes, docs/explanation/notifications.md), answer_to the
-- message it answers, so a message asks each assistant once, and
-- answer_event_rule the event rule that opened it (V2-12). It shows the
-- work of its run (V2-10): the steps it went through, newest last (at
-- most 50), when it closed, and who stopped it, when the person it is for
-- or someone who manages the conversation canceled it or took it over.
-- Ordinary messages have none of these. Version 1 of an answer is
-- rewritten while it streams, so its history holds the answer once.
--
-- A message that quotes another (a quote-reply or a forward) names it
-- with its author and time, so readers see whose words the quote holds
-- and where its link leads, even when they cannot read the original; a
-- quote of an expired message keeps author and time but no longer its
-- link, so retention can delete the original. The quoted text itself is
-- in the message's own version.
--
-- agent_depth is how many A2A hops led to the message (V2-15,
-- chat.MaxAgentDepth), as the client that posted it declared, so every
-- run that answers it starts that deep in the chain of agents; zero for a
-- person's message.
--
-- A message relayed from the other side of a shared channel
-- (docs/explanation/shared-channels.md) is posted by the
-- account the other organization posts as and keeps its id there, its
-- author's id there, that author's name and when it last changed there.
-- The id finds the copy again for an edit, a deletion or a reply; the time
-- makes an older edit lose to a newer one; the author's id lets that side
-- say its author was removed, which clears the name (to '').
--
-- imported marks the messages an import from another chat system brought
-- in (V2-18), so readers see them as history from there.
CREATE TABLE chat.messages (
    id                 uuid PRIMARY KEY,
    channel_id         uuid NOT NULL REFERENCES chat.channels (id),
    author_id          uuid NOT NULL,
    created_at         timestamptz NOT NULL,
    edited_at          timestamptz,
    deleted_at         timestamptz,
    thread_root_id     uuid REFERENCES chat.messages (id),
    also_in_channel    boolean NOT NULL DEFAULT false,
    answer_state       text CHECK (answer_state IN ('queued', 'writing', 'waiting', 'done', 'failed')),
    answer_problem     text CHECK (length(answer_problem) BETWEEN 1 AND 40),
    answer_for         uuid,
    answer_to          uuid,
    quote_of           uuid REFERENCES chat.messages (id),
    quote_author_id    uuid,
    quote_created_at   timestamptz,
    answer_waiting_for text CHECK (answer_waiting_for IN ('confirmation', 'sandbox')),
    answer_place       integer CHECK (answer_place >= 1),
    answer_steps       jsonb CHECK (answer_steps IS NULL OR (jsonb_typeof(answer_steps) = 'array'
        AND jsonb_array_length(answer_steps) <= 50 AND octet_length(answer_steps::text) <= 32768)),
    answer_closed_at   timestamptz,
    answer_stopped_by  uuid,
    answer_event_rule  uuid,
    agent_depth        smallint NOT NULL DEFAULT 0 CHECK (agent_depth BETWEEN 0 AND 3),
    origin_id          uuid,
    origin_author_id   uuid,
    origin_author_name text CHECK (char_length(origin_author_name) <= 80),
    origin_changed_at  timestamptz,
    imported           boolean NOT NULL DEFAULT false,
    CONSTRAINT messages_also_in_channel CHECK (thread_root_id IS NOT NULL OR NOT also_in_channel),
    CONSTRAINT messages_quote
        CHECK ((quote_author_id IS NULL) = (quote_created_at IS NULL) AND (quote_of IS NULL OR quote_author_id IS NOT NULL)),
    CONSTRAINT messages_origin
        CHECK ((origin_id IS NULL) = (origin_author_name IS NULL) AND (origin_id IS NULL) = (origin_changed_at IS NULL))
);
CREATE INDEX messages_channel ON chat.messages (channel_id, id DESC);
CREATE INDEX messages_thread ON chat.messages (thread_root_id, id DESC) WHERE thread_root_id IS NOT NULL;
-- The sweep finds answers left open without reading every message; it
-- takes only queued and writing ones, so it leaves a waiting answer alone.
CREATE INDEX messages_open_answers ON chat.messages (created_at) WHERE answer_state IN ('queued', 'writing');
CREATE UNIQUE INDEX messages_answer_once ON chat.messages (answer_to, author_id) WHERE answer_to IS NOT NULL;
-- Searches by filters alone (from:, before:, after:) list the newest
-- first, the workspace statistics count messages per week, and a
-- person's export reads their messages by author; these keep them from
-- reading every message.
CREATE INDEX messages_author ON chat.messages (author_id, id DESC);
CREATE INDEX messages_created ON chat.messages (created_at);
-- Retention takes threads by their first message and finds the quotes of
-- a batch; a demo visitor's erasure finds the assistants' answers to the
-- visitor.
CREATE INDEX messages_roots_created ON chat.messages (created_at) WHERE thread_root_id IS NULL;
CREATE INDEX messages_quote_of ON chat.messages (quote_of) WHERE quote_of IS NOT NULL;
CREATE INDEX messages_answer_for ON chat.messages (answer_for) WHERE answer_for IS NOT NULL;
CREATE UNIQUE INDEX messages_origin_id ON chat.messages (channel_id, origin_id) WHERE origin_id IS NOT NULL;
CREATE INDEX messages_origin_author ON chat.messages (channel_id, origin_author_id) WHERE origin_author_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (edited_at, deleted_at, answer_state, answer_problem, quote_of, answer_waiting_for,
    answer_place, answer_closed_at, answer_steps, answer_stopped_by, origin_author_id, origin_author_name, origin_changed_at)
    ON chat.messages TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (answer_state, answer_problem, answer_waiting_for, answer_place, answer_closed_at, answer_steps)
    ON chat.messages TO aiyori_work;

-- The text, one row per version: the first is what was posted, later ones
-- are edits. Deleting a message deletes its versions.
CREATE TABLE chat.message_versions (
    message_id uuid NOT NULL REFERENCES chat.messages (id),
    version    integer NOT NULL CHECK (version >= 1),
    markdown   text NOT NULL CHECK (length(markdown) BETWEEN 1 AND 40000),
    created_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, version)
);
GRANT SELECT, INSERT, DELETE, UPDATE (markdown) ON chat.message_versions TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (markdown) ON chat.message_versions TO aiyori_work;

-- Files attached to messages (ATT-1). The bytes live in the blob store
-- (disk or S3, encrypted), under the key "attachments/<id>"; this table
-- holds what the API shows and who may read it. An upload belongs to its
-- uploader until a message of the same channel attaches it. A row with
-- deleted_at is gone for readers; the purge removes its blob, then the
-- row. The files of a channel are listed newest first; a person's export
-- lists the files they uploaded.
CREATE TABLE chat.attachments (
    id           uuid PRIMARY KEY,
    channel_id   uuid NOT NULL REFERENCES chat.channels (id),
    uploader_id  uuid NOT NULL,
    message_id   uuid REFERENCES chat.messages (id),
    name         text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 255),
    content_type text NOT NULL CHECK (char_length(content_type) BETWEEN 1 AND 255),
    size         bigint NOT NULL CHECK (size >= 0),
    -- scanning until a virus scanner releases the file; uploads go ready
    -- at once while there is none.
    state        text NOT NULL CHECK (state IN ('scanning', 'ready')),
    created_at   timestamptz NOT NULL,
    deleted_at   timestamptz
);
CREATE INDEX attachments_message ON chat.attachments (message_id) WHERE message_id IS NOT NULL;
CREATE INDEX attachments_unattached ON chat.attachments (created_at) WHERE message_id IS NULL AND deleted_at IS NULL;
CREATE INDEX attachments_deleted ON chat.attachments (deleted_at) WHERE deleted_at IS NOT NULL;
CREATE INDEX attachments_channel ON chat.attachments (channel_id, id DESC) WHERE message_id IS NOT NULL AND deleted_at IS NULL;
CREATE INDEX attachments_uploader ON chat.attachments (uploader_id) WHERE deleted_at IS NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (message_id, size, state, deleted_at) ON chat.attachments TO aiyori_app;
GRANT SELECT, DELETE, UPDATE (deleted_at) ON chat.attachments TO aiyori_work;

-- Who a message mentions: the server parses <@user-id>, <@channel> and
-- <@here> from its Markdown when it is posted or edited. A person mention
-- is a row per person who may read the channel; a mention of the whole
-- channel is one row per message, which the count reads for every member,
-- so a channel of thousands costs one row, not thousands. A mention after
-- a member's read position is a mention-unread. An edit replaces both.
CREATE TABLE chat.mentions (
    message_id uuid NOT NULL REFERENCES chat.messages (id),
    user_id    uuid NOT NULL,
    channel_id uuid NOT NULL REFERENCES chat.channels (id),
    PRIMARY KEY (message_id, user_id)
);
-- Counts a member's mentions in a channel after their read position.
CREATE INDEX mentions_user ON chat.mentions (user_id, channel_id, message_id);
GRANT SELECT, INSERT, DELETE ON chat.mentions TO aiyori_app;

CREATE TABLE chat.broadcasts (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id),
    channel_id uuid NOT NULL REFERENCES chat.channels (id),
    -- channel: every member; here: every member online, which is every
    -- member until presence is known (chat.Presence).
    kind       text NOT NULL CHECK (kind IN ('channel', 'here'))
);
CREATE INDEX broadcasts_channel ON chat.broadcasts (channel_id, message_id);
GRANT SELECT, INSERT, DELETE ON chat.broadcasts TO aiyori_app;

-- Emoji reactions on messages and replies: one row per person, message
-- and emoji. A reaction is no message: it moves no read position and
-- counts as nothing unread. Deleting a message deletes its reactions.
CREATE TABLE chat.reactions (
    message_id uuid NOT NULL REFERENCES chat.messages (id),
    emoji      text NOT NULL CHECK (octet_length(emoji) BETWEEN 1 AND 64),
    user_id    uuid NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, emoji, user_id)
);
GRANT SELECT, INSERT, DELETE ON chat.reactions TO aiyori_app;
GRANT SELECT, INSERT ON chat.reactions TO aiyori_work;

-- Unread per thread: a row says that a person follows a thread (they
-- wrote its first message, replied in it or were mentioned in it) and how
-- far they have read it. Replies from others after last_read_id are
-- unread; NULL means none is read yet. Only the API moves it, forward.
CREATE TABLE chat.thread_reads (
    root_id      uuid NOT NULL REFERENCES chat.messages (id),
    user_id      uuid NOT NULL,
    last_read_id uuid,
    PRIMARY KEY (root_id, user_id)
);
CREATE INDEX thread_reads_user ON chat.thread_reads (user_id);
GRANT SELECT, INSERT, DELETE, UPDATE (last_read_id) ON chat.thread_reads TO aiyori_app;

-- A person's custom status, shown to everyone signed in.
CREATE TABLE chat.statuses (
    user_id    uuid PRIMARY KEY,
    emoji      text NOT NULL CHECK (length(emoji) <= 32),
    text       text NOT NULL CHECK (char_length(text) <= 100),
    -- When the status ends by itself; readers leave it out after that.
    expires_at timestamptz,
    updated_at timestamptz NOT NULL,
    CHECK (emoji <> '' OR text <> '')
);
GRANT SELECT, INSERT, DELETE, UPDATE (emoji, text, expires_at, updated_at) ON chat.statuses TO aiyori_app;

-- A message is pinned once, to its own channel.
CREATE TABLE chat.pins (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id),
    channel_id uuid NOT NULL REFERENCES chat.channels (id),
    pinned_by  uuid NOT NULL,
    pinned_at  timestamptz NOT NULL
);
CREATE INDEX pins_channel ON chat.pins (channel_id, pinned_at DESC);
GRANT SELECT, INSERT, DELETE ON chat.pins TO aiyori_app;

-- A person's saved messages, shown only to whoever saved them. The id is
-- a UUIDv7, so the newest save comes first by id and is the cursor.
CREATE TABLE chat.saved_messages (
    id         uuid PRIMARY KEY,
    user_id    uuid NOT NULL,
    message_id uuid NOT NULL REFERENCES chat.messages (id),
    saved_at   timestamptz NOT NULL,
    UNIQUE (user_id, message_id)
);
CREATE INDEX saved_messages_user ON chat.saved_messages (user_id, id DESC);
GRANT SELECT, INSERT, DELETE ON chat.saved_messages TO aiyori_app;
GRANT SELECT ON chat.saved_messages TO aiyori_work;

-- A person's sidebar: its sections in order, each collapsed or open,
-- sorted, and the conversations placed in favorites and in the person's
-- own sections, as one document the service checks and replaces whole.
-- A person without a row has the default sidebar.
CREATE TABLE chat.sidebars (
    user_id    uuid PRIMARY KEY,
    sections   jsonb NOT NULL CHECK (jsonb_typeof(sections) = 'array' AND octet_length(sections::text) <= 65536),
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE, UPDATE (sections, updated_at) ON chat.sidebars TO aiyori_app;

-- The relayed messages retention deleted here, by their id on the other
-- side, so a later edit from there does not post them again; kept while
-- the channel is shared, as an edit may come at any time, and deleted
-- when the share ends. Ids only.
CREATE TABLE chat.expired_origins (
    channel_id uuid NOT NULL,
    origin_id  uuid NOT NULL,
    PRIMARY KEY (channel_id, origin_id)
);
GRANT SELECT, INSERT, DELETE ON chat.expired_origins TO aiyori_app;

-- Messages with buttons and forms (V2-11): a message's UI in A2UI's
-- component model, checked against Aiyori's catalog before it is
-- stored, who may answer, and one answer per person. The answers'
-- values are personal data: they go with the message (deleted or
-- expired), with the person's account, and into their export
-- (docs/adr/0016-retention-and-personal-data.md). The work role reads
-- both, as an assistant reads its thread, and shows an interaction on
-- its own open answer; only the api stores answers.
CREATE TABLE chat.interactions (
    message_id  uuid PRIMARY KEY REFERENCES chat.messages (id),
    ui          jsonb NOT NULL,
    -- Who may answer; empty: every member who may post in the channel.
    people      uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(people) <= 50),
    -- Each person answers once; else the first answer closes it.
    per_person  boolean NOT NULL DEFAULT false,
    closed_at   timestamptz,
    updated_at  timestamptz NOT NULL,
    -- On an assistant's answer: how the run that showed it was asked and
    -- for whom, so an answer wakes the assistant again.
    wake_asked  text CHECK (wake_asked IN ('mention', 'direct')),
    wake_for    uuid,
    CHECK ((wake_asked IS NULL) = (wake_for IS NULL))
);
GRANT SELECT, INSERT, DELETE, UPDATE (ui, closed_at, updated_at, people, wake_asked, wake_for) ON chat.interactions TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (ui, closed_at, updated_at, people, wake_asked, wake_for) ON chat.interactions TO aiyori_work;

CREATE TABLE chat.interaction_answers (
    message_id  uuid NOT NULL REFERENCES chat.interactions (message_id),
    user_id     uuid NOT NULL,
    action      text NOT NULL CHECK (char_length(action) BETWEEN 1 AND 64),
    "values"    jsonb NOT NULL DEFAULT '{}',
    answered_at timestamptz NOT NULL,
    PRIMARY KEY (message_id, user_id)
);
-- A person's export and the erasure of their account find their answers.
CREATE INDEX interaction_answers_user ON chat.interaction_answers (user_id);
GRANT SELECT, INSERT, DELETE ON chat.interaction_answers TO aiyori_app;
GRANT SELECT ON chat.interaction_answers TO aiyori_work;

-- Full-text search over messages (CHAT-4). The index is a table of its
-- own, one row per message with the lexemes of its current text. Triggers
-- keep it: on chat.message_versions for each new or rewritten text, and
-- on chat.messages when an assistant's answer closes. An open answer
-- (queued or writing) rewrites its text with every streamed part, so it
-- is indexed once, when it closes. They skip end-to-end encrypted
-- channels, which have no searchable text on the server. The functions
-- run as their owner, aiyori_migrate (SECURITY DEFINER), so the app login
-- only reads the index and cannot write it.
--
-- Language: messages are English, German or Spanish, often mixed in one
-- channel, and nothing records which. A stemmer of the wrong language
-- mangles words and drops the other languages' stop words ("die", "a"),
-- so the configuration "chat.search" is "simple" (lower case, no stop
-- words, no stemming) with unaccent in front: "Überprüfung" finds
-- "uberprufung", "acción" finds "accion", "Straße" finds "strasse". The
-- query matches every word of two or more letters as a prefix, which
-- stands in for stemming: "deploy" finds "deployed" and "deployment"; a
-- single letter matches whole words only.
--
-- unaccent is in chat's schema: only chat uses it, through the
-- configuration below. A trusted extension's functions belong to the
-- bootstrap superuser, so the migrate login cannot revoke PUBLIC's
-- EXECUTE on chat.unaccent(); they only fold accents of the text they are
-- given and read no table.
CREATE EXTENSION unaccent WITH SCHEMA chat;

CREATE TEXT SEARCH CONFIGURATION chat.search (COPY = pg_catalog.simple);
ALTER TEXT SEARCH CONFIGURATION chat.search
    ALTER MAPPING FOR word, hword, hword_part WITH chat.unaccent, pg_catalog.simple;

CREATE TABLE chat.message_search (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id),
    document   tsvector NOT NULL
);
CREATE INDEX message_search_document ON chat.message_search USING gin (document);
GRANT SELECT ON chat.message_search TO aiyori_app;

-- +goose StatementBegin
-- Indexes a message's current text (its newest version), or leaves it
-- out while it is an open answer or in an encrypted channel.
CREATE FUNCTION chat.index_message(uuid) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    INSERT INTO chat.message_search (message_id, document)
    SELECT v.message_id, to_tsvector('chat.search'::regconfig, v.markdown)
    FROM chat.message_versions v
    JOIN chat.messages m ON m.id = v.message_id
    JOIN chat.channels c ON c.id = m.channel_id
    WHERE v.message_id = $1 AND NOT c.encrypted
      AND (m.answer_state IS NULL OR m.answer_state NOT IN ('queued', 'writing'))
    ORDER BY v.version DESC
    LIMIT 1
    ON CONFLICT (message_id) DO UPDATE SET document = EXCLUDED.document;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.index_message_version() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM chat.message_search WHERE message_id = OLD.message_id;
    ELSE
        PERFORM chat.index_message(NEW.message_id);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.index_closed_answer() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM chat.index_message(NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.index_message(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.index_message_version() FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.index_closed_answer() FROM PUBLIC;

CREATE TRIGGER message_versions_search
    AFTER INSERT OR UPDATE OF markdown OR DELETE ON chat.message_versions
    FOR EACH ROW EXECUTE FUNCTION chat.index_message_version();
CREATE TRIGGER messages_search_answer_closed
    AFTER UPDATE OF answer_state ON chat.messages
    FOR EACH ROW WHEN (NEW.answer_state IN ('done', 'failed') AND OLD.answer_state IS DISTINCT FROM NEW.answer_state)
    EXECUTE FUNCTION chat.index_closed_answer();

-- The vectors of the workspace search (V2-8, docs/explanation/assistants.md,
-- "Asking the workspace"). A message's vector is a table of its own, one
-- row per message, made by the work role from the message's current text
-- with the organization's embedding model. The type is pgvector's, in the
-- schema pgvector that init.sql creates as superuser.
--
-- What needs a vector is queued (embedding_queue): every text that is
-- new or rewritten, and an assistant's answer once it closes. The work
-- role takes the queue, reads the texts through chat's body reader and
-- stores each vector through chat.save_embedding, which takes the row
-- off the queue only when it was not queued again meanwhile. The
-- triggers delete a message's vector in the transaction that edits or
-- deletes its text, and retention and the deletion of a message remove
-- both with it. End-to-end encrypted channels are never queued, and
-- save_embedding refuses them. A vector carries the version of the text
-- it was made from; a search uses only one of the current version and the
-- current model. Nothing is embedded before an admin sets a model, which
-- queues every message (reset_embeddings).
--
-- The functions run as their owner, aiyori_migrate (SECURITY DEFINER),
-- so neither login writes the tables directly: the api reads the vectors
-- and resets them when the model changes, the work role reads the queue
-- and saves vectors.
CREATE TABLE chat.message_embeddings (
    message_id  uuid PRIMARY KEY REFERENCES chat.messages (id) ON DELETE CASCADE,
    version     integer NOT NULL,
    -- "provider/model": a search uses only the organization's current one.
    model       text NOT NULL CHECK (length(model) BETWEEN 3 AND 261),
    embedding   pgvector.vector NOT NULL,
    embedded_at timestamptz NOT NULL
);
CREATE TABLE chat.embedding_queue (
    message_id uuid PRIMARY KEY REFERENCES chat.messages (id) ON DELETE CASCADE,
    queued_at  timestamptz NOT NULL
);
CREATE INDEX embedding_queue_queued ON chat.embedding_queue (queued_at, message_id);
GRANT SELECT ON chat.message_embeddings TO aiyori_app;
GRANT SELECT, DELETE ON chat.embedding_queue TO aiyori_work;

-- +goose StatementBegin
-- Queues a message whose text changed, or leaves it out while it is an
-- open answer or in an encrypted channel; its vector goes either way.
CREATE FUNCTION chat.queue_embedding(uuid) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    DELETE FROM chat.message_embeddings WHERE message_id = $1;
    INSERT INTO chat.embedding_queue (message_id, queued_at)
    SELECT m.id, clock_timestamp()
    FROM chat.messages m
    JOIN chat.channels c ON c.id = m.channel_id
    WHERE m.id = $1 AND m.deleted_at IS NULL AND NOT c.encrypted
      AND (m.answer_state IS NULL OR m.answer_state NOT IN ('queued', 'writing'))
    ON CONFLICT (message_id) DO UPDATE SET queued_at = EXCLUDED.queued_at;
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.queue_message_version() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    IF TG_OP = 'DELETE' THEN
        DELETE FROM chat.message_embeddings WHERE message_id = OLD.message_id;
        DELETE FROM chat.embedding_queue WHERE message_id = OLD.message_id;
    ELSE
        PERFORM chat.queue_embedding(NEW.message_id);
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.queue_closed_answer() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    PERFORM chat.queue_embedding(NEW.id);
    RETURN NULL;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE FUNCTION chat.drop_deleted_embedding() RETURNS trigger
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
BEGIN
    DELETE FROM chat.message_embeddings WHERE message_id = NEW.id;
    DELETE FROM chat.embedding_queue WHERE message_id = NEW.id;
    RETURN NULL;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
-- Stores a message's vector when its model is the organization's current
-- one (current_model, which the work role reads from the assistants
-- module just before), the version it was made from is still its current
-- text, the message is not deleted and its channel is not encrypted, and
-- takes it off the queue unless it was queued again after queued_at, when
-- the worker read it. A vector of a model that changed meanwhile leaves
-- the message queued for the new one. True when the vector was stored.
CREATE FUNCTION chat.save_embedding(message uuid, text_version integer, model text, current_model text,
    embedding text, queued_at timestamptz, at timestamptz) RETURNS boolean
LANGUAGE plpgsql SECURITY DEFINER SET search_path = pg_catalog AS $$
DECLARE
    stored boolean;
BEGIN
    IF save_embedding.model IS DISTINCT FROM save_embedding.current_model THEN
        RETURN false;
    END IF;
    INSERT INTO chat.message_embeddings (message_id, version, model, embedding, embedded_at)
    SELECT m.id, save_embedding.text_version, save_embedding.model, save_embedding.embedding::pgvector.vector, save_embedding.at
    FROM chat.messages m
    JOIN chat.channels c ON c.id = m.channel_id
    WHERE m.id = save_embedding.message AND m.deleted_at IS NULL AND NOT c.encrypted
      AND save_embedding.text_version = (SELECT max(v.version) FROM chat.message_versions v WHERE v.message_id = m.id)
    ON CONFLICT (message_id) DO UPDATE
        SET version = EXCLUDED.version, model = EXCLUDED.model, embedding = EXCLUDED.embedding, embedded_at = EXCLUDED.embedded_at;
    stored := FOUND;
    DELETE FROM chat.embedding_queue q WHERE q.message_id = save_embedding.message AND q.queued_at <= save_embedding.queued_at;
    RETURN stored;
END
$$;
-- +goose StatementEnd
-- +goose StatementBegin
-- When the organization's model changes or the search is turned off,
-- every vector goes and every message that could have one is queued, so
-- the next model embeds them all and no vector of an earlier one stays.
CREATE FUNCTION chat.reset_embeddings(at timestamptz) RETURNS void
LANGUAGE sql SECURITY DEFINER SET search_path = pg_catalog AS $$
    DELETE FROM chat.message_embeddings;
    INSERT INTO chat.embedding_queue (message_id, queued_at)
    SELECT m.id, $1
    FROM chat.messages m
    JOIN chat.channels c ON c.id = m.channel_id
    WHERE m.deleted_at IS NULL AND NOT c.encrypted
      AND (m.answer_state IS NULL OR m.answer_state NOT IN ('queued', 'writing'))
    ON CONFLICT (message_id) DO UPDATE SET queued_at = EXCLUDED.queued_at;
$$;
-- +goose StatementEnd
REVOKE ALL ON FUNCTION chat.queue_embedding(uuid) FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.queue_message_version() FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.queue_closed_answer() FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.drop_deleted_embedding() FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.save_embedding(uuid, integer, text, text, text, timestamptz, timestamptz) FROM PUBLIC;
REVOKE ALL ON FUNCTION chat.reset_embeddings(timestamptz) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION chat.save_embedding(uuid, integer, text, text, text, timestamptz, timestamptz) TO aiyori_work;
GRANT EXECUTE ON FUNCTION chat.reset_embeddings(timestamptz) TO aiyori_app;

CREATE TRIGGER message_versions_embedding
    AFTER INSERT OR UPDATE OF markdown OR DELETE ON chat.message_versions
    FOR EACH ROW EXECUTE FUNCTION chat.queue_message_version();
CREATE TRIGGER messages_embedding_answer_closed
    AFTER UPDATE OF answer_state ON chat.messages
    FOR EACH ROW WHEN (NEW.answer_state IN ('done', 'failed') AND OLD.answer_state IS DISTINCT FROM NEW.answer_state)
    EXECUTE FUNCTION chat.queue_closed_answer();
CREATE TRIGGER messages_embedding_deleted
    AFTER UPDATE OF deleted_at ON chat.messages
    FOR EACH ROW WHEN (NEW.deleted_at IS NOT NULL)
    EXECUTE FUNCTION chat.drop_deleted_embedding();
