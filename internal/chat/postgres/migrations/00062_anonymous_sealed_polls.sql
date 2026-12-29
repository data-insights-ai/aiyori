-- Anonymous polls of end-to-end encrypted channels
-- (docs/explanation/documents-and-polls.md, "Anonymous ballots";
-- docs/reference/anonymous-ballots.md): a member takes one blind-signed
-- token, and the ballot comes with the token on a request without a
-- session. The tables are apart from chat.sealed_polls, so the release
-- before, which ignores them, shows such a poll as a message and takes no
-- ballot on it.
--
-- - chat.ballot_keys: a signing key made for a poll that is not posted
--   yet, at most one per person; the private half sealed under
--   SECRETS_KEK.
-- - chat.sealed_anonymous_polls: the poll's modes and its key. private_key
--   goes at closing, so nobody signs a token after; key_id is what its
--   seal is bound to. digest is the author's keyed digest of what is
--   sealed in the poll, which every token request names. erased counts the
--   token rows an erasure removed.
-- - chat.ballot_tokens: who took a token, with the request their device
--   signed. No time.
-- - chat.anonymous_ballots: the ballots by their one-time key. No voter,
--   no time, and nothing the two tables share but the poll.
--
-- Closing writes both lists anew in the order of their keys, in one
-- transaction, so neither the rows' place nor their last writer tells when
-- one came. The rows they replace stay on disk until a vacuum, so these
-- tables are vacuumed for a single dead row, not only past the default 50.
-- Until a poll closes someone who watches the database can see when a row
-- appears, and a dump or base backup made by then holds the rows in about
-- the order they came.
--
-- The work role, which answers for assistants, reads none of them.

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE TABLE chat.ballot_keys (
    user_id     uuid PRIMARY KEY,
    id          uuid NOT NULL,
    public_key  bytea NOT NULL,
    private_key bytea NOT NULL,
    created_at  timestamptz NOT NULL
) WITH (autovacuum_vacuum_threshold = 0, autovacuum_vacuum_scale_factor = 0);
GRANT SELECT, INSERT, UPDATE (private_key), DELETE ON chat.ballot_keys TO aiyori_app;

CREATE TABLE chat.sealed_anonymous_polls (
    message_id  uuid PRIMARY KEY REFERENCES chat.messages (id) ON DELETE CASCADE,
    votes       text NOT NULL CHECK (votes IN ('changeable', 'final')),
    closes_at   timestamptz NOT NULL,
    closed_at   timestamptz,
    key_id      uuid NOT NULL UNIQUE,
    public_key  bytea NOT NULL,
    private_key bytea,
    digest      bytea NOT NULL CHECK (octet_length(digest) = 32),
    erased      integer NOT NULL DEFAULT 0 CHECK (erased >= 0),
    CHECK ((closed_at IS NULL) = (private_key IS NOT NULL))
) WITH (autovacuum_vacuum_threshold = 0, autovacuum_vacuum_scale_factor = 0);
-- The poll round looks for those whose time came.
CREATE INDEX sealed_anonymous_polls_due ON chat.sealed_anonymous_polls (closes_at) WHERE closed_at IS NULL;
GRANT SELECT, INSERT, UPDATE (closed_at, private_key, erased), DELETE ON chat.sealed_anonymous_polls TO aiyori_app;

CREATE TABLE chat.ballot_tokens (
    message_id uuid NOT NULL REFERENCES chat.sealed_anonymous_polls (message_id) ON DELETE CASCADE,
    user_id    uuid NOT NULL,
    generation integer NOT NULL,
    epoch      bigint NOT NULL,
    digest     bytea NOT NULL CHECK (octet_length(digest) = 32),
    blinded    bytea NOT NULL CHECK (octet_length(blinded) = 384),
    signature  bytea NOT NULL CHECK (octet_length(signature) = 64),
    PRIMARY KEY (message_id, user_id)
) WITH (autovacuum_vacuum_threshold = 0, autovacuum_vacuum_scale_factor = 0);
-- A person's export and erasure read their rows.
CREATE INDEX ballot_tokens_user ON chat.ballot_tokens (user_id);
GRANT SELECT, INSERT, DELETE ON chat.ballot_tokens TO aiyori_app;

CREATE TABLE chat.anonymous_ballots (
    message_id uuid NOT NULL REFERENCES chat.sealed_anonymous_polls (message_id) ON DELETE CASCADE,
    key        bytea NOT NULL CHECK (octet_length(key) = 32),
    randomizer bytea NOT NULL CHECK (octet_length(randomizer) = 32),
    token      bytea NOT NULL CHECK (octet_length(token) = 384),
    revision   integer NOT NULL CHECK (revision > 0),
    nonce      bytea NOT NULL CHECK (octet_length(nonce) = 12),
    ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) = 272),
    signature  bytea NOT NULL CHECK (octet_length(signature) = 64),
    PRIMARY KEY (message_id, key)
) WITH (autovacuum_vacuum_threshold = 0, autovacuum_vacuum_scale_factor = 0);
GRANT SELECT, INSERT, DELETE, UPDATE (randomizer, token, revision, nonce, ciphertext, signature) ON chat.anonymous_ballots TO aiyori_app;
