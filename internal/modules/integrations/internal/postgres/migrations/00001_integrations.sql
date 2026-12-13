-- The integrations module (INT-1, INT-2): incoming and outgoing webhooks
-- of a channel, slash commands that call an outside URL, their delivery
-- log, and the hosts and ports an admin lets their integrations reach
-- on private networks (docs/adr/0013-egress.md). Channel, message and
-- account ids belong to chat and identity; they are not foreign keys
-- across schemas.

-- +goose Up
CREATE SCHEMA integrations;
GRANT USAGE ON SCHEMA integrations TO aiyori_app;

CREATE TABLE integrations.integrations (
    id            uuid PRIMARY KEY,
    kind          text NOT NULL CHECK (kind IN ('incoming', 'outgoing', 'command')),
    -- A webhook's name, or a command's name without the slash.
    name          text NOT NULL CHECK (char_length(name) BETWEEN 1 AND 80),
    -- The channel of a webhook; commands work in every channel.
    channel_id    uuid,
    -- The service account that posts for the integration.
    account_id    uuid NOT NULL,
    url           text CHECK (char_length(url) <= 2048),
    trigger_words text[] NOT NULL DEFAULT '{}',
    description   text NOT NULL DEFAULT '' CHECK (char_length(description) <= 200),
    argument_hint text NOT NULL DEFAULT '' CHECK (char_length(argument_hint) <= 100),
    visibility    text CHECK (visibility IN ('public', 'private')),
    -- An incoming webhook's token, as SHA-256; the token is shown once.
    token_hash    bytea CHECK (octet_length(token_hash) = 32),
    -- The signing secret is derived from INTEGRATION_KEY and this salt; it
    -- is never stored. Outgoing webhooks and commands sign their requests
    -- with it, an incoming webhook the answers to its messages' buttons
    -- and forms (V2-11), which go to its action URL.
    secret_salt   bytea NOT NULL CHECK (octet_length(secret_salt) = 16),
    -- An admin created it or set its URL: only then may it reach a listed
    -- internal host and mention a whole channel.
    privileged    boolean NOT NULL DEFAULT false,
    created_by    uuid NOT NULL,
    created_at    timestamptz NOT NULL,
    CHECK ((kind = 'command') = (channel_id IS NULL)),
    CHECK ((kind = 'command') = (visibility IS NOT NULL)),
    CHECK ((kind = 'incoming') = (token_hash IS NOT NULL)),
    -- An incoming webhook may name an action URL; the others need one.
    CONSTRAINT integrations_url CHECK (kind = 'incoming' OR url IS NOT NULL)
);
CREATE UNIQUE INDEX integrations_command_name ON integrations.integrations (name) WHERE kind = 'command';
CREATE INDEX integrations_channel ON integrations.integrations (channel_id, id) WHERE channel_id IS NOT NULL;
CREATE INDEX integrations_account ON integrations.integrations (account_id);
GRANT SELECT, INSERT, DELETE, UPDATE (url, trigger_words, description, argument_hint, visibility, privileged, token_hash, secret_salt)
    ON integrations.integrations TO aiyori_app;

-- One row per message an outgoing webhook sends, per call of a command
-- and per answer to an incoming webhook's message (once per message and
-- person; the worker reads the answer from chat when it sends), with the
-- outcome but no content. Pending rows are the queue: the worker takes
-- those due, so deliveries survive a restart.
CREATE TABLE integrations.deliveries (
    id              uuid PRIMARY KEY,
    integration_id  uuid NOT NULL REFERENCES integrations.integrations (id) ON DELETE CASCADE,
    channel_id      uuid,
    message_id      uuid,
    status          text NOT NULL CHECK (status IN ('pending', 'delivered', 'failed', 'skipped')),
    attempts        integer NOT NULL DEFAULT 0 CHECK (attempts >= 0),
    status_code     integer,
    error           text CHECK (char_length(error) <= 200),
    next_attempt_at timestamptz,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    answer_message_id uuid,
    answered_by       uuid,
    CHECK ((status = 'pending') = (next_attempt_at IS NOT NULL)),
    CONSTRAINT deliveries_answer CHECK ((answer_message_id IS NULL) = (answered_by IS NULL))
);
CREATE UNIQUE INDEX deliveries_message ON integrations.deliveries (integration_id, message_id) WHERE message_id IS NOT NULL;
CREATE UNIQUE INDEX deliveries_answer_once ON integrations.deliveries (integration_id, answer_message_id, answered_by)
    WHERE answered_by IS NOT NULL;
CREATE INDEX deliveries_log ON integrations.deliveries (integration_id, id);
CREATE INDEX deliveries_due ON integrations.deliveries (next_attempt_at) WHERE status = 'pending';
CREATE INDEX deliveries_age ON integrations.deliveries (created_at);
GRANT SELECT, INSERT, DELETE, UPDATE (status, attempts, status_code, error, next_attempt_at, updated_at)
    ON integrations.deliveries TO aiyori_app;

-- One receiver an admin's integrations may reach on a private network:
-- a host and port, not every port of a host.
CREATE TABLE integrations.hosts (
    host       text NOT NULL CHECK (host ~ '^[a-z0-9.:-]{1,253}$'),
    port       integer NOT NULL CHECK (port BETWEEN 1 AND 65535),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    PRIMARY KEY (host, port)
);
GRANT SELECT, INSERT, DELETE ON integrations.hosts TO aiyori_app;
