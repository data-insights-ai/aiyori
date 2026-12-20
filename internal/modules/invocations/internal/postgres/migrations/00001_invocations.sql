-- The invocations module (docs/adr/0040-one-participant-model-for-agents.md):
-- every call of an agent of any runtime, the read handle an external
-- agent reads its grant with, what a conversation allows outside agents
-- (its policy, its members' yeses, its switch), the workspace's switch
-- for mention without membership, the notices askers were shown and the
-- owners' envelope opt-ins. Channel, message and account ids are chat's
-- and identity's; they are not foreign keys across schemas. Nothing here
-- holds a message's text. A person column is the nil id once its person
-- was erased or the retention passed (ADR 0016), except where a legal
-- hold keeps it (ADR 0023).

-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE SCHEMA invocations;
GRANT USAGE ON SCHEMA invocations TO aiyori_app;

-- One row per call of an agent: who asked which agent where, by what,
-- with which grant, how deep in a chain of agents (hops), on which
-- runtime and host, and how it ended. outcome and closed_at stay NULL
-- while it is open. cost_usd is NULL where Aiyori cannot know it (an
-- external agent). asker_id is the nil id past AGENT_INVOCATION_RETENTION
-- and once the asker is erased, outside held conversations.
CREATE TABLE invocations.invocations (
    id              uuid PRIMARY KEY,
    agent_id        uuid NOT NULL,
    asker_id        uuid NOT NULL,
    channel_id      uuid NOT NULL,
    message_id      uuid,
    reply_id        uuid,
    trigger         text NOT NULL CHECK (trigger IN ('mention', 'direct', 'membership', 'observe', 'eventRule',
        'workflow', 'command', 'outgoingWebhook')),
    hops            integer NOT NULL DEFAULT 0 CHECK (hops >= 0),
    grant_reach     text NOT NULL CHECK (grant_reach IN ('ids', 'message', 'thread', 'conversation')),
    grant_documents boolean NOT NULL DEFAULT false,
    runtime         text NOT NULL CHECK (runtime IN ('hosted', 'external', 'none')),
    host            text NOT NULL DEFAULT '' CHECK (length(host) <= 255),
    outcome         text CHECK (outcome IN ('answered', 'delivered', 'failed', 'stopped', 'timedOut',
        'agentUnreachable', 'refused')),
    cost_usd        numeric(14, 8) CHECK (cost_usd >= 0),
    created_at      timestamptz NOT NULL,
    closed_at       timestamptz,
    CONSTRAINT invocations_closed CHECK ((outcome IS NULL) = (closed_at IS NULL))
);
CREATE INDEX invocations_asker ON invocations.invocations (asker_id, created_at);
CREATE INDEX invocations_agent ON invocations.invocations (agent_id, created_at);
CREATE INDEX invocations_channel ON invocations.invocations (channel_id, created_at);
CREATE INDEX invocations_created ON invocations.invocations (created_at);
CREATE INDEX invocations_open ON invocations.invocations (agent_id) WHERE closed_at IS NULL;
GRANT SELECT, INSERT, UPDATE (asker_id) ON invocations.invocations TO aiyori_app;

-- The read handle of an external invocation: only its token's hash, so a
-- copy of the database reads nothing. It ends at expires_at, or earlier
-- with the reason it ended for.
CREATE TABLE invocations.handles (
    invocation_id uuid PRIMARY KEY REFERENCES invocations.invocations (id),
    token_hash    bytea NOT NULL UNIQUE CHECK (length(token_hash) = 32),
    expires_at    timestamptz NOT NULL,
    ended_at      timestamptz,
    end_reason    text CHECK (length(end_reason) BETWEEN 1 AND 40),
    CONSTRAINT handles_ended CHECK ((ended_at IS NULL) = (end_reason IS NULL))
);

-- A channel's grant for one agent, set by its owners.
CREATE TABLE invocations.policies (
    channel_id      uuid NOT NULL,
    agent_id        uuid NOT NULL,
    grant_reach     text NOT NULL CHECK (grant_reach IN ('ids', 'message', 'thread', 'conversation')),
    grant_documents boolean NOT NULL DEFAULT false,
    set_by          uuid NOT NULL,
    set_at          timestamptz NOT NULL,
    PRIMARY KEY (channel_id, agent_id)
);
CREATE INDEX policies_set_by ON invocations.policies (set_by);
GRANT SELECT, INSERT, UPDATE (set_by) ON invocations.policies TO aiyori_app;

-- A member's yes to an agent in a direct or group conversation. One kept
-- for a legal hold after its member's erasure has erased_at: it counts
-- for the hold only, never as a yes.
CREATE TABLE invocations.consents (
    channel_id uuid NOT NULL,
    agent_id   uuid NOT NULL,
    member_id  uuid NOT NULL,
    said_at    timestamptz NOT NULL,
    erased_at  timestamptz,
    PRIMARY KEY (channel_id, agent_id, member_id)
);
CREATE INDEX consents_member ON invocations.consents (member_id);
GRANT SELECT, INSERT, UPDATE (erased_at), DELETE ON invocations.consents TO aiyori_app;

-- A conversation where mention without membership is switched off.
CREATE TABLE invocations.switches (
    channel_id uuid PRIMARY KEY,
    off_by     uuid NOT NULL,
    off_at     timestamptz NOT NULL
);
CREATE INDEX switches_off_by ON invocations.switches (off_by);
GRANT SELECT, INSERT, UPDATE (off_by) ON invocations.switches TO aiyori_app;

-- The workspace's one row: whether agents may be mentioned where they
-- are no member. Without a row it is off.
CREATE TABLE invocations.settings (
    id                         boolean PRIMARY KEY DEFAULT true CHECK (id),
    mention_without_membership boolean NOT NULL DEFAULT false,
    updated_at                 timestamptz NOT NULL
);

-- The host a person was last told an external agent sends to; a new host
-- shows the notice again.
CREATE TABLE invocations.notices (
    person_id uuid NOT NULL,
    agent_id  uuid NOT NULL,
    host      text NOT NULL CHECK (length(host) BETWEEN 1 AND 255),
    shown_at  timestamptz NOT NULL,
    PRIMARY KEY (person_id, agent_id)
);
GRANT SELECT, INSERT, DELETE ON invocations.notices TO aiyori_app;

-- An owner's opt-in to the invocation envelope of one version for their
-- agent: without it the agent's webhook gets only today's payloads.
CREATE TABLE invocations.envelopes (
    agent_id    uuid PRIMARY KEY,
    version     integer NOT NULL CHECK (version >= 1),
    opted_in_by uuid NOT NULL,
    opted_in_at timestamptz NOT NULL
);
CREATE INDEX envelopes_opted_in_by ON invocations.envelopes (opted_in_by);
GRANT SELECT, INSERT, UPDATE (opted_in_by) ON invocations.envelopes TO aiyori_app;
