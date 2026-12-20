-- The assistant module: an assistant's settings and their versions, its
-- runs and what they cost, billing (docs/explanation/assistants.md#who-pays), skills, hooks and
-- confirmations, connectors, sandbox runs (docs/explanation/agent-tools.md), summaries, feedback
-- and evaluations, event rules, the workspace search's settings and what
-- assistants do later. An assistant's account (name, initials, owner,
-- disabled) is identity's; ids of other schemas are not foreign keys.
-- The work role answers: it reads the settings, the billing policy, the
-- keys that may pay and the people's limits, and records each run.

-- +goose Up
CREATE SCHEMA assistant;
GRANT USAGE ON SCHEMA assistant TO aiyori_app, aiyori_work;

-- Settings are written before the account and deleted again when the
-- account cannot be created. browser: the owner let the assistant use a
-- browser (Playwright MCP in an internet sandbox with a profile in
-- memory).
CREATE TABLE assistant.assistants (
    user_id      uuid PRIMARY KEY,
    -- An id of the provider's catalog (rho-llm's registry).
    model        text NOT NULL CHECK (length(model) BETWEEN 1 AND 200),
    -- The system prompt; empty for none.
    instructions text NOT NULL CHECK (length(instructions) <= 20000),
    updated_at   timestamptz NOT NULL,
    -- Counts changes, so an update made on a stale read is refused
    -- instead of overwriting another one.
    version      integer NOT NULL DEFAULT 1 CHECK (version >= 1),
    provider     text NOT NULL CHECK (length(provider) BETWEEN 1 AND 60),
    browser      boolean NOT NULL DEFAULT false
);
GRANT SELECT, INSERT, DELETE, UPDATE (model, instructions, updated_at, version, provider, browser)
    ON assistant.assistants TO aiyori_app;
GRANT SELECT ON assistant.assistants TO aiyori_work;

-- Every saved version of an assistant's settings (V2-14), written with
-- the settings by the api. A version is saved when what changes behavior
-- changes: provider, model, instructions or the browser. The versions of
-- a person's assistant are that person's data: exported, and deleted with
-- their account but the current one.
CREATE TABLE assistant.versions (
    assistant_id uuid NOT NULL REFERENCES assistant.assistants (user_id) ON DELETE CASCADE,
    version      integer NOT NULL CHECK (version >= 1),
    provider     text NOT NULL CHECK (length(provider) BETWEEN 1 AND 60),
    model        text NOT NULL CHECK (length(model) BETWEEN 1 AND 200),
    instructions text NOT NULL CHECK (length(instructions) <= 20000),
    browser      boolean NOT NULL,
    created_at   timestamptz NOT NULL,
    PRIMARY KEY (assistant_id, version)
);
GRANT SELECT, INSERT, DELETE ON assistant.versions TO aiyori_app;

-- The default assistant of each owner: a person's answers their slash
-- commands, the organization's those of people without one of their own
-- (owner_id NULL).
CREATE TABLE assistant.defaults (
    assistant_id uuid PRIMARY KEY,
    owner_id     uuid UNIQUE NULLS NOT DISTINCT
);
GRANT SELECT, INSERT, DELETE ON assistant.defaults TO aiyori_app;
GRANT SELECT ON assistant.defaults TO aiyori_work;

-- One row per answer of an assistant (a run): what triggered it, the side
-- that pays, how it ended and what it used. Billing (AI-5) sums it per
-- payer, person, channel and model. Its id is the reply the assistant
-- writes in chat. No message text is stored here.
--
-- A slash command's run, a follow-up the assistant set itself, a person's
-- recurring task, an evaluation's run, a meeting's summary and the runs
-- of the workspace search have no message that asked; an event rule's
-- run (V2-12) may have one (a matching message or file) or not (a new
-- member). An observe run is the small model's decision on a new message
-- (its id the decision's, no reply), an observeReply run the observer's
-- answer; requested_by is the assistant there, as no person asked, and
-- each is counted per channel and hour on runs_channel. An evaluation's
-- runs have no conversation, nor has a person's search through the API.
-- Embedding messages and questions (V2-8) are runs like answers, paid and
-- limited as they are: 'embed' names no assistant (the nil id), the
-- channel and the author whose side paid; 'search' the assistant whose
-- run asked, or the nil id and no channel for a person's search through
-- the API, which counts against AI_SEARCHES_PER_PERSON_PER_HOUR.
--
-- key_id is the key that paid: NULL for the configured fallback key and
-- for a run no key paid (key_scope says which); a deleted key's runs keep
-- it. The side that pays is billing's to settle (a group conversation
-- under channel_and_user is personal), so it can change when the run
-- finishes. A run records the version that answered and the skills and
-- tools it used, whether writing its summary failed, and the event rule
-- that started it. It names who asked for as long as billing and the
-- legal period for invoices need it (ASSISTANT_RUN_RETENTION), and no
-- longer than the account exists; then it keeps its sums and the nil id
-- (docs/adr/0016-retention-and-personal-data.md).
CREATE TABLE assistant.runs (
    id                 uuid PRIMARY KEY,
    assistant_id       uuid NOT NULL,
    channel_id         uuid,
    message_id         uuid,
    requested_by       uuid NOT NULL,
    trigger            text NOT NULL CHECK (trigger IN ('mention', 'direct', 'command', 'observe', 'observeReply', 'followUp',
        'task', 'evaluation', 'eventRule', 'meeting', 'embed', 'search')),
    payer              text NOT NULL CHECK (payer IN ('channel', 'personal', 'organization')),
    state              text NOT NULL CHECK (state IN ('writing', 'waiting', 'done', 'failed')),
    problem            text CHECK (length(problem) BETWEEN 1 AND 40),
    model              text NOT NULL DEFAULT '' CHECK (length(model) <= 200),
    input_tokens       integer NOT NULL DEFAULT 0 CHECK (input_tokens >= 0),
    output_tokens      integer NOT NULL DEFAULT 0 CHECK (output_tokens >= 0),
    cache_read_tokens  integer NOT NULL DEFAULT 0 CHECK (cache_read_tokens >= 0),
    cache_write_tokens integer NOT NULL DEFAULT 0 CHECK (cache_write_tokens >= 0),
    -- rho-llm's estimate in US dollars; 0 for an unpriced model.
    cost_usd           numeric(14, 8) NOT NULL DEFAULT 0 CHECK (cost_usd >= 0),
    started_at         timestamptz NOT NULL,
    finished_at        timestamptz,
    key_id             uuid,
    key_scope          text CHECK (key_scope IN ('organization', 'channel', 'person')),
    provider           text NOT NULL DEFAULT '' CHECK (length(provider) <= 60),
    compaction_failed  boolean NOT NULL DEFAULT false,
    assistant_version  integer CHECK (assistant_version >= 1),
    skills             text[] NOT NULL DEFAULT '{}' CHECK (cardinality(skills) <= 100),
    tools              text[] NOT NULL DEFAULT '{}' CHECK (cardinality(tools) <= 100),
    event_rule_id      uuid,
    CONSTRAINT runs_message_check CHECK (trigger = 'eventRule'
        OR (message_id IS NULL) = (trigger IN ('command', 'followUp', 'task', 'evaluation', 'meeting', 'embed', 'search'))),
    CONSTRAINT runs_channel_check CHECK (trigger = 'search' OR (channel_id IS NULL) = (trigger = 'evaluation')),
    CONSTRAINT runs_event_rule_check CHECK ((event_rule_id IS NULL) = (trigger <> 'eventRule'))
);
CREATE INDEX runs_requested_by ON assistant.runs (requested_by, started_at);
CREATE INDEX runs_channel ON assistant.runs (channel_id, started_at);
CREATE INDEX runs_key ON assistant.runs (key_id, started_at) WHERE key_id IS NOT NULL;
CREATE INDEX runs_started ON assistant.runs (started_at);
-- The sweep looks for slash commands' runs still writing after their
-- time; they are few, so it reads them without the runs of every past
-- answer.
CREATE INDEX runs_open_commands ON assistant.runs (started_at) WHERE trigger = 'command' AND state = 'writing';
-- The retention sweep reads only runs that still name someone.
CREATE INDEX runs_named_started ON assistant.runs (started_at)
    WHERE requested_by <> '00000000-0000-0000-0000-000000000000';
CREATE INDEX runs_assistant_version ON assistant.runs (assistant_id, assistant_version);
CREATE INDEX runs_searches ON assistant.runs (requested_by, started_at) WHERE trigger = 'search' AND assistant_id = '00000000-0000-0000-0000-000000000000';
GRANT SELECT, INSERT, UPDATE (state, problem, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd,
    finished_at, key_id, key_scope, provider, payer, compaction_failed, assistant_version, skills, tools, requested_by)
    ON assistant.runs TO aiyori_app;
GRANT SELECT, INSERT, UPDATE (state, problem, model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd,
    finished_at, key_id, key_scope, provider, payer, compaction_failed, assistant_version, skills, tools)
    ON assistant.runs TO aiyori_work;

-- Billing (docs/explanation/assistants.md#who-pays): the organization's policy; provider keys of the
-- organization, a channel or a person, one per owner and provider, sealed
-- with envelope encryption under AI_KEYS_KEK; and the people's own
-- monthly limits. Amounts are millionths of a US dollar.
--
-- At most one row; without one the policy is 'organization'.
CREATE TABLE assistant.billing (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    policy     text NOT NULL CHECK (policy IN ('organization', 'channel_and_user', 'mixed')),
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (policy, updated_by, updated_at) ON assistant.billing TO aiyori_app;
GRANT SELECT ON assistant.billing TO aiyori_work;

CREATE TABLE assistant.keys (
    id                   uuid PRIMARY KEY,
    scope                text NOT NULL CHECK (scope IN ('organization', 'channel', 'person')),
    -- The channel or the person; NULL for the organization.
    owner_id             uuid CHECK ((scope = 'organization') = (owner_id IS NULL)),
    provider             text NOT NULL CHECK (length(provider) BETWEEN 1 AND 60),
    -- The key, sealed by rho-kit's envelope encryption and bound to id,
    -- scope, owner and provider; it is opened only for a call.
    sealed               bytea NOT NULL,
    last4                text NOT NULL CHECK (length(last4) = 4),
    monthly_limit_micros bigint CHECK (monthly_limit_micros >= 0),
    -- The default limit of each person on an organization key.
    person_limit_micros  bigint CHECK (person_limit_micros >= 0),
    created_by           uuid NOT NULL,
    created_at           timestamptz NOT NULL,
    updated_at           timestamptz NOT NULL,
    CHECK (person_limit_micros IS NULL OR scope = 'organization'),
    UNIQUE NULLS NOT DISTINCT (scope, owner_id, provider)
);
GRANT SELECT, INSERT, DELETE, UPDATE (sealed, last4, monthly_limit_micros, person_limit_micros, updated_at)
    ON assistant.keys TO aiyori_app;
GRANT SELECT ON assistant.keys TO aiyori_work;

-- A person's own limit on each organization key, in place of its default.
CREATE TABLE assistant.person_limits (
    user_id              uuid PRIMARY KEY,
    monthly_limit_micros bigint NOT NULL CHECK (monthly_limit_micros >= 0),
    updated_by           uuid NOT NULL,
    updated_at           timestamptz NOT NULL
);
GRANT SELECT, INSERT, DELETE, UPDATE (monthly_limit_micros, updated_by, updated_at) ON assistant.person_limits TO aiyori_app;
GRANT SELECT ON assistant.person_limits TO aiyori_work;

-- Connectors (AI-8, docs/explanation/agent-tools.md): remote MCP servers or outside agents (A2A,
-- V2-15) an admin lists in the catalog, bound to the organization, a
-- channel, a person or an assistant, and the connections that sign in to
-- them: the organization's or a channel's (the channel side's runs use
-- them) or a person's own (their personal runs). A server signs in with
-- OAuth, with a credential its side's managers enter once (token), or not
-- at all. A connection's tokens are sealed under AI_KEYS_KEK; the api
-- seals them after a sign-in or when a credential is entered, the work
-- role opens them for a call and seals them again after a refresh. A
-- token connection has no issuer, refresh or revocation endpoint. Whether
-- a channel without a connection of its own may sign in with the
-- organization's connection is the admins' choice per server, off by
-- default, since whoever owns a channel binds servers to it and would
-- otherwise reach the organization's account.
CREATE TABLE assistant.connector_servers (
    id                        uuid PRIMARY KEY,
    name                      text NOT NULL UNIQUE CHECK (name ~ '^[a-z0-9]+(-[a-z0-9]+)*$' AND length(name) <= 32),
    title                     text NOT NULL CHECK (length(title) BETWEEN 1 AND 80),
    description               text NOT NULL CHECK (length(description) <= 1000),
    url                       text NOT NULL CHECK (length(url) BETWEEN 1 AND 2048),
    auth                      text NOT NULL CHECK (auth IN ('oauth', 'token', 'none')),
    -- A client registered at the server's authorization server ahead of
    -- time; empty for the client ID metadata document.
    client_id                 text NOT NULL CHECK (length(client_id) <= 512),
    scopes                    text[] NOT NULL,
    created_by                uuid NOT NULL,
    created_at                timestamptz NOT NULL,
    channels_use_organization boolean NOT NULL DEFAULT false,
    protocol                  text NOT NULL DEFAULT 'mcp' CHECK (protocol IN ('mcp', 'a2a'))
);
GRANT SELECT, INSERT, DELETE, UPDATE (channels_use_organization) ON assistant.connector_servers TO aiyori_app;
GRANT SELECT ON assistant.connector_servers TO aiyori_work;

CREATE TABLE assistant.connectors (
    id             uuid PRIMARY KEY,
    server_id      uuid NOT NULL REFERENCES assistant.connector_servers (id) ON DELETE CASCADE,
    scope          text NOT NULL CHECK (scope IN ('organization', 'channel', 'person', 'assistant')),
    -- The channel, person or assistant; NULL for the organization.
    owner_id       uuid CHECK ((scope = 'organization') = (owner_id IS NULL)),
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL,
    -- The last import of the server's skills: queued, done or failed,
    -- with how many it brought and the reason it failed.
    import_state   text CHECK (import_state IN ('queued', 'done', 'failed')),
    import_count   integer NOT NULL DEFAULT 0 CHECK (import_count >= 0),
    import_problem text NOT NULL DEFAULT '' CHECK (length(import_problem) <= 64),
    imported_at    timestamptz,
    UNIQUE NULLS NOT DISTINCT (server_id, scope, owner_id)
);
CREATE INDEX connectors_owner ON assistant.connectors (scope, owner_id);
GRANT SELECT, INSERT, DELETE, UPDATE (import_state, import_count, import_problem, imported_at) ON assistant.connectors TO aiyori_app;
GRANT SELECT, UPDATE (import_state, import_count, import_problem, imported_at) ON assistant.connectors TO aiyori_work;

CREATE TABLE assistant.connector_connections (
    id             uuid PRIMARY KEY,
    server_id      uuid NOT NULL REFERENCES assistant.connector_servers (id) ON DELETE CASCADE,
    side           text NOT NULL CHECK (side IN ('organization', 'channel', 'person')),
    -- The channel or person; NULL for the organization.
    owner_id       uuid CHECK ((side = 'organization') = (owner_id IS NULL)),
    -- Where the tokens came from and how to refresh them.
    issuer         text NOT NULL CHECK (length(issuer) <= 2048),
    token_endpoint text NOT NULL CHECK (length(token_endpoint) <= 2048),
    -- Where the tokens are revoked when the connection goes (RFC 7009);
    -- empty when the authorization server names none.
    revocation_endpoint text NOT NULL CHECK (length(revocation_endpoint) <= 2048),
    client_id      text NOT NULL CHECK (length(client_id) <= 2048),
    resource       text NOT NULL CHECK (length(resource) <= 2048),
    scopes         text NOT NULL CHECK (length(scopes) <= 2048),
    tokens         bytea NOT NULL,
    expires_at     timestamptz,
    -- Counts the stored tokens up; a refresh holds the row locked, so a
    -- rotating refresh token is used once.
    version        integer NOT NULL,
    connected_by   uuid NOT NULL,
    connected_at   timestamptz NOT NULL,
    refreshed_at   timestamptz,
    UNIQUE NULLS NOT DISTINCT (server_id, side, owner_id)
);
CREATE INDEX connector_connections_owner ON assistant.connector_connections (side, owner_id);
GRANT SELECT, INSERT, DELETE, UPDATE (issuer, token_endpoint, revocation_endpoint, client_id, resource, scopes, tokens, expires_at, version,
    connected_by, connected_at, refreshed_at) ON assistant.connector_connections TO aiyori_app;
GRANT SELECT, UPDATE (tokens, expires_at, version, refreshed_at) ON assistant.connector_connections TO aiyori_work;

-- Skills (docs/explanation/agent-tools.md): folders in the Agent Skills format bound to the
-- organization, a channel, a person or an assistant, each with what its
-- SKILL.md declares, the digest of its files and the digest someone
-- approved; a run uses a skill only while the two are equal. Each skill
-- registers what one run of its script needs (CPU in thousandths of a
-- core, memory in MiB, its longest run time in seconds), approved with
-- its files, and whether its script may read Aiyori through a key made
-- for its one run (metadata.api: read, internet skills only). The api
-- manages them; the work role reads them for runs. A skill a connector
-- imported from the server's Skills extension names it and its SKILL.md's
-- URI and goes with it; the work role, which imports them as the person
-- who asked, stores and replaces them, never approved: it may write no
-- approval column.
CREATE TABLE assistant.skills (
    id                  uuid PRIMARY KEY,
    scope               text NOT NULL CHECK (scope IN ('organization', 'channel', 'person', 'assistant')),
    -- The channel, person or assistant; NULL for the organization.
    owner_id            uuid CHECK ((scope = 'organization') = (owner_id IS NULL)),
    name                text NOT NULL CHECK (length(name) <= 64 AND name ~ '^[a-z0-9]+(-[a-z0-9]+)*$'),
    description         text NOT NULL CHECK (length(description) BETWEEN 1 AND 1024),
    license             text NOT NULL CHECK (length(license) <= 500),
    compatibility       text NOT NULL CHECK (length(compatibility) <= 500),
    allowed_tools       text NOT NULL CHECK (length(allowed_tools) <= 1000),
    network             text NOT NULL CHECK (network IN ('offline', 'internet')),
    scripts             boolean NOT NULL,
    digest              text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    size                bigint NOT NULL CHECK (size >= 0),
    approved_digest     text CHECK (approved_digest ~ '^sha256:[0-9a-f]{64}$'),
    approved_by         uuid,
    approved_at         timestamptz,
    created_by          uuid NOT NULL,
    created_at          timestamptz NOT NULL,
    updated_by          uuid NOT NULL,
    updated_at          timestamptz NOT NULL,
    source_connector_id uuid REFERENCES assistant.connectors (id) ON DELETE CASCADE,
    source_uri          text CHECK (length(source_uri) <= 2048),
    cpu_millis          integer NOT NULL DEFAULT 500 CHECK (cpu_millis BETWEEN 100 AND 4000),
    memory_mib          integer NOT NULL DEFAULT 512 CHECK (memory_mib BETWEEN 64 AND 8192),
    timeout_seconds     integer NOT NULL DEFAULT 60 CHECK (timeout_seconds BETWEEN 1 AND 900),
    api                 text NOT NULL DEFAULT '' CHECK (api IN ('', 'read')),
    CHECK ((approved_digest IS NULL) = (approved_by IS NULL) AND (approved_by IS NULL) = (approved_at IS NULL)),
    UNIQUE NULLS NOT DISTINCT (scope, owner_id, name),
    CONSTRAINT skills_source CHECK ((source_connector_id IS NULL) = (source_uri IS NULL))
);
CREATE UNIQUE INDEX skills_source_uri ON assistant.skills (source_connector_id, source_uri) WHERE source_connector_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
    approved_digest, approved_by, approved_at, updated_by, updated_at, cpu_millis, memory_mib, timeout_seconds, api)
    ON assistant.skills TO aiyori_app;
GRANT SELECT,
    INSERT (id, scope, owner_id, name, description, license, compatibility, allowed_tools, network, scripts, digest, size,
        created_by, created_at, updated_by, updated_at, source_connector_id, source_uri, cpu_millis, memory_mib, timeout_seconds, api),
    UPDATE (name, description, license, compatibility, allowed_tools, network, scripts, digest, size, updated_by, updated_at,
        cpu_millis, memory_mib, timeout_seconds, api)
    ON assistant.skills TO aiyori_work;

CREATE TABLE assistant.skill_files (
    skill_id uuid NOT NULL REFERENCES assistant.skills (id) ON DELETE CASCADE,
    path     text NOT NULL CHECK (length(path) BETWEEN 1 AND 255),
    content  bytea NOT NULL,
    PRIMARY KEY (skill_id, path)
);
GRANT SELECT, INSERT, DELETE ON assistant.skill_files TO aiyori_app, aiyori_work;

-- Rule hooks before and after an assistant's tool calls (AI-10, docs/explanation/agent-tools.md).
-- A hook is bound to the organization (owner_id zero), a channel, a
-- person or an assistant; its name is unique there and breaks ties of
-- priority.
CREATE TABLE assistant.hooks (
    id         uuid PRIMARY KEY,
    scope      text NOT NULL CHECK (scope IN ('organization', 'channel', 'person', 'assistant')),
    owner_id   uuid NOT NULL,
    name       text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    action     text NOT NULL CHECK (action IN ('allow', 'deny', 'confirm', 'redact', 'cap')),
    tools      text[] NOT NULL,
    targets    text[] NOT NULL,
    pattern    text NOT NULL DEFAULT '' CHECK (length(pattern) <= 500),
    max_chars  integer NOT NULL DEFAULT 0 CHECK (max_chars BETWEEN 0 AND 100000),
    priority   integer NOT NULL CHECK (priority BETWEEN -1000 AND 1000),
    mode       text NOT NULL CHECK (mode IN ('active', 'audit')),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL,
    CHECK ((scope = 'organization') = (owner_id = '00000000-0000-0000-0000-000000000000')),
    UNIQUE (scope, owner_id, name)
);
GRANT SELECT, INSERT, DELETE ON assistant.hooks TO aiyori_app;
GRANT SELECT ON assistant.hooks TO aiyori_work;

-- What a waiting answer waits for: a tool call the person who asked
-- confirms (kind person), a question the assistant asks them (the tool
-- ask_person, whose call is the question and whose answer is their text),
-- or a sandbox run (kind sandbox), which no person decides and the
-- finished run decides; hook_id is the zero id there. A confirmation
-- holds the job of its answer, so deciding it enqueues that job again,
-- and the call (tool, input) the person decides on; the work role deletes
-- decided ones after a month. reads_channel: it also asks whether the
-- script may read the run's channel; read_granted: the person said yes to
-- that, which only the api writes, as they decide, so the work role
-- inserts confirmations with every column but read_granted. A run waiting
-- for it keeps its place in a chain of agents (agent_depth,
-- chat.MaxAgentDepth), and a woken run (a follow-up, a task) its wake
-- (chat.Wake as JSON; NULL for a run a message asked), so the job that
-- resumes it, and the script or browser run it starts, answer as the run
-- they are. The wake's instruction is the person's material like the
-- turns, so wherever the turns are cleared the wake is too. The answer
-- goes with the confirmation (the person's export, erasure with their
-- account, the prune).
CREATE TABLE assistant.confirmations (
    id             uuid PRIMARY KEY,
    reply_id       uuid NOT NULL,
    message_id     uuid NOT NULL,
    channel_id     uuid NOT NULL,
    thread_root_id uuid,
    assistant_id   uuid NOT NULL,
    requested_by   uuid NOT NULL,
    asked          text NOT NULL CHECK (asked IN ('mention', 'direct', 'observe')),
    call           jsonb NOT NULL CHECK (octet_length(call::text) <= 32768),
    turns          jsonb NOT NULL CHECK (octet_length(turns::text) <= 1048576),
    target         text NOT NULL CHECK (length(target) <= 1000),
    hook_id        uuid NOT NULL,
    state          text NOT NULL CHECK (state IN ('pending', 'confirmed', 'refused', 'expired')),
    created_at     timestamptz NOT NULL,
    expires_at     timestamptz NOT NULL,
    decided_at     timestamptz,
    -- The job that resumed the answer after the decision took it, once:
    -- the decision's job from a waiting answer, or the answer's own job
    -- run again when it could not be made to wait.
    resumed_at     timestamptz,
    resumed_by     text CHECK (resumed_by IN ('decision', 'retry')),
    kind           text NOT NULL DEFAULT 'person' CHECK (kind IN ('person', 'sandbox')),
    reads_channel  boolean NOT NULL DEFAULT false,
    read_granted   boolean NOT NULL DEFAULT false,
    answer         text NOT NULL DEFAULT '' CHECK (length(answer) <= 4000),
    agent_depth    smallint NOT NULL DEFAULT 0 CHECK (agent_depth BETWEEN 0 AND 3),
    wake           jsonb,
    CHECK ((resumed_at IS NULL) = (resumed_by IS NULL)),
    CONSTRAINT confirmations_read_asked CHECK (reads_channel OR NOT read_granted)
);
CREATE INDEX confirmations_reply ON assistant.confirmations (reply_id, created_at);
CREATE INDEX confirmations_requester ON assistant.confirmations (requested_by, created_at);
CREATE INDEX confirmations_expiring ON assistant.confirmations (expires_at) WHERE state = 'pending';
CREATE INDEX confirmations_created ON assistant.confirmations (created_at);
GRANT SELECT, DELETE, UPDATE (state, decided_at, expires_at, requested_by, turns, read_granted, answer)
    ON assistant.confirmations TO aiyori_app;
GRANT SELECT, DELETE,
    INSERT (id, reply_id, message_id, channel_id, thread_root_id, assistant_id, requested_by, asked, call, turns, target,
        hook_id, state, created_at, expires_at, decided_at, resumed_at, resumed_by, kind, reads_channel, agent_depth, wake),
    UPDATE (state, decided_at, turns, resumed_at, resumed_by, wake)
    ON assistant.confirmations TO aiyori_work;
GRANT UPDATE (wake) ON assistant.confirmations TO aiyori_app;

-- Workers (docs/explanation/agent-tools.md): a skill's script, or a browser, runs in an
-- OpenSandbox sandbox. A run waits here, oldest first, until a free
-- server of its network, the capacity and the limits per person, channel
-- and skill admit it; its answer meanwhile waits on a confirmation of
-- kind sandbox, which the finished run decides. A browser run's steps are
-- its args, the browser image's digest its digest, and its screenshots,
-- which the api attaches to its answer, are chat's attachment ids in
-- outputs; attached counts them as the api takes them, at most three a
-- run. confirmed says the person said yes to the run, without which its
-- browser reaches only the hosts its steps navigate to. A script returns
-- files as its result: the names it writes in its output folder that the
-- call asked for (output_names), which the api attaches the same way.
-- read_confirmation_id is the person's confirmation that let the run's
-- script read its channel, NULL for a run without a key; one yes, one
-- run. The api makes the key only while that confirmation records their
-- yes, for its person, channel and call, and ends it with the run's time
-- at the latest. The api serves a running run's input files to the work
-- role. A person's runs go with their decided confirmations (ON DELETE
-- CASCADE).
CREATE TABLE assistant.sandbox_runs (
    id                   uuid PRIMARY KEY,
    confirmation_id      uuid NOT NULL UNIQUE REFERENCES assistant.confirmations (id) ON DELETE CASCADE,
    reply_id             uuid NOT NULL,
    call_id              text NOT NULL CHECK (length(call_id) BETWEEN 1 AND 200),
    skill_id             uuid NOT NULL,
    digest               text NOT NULL CHECK (digest ~ '^sha256:[0-9a-f]{64}$'),
    script               text NOT NULL CHECK (length(script) BETWEEN 1 AND 255),
    args                 jsonb NOT NULL CHECK (octet_length(args::text) <= 32768),
    -- Files of the run's conversation the script gets in /workspace/input:
    -- chat's attachment ids, which the api serves to the work role while
    -- the run runs, read as the person who asked.
    inputs               uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(inputs) <= 10),
    network              text NOT NULL CHECK (network IN ('offline', 'internet')),
    -- The server of its network it runs on, which runs no other sandbox
    -- meanwhile (docs/explanation/agent-tools.md); NULL until it starts.
    slot                 integer CHECK (slot >= 0),
    cpu_millis           integer NOT NULL CHECK (cpu_millis > 0),
    memory_mib           integer NOT NULL CHECK (memory_mib > 0),
    timeout_seconds      integer NOT NULL CHECK (timeout_seconds > 0),
    state                text NOT NULL CHECK (state IN ('queued', 'running', 'done', 'timedOut', 'failed', 'canceled')),
    -- The place in the queue its answer shows, 1 for the next; NULL once
    -- it runs or ended.
    place                integer CHECK (place >= 1),
    exit_code            integer,
    -- What the script wrote, bounded; dropped with the answer's rounds.
    output               text NOT NULL DEFAULT '' CHECK (length(output) <= 65536),
    queued_at            timestamptz NOT NULL,
    started_at           timestamptz,
    finished_at          timestamptz,
    read_confirmation_id uuid UNIQUE REFERENCES assistant.confirmations (id) ON DELETE SET NULL,
    kind                 text NOT NULL DEFAULT 'script' CHECK (kind IN ('script', 'browser')),
    outputs              uuid[] NOT NULL DEFAULT '{}' CHECK (cardinality(outputs) <= 3),
    attached             integer NOT NULL DEFAULT 0 CHECK (attached BETWEEN 0 AND 3),
    confirmed            boolean NOT NULL DEFAULT false,
    output_names         text[] NOT NULL DEFAULT '{}' CHECK (cardinality(output_names) <= 3),
    UNIQUE (reply_id, call_id)
);
CREATE INDEX sandbox_runs_open ON assistant.sandbox_runs (queued_at, id) WHERE state IN ('queued', 'running');
GRANT SELECT, INSERT, UPDATE (state, place, slot, exit_code, output, started_at, finished_at, outputs)
    ON assistant.sandbox_runs TO aiyori_work;
GRANT SELECT (id, confirmation_id, state, inputs, read_confirmation_id, call_id, timeout_seconds, kind, reply_id, attached,
    output_names), UPDATE (attached) ON assistant.sandbox_runs TO aiyori_app;

-- The summary of a conversation's older part that an assistant answers
-- from once the conversation is over its budget (AI-15): per assistant
-- and conversation, a channel (thread_root_id zero) or a thread. It is
-- data like the messages it covers (messages, oldest_at): a deleted or
-- edited one drops it (the relay, aiyori_app, and the work role when
-- one changed while it was folded), so does retention past its oldest
-- (the sweep), and a direct conversation's (person_id) goes with its
-- person's account and into their export. It goes with its assistant.
CREATE TABLE assistant.summaries (
    assistant_id   uuid NOT NULL REFERENCES assistant.assistants (user_id) ON DELETE CASCADE,
    channel_id     uuid NOT NULL,
    thread_root_id uuid NOT NULL,
    person_id      uuid,
    text           text NOT NULL CHECK (length(text) BETWEEN 1 AND 100000),
    through_id     uuid NOT NULL,
    messages       uuid[] NOT NULL,
    oldest_at      timestamptz NOT NULL,
    updated_at     timestamptz NOT NULL,
    PRIMARY KEY (assistant_id, channel_id, thread_root_id)
);
CREATE INDEX summaries_messages ON assistant.summaries USING gin (messages);
CREATE INDEX summaries_person ON assistant.summaries (person_id, channel_id) WHERE person_id IS NOT NULL;
CREATE INDEX summaries_oldest ON assistant.summaries (oldest_at);
GRANT SELECT, DELETE ON assistant.summaries TO aiyori_app;
GRANT SELECT, INSERT, UPDATE, DELETE ON assistant.summaries TO aiyori_work;

-- Feedback on answers (V2-14). People rate an answer (ratings): its rater
-- is personal data, removed with their account and forgotten (NULL) past
-- ASSISTANT_RUN_RETENTION, after which the rating counts on without a
-- name. An owner saves example questions (evaluation_sets) and compares
-- two versions on them (evaluations): the api snapshots both sides, the
-- work role answers each question with each side as a run of trigger
-- 'evaluation', paid by the owner, and stores the text
-- (evaluation_answers). The questions, the candidates' instructions and
-- the answers are the owner's data: exported, deleted with their account,
-- and a finished evaluation goes past ASSISTANT_RUN_RETENTION.
CREATE TABLE assistant.ratings (
    id        uuid PRIMARY KEY,
    run_id    uuid NOT NULL REFERENCES assistant.runs (id) ON DELETE CASCADE,
    -- NULL once retention forgot who rated.
    rater_id  uuid,
    helpful   boolean NOT NULL,
    reason    text CHECK (reason IN ('wrong', 'incomplete', 'unclear', 'offTopic', 'other')),
    rated_at  timestamptz NOT NULL,
    CHECK (reason IS NULL OR NOT helpful),
    UNIQUE (run_id, rater_id)
);
CREATE INDEX ratings_rater ON assistant.ratings (rater_id, id) WHERE rater_id IS NOT NULL;
CREATE INDEX ratings_named_rated ON assistant.ratings (rated_at) WHERE rater_id IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (helpful, reason, rated_at, rater_id) ON assistant.ratings TO aiyori_app;

CREATE TABLE assistant.evaluation_sets (
    id           uuid PRIMARY KEY,
    assistant_id uuid NOT NULL REFERENCES assistant.assistants (user_id) ON DELETE CASCADE,
    name         text NOT NULL CHECK (length(name) BETWEEN 1 AND 100),
    questions    text[] NOT NULL CHECK (cardinality(questions) BETWEEN 1 AND 20),
    created_at   timestamptz NOT NULL,
    updated_at   timestamptz NOT NULL
);
CREATE INDEX evaluation_sets_assistant ON assistant.evaluation_sets (assistant_id, name);
GRANT SELECT, INSERT, DELETE, UPDATE (name, questions, updated_at) ON assistant.evaluation_sets TO aiyori_app;

CREATE TABLE assistant.evaluations (
    id             uuid PRIMARY KEY,
    assistant_id   uuid NOT NULL REFERENCES assistant.assistants (user_id) ON DELETE CASCADE,
    set_id         uuid REFERENCES assistant.evaluation_sets (id) ON DELETE SET NULL,
    set_name       text NOT NULL CHECK (length(set_name) BETWEEN 1 AND 100),
    questions      text[] NOT NULL CHECK (cardinality(questions) BETWEEN 1 AND 20),
    state          text NOT NULL CHECK (state IN ('running', 'done', 'failed')),
    created_at     timestamptz NOT NULL,
    finished_at    timestamptz
);
CREATE INDEX evaluations_assistant ON assistant.evaluations (assistant_id, id);
-- One evaluation of an assistant runs at a time (409 for a second).
CREATE UNIQUE INDEX evaluations_one_running ON assistant.evaluations (assistant_id) WHERE state = 'running';
-- Retention deletes finished evaluations past the run period.
CREATE INDEX evaluations_finished ON assistant.evaluations (finished_at) WHERE finished_at IS NOT NULL;
GRANT SELECT, INSERT, DELETE ON assistant.evaluations TO aiyori_app;
GRANT SELECT, UPDATE (state, finished_at) ON assistant.evaluations TO aiyori_work;

-- The two sides compared: side 0 and 1, each a saved version (version)
-- or a candidate not saved yet (version NULL), as they were when the
-- evaluation started.
CREATE TABLE assistant.evaluation_sides (
    evaluation_id uuid NOT NULL REFERENCES assistant.evaluations (id) ON DELETE CASCADE,
    side          smallint NOT NULL CHECK (side IN (0, 1)),
    version       integer CHECK (version >= 1),
    provider      text NOT NULL CHECK (length(provider) BETWEEN 1 AND 60),
    model         text NOT NULL CHECK (length(model) BETWEEN 1 AND 200),
    instructions  text NOT NULL CHECK (length(instructions) <= 20000),
    PRIMARY KEY (evaluation_id, side)
);
GRANT SELECT, INSERT ON assistant.evaluation_sides TO aiyori_app;
GRANT SELECT ON assistant.evaluation_sides TO aiyori_work;

-- A run holds what an answer used and cost; a deleted evaluation keeps
-- its runs for billing.
CREATE TABLE assistant.evaluation_answers (
    evaluation_id uuid NOT NULL REFERENCES assistant.evaluations (id) ON DELETE CASCADE,
    question      smallint NOT NULL CHECK (question BETWEEN 0 AND 19),
    side          smallint NOT NULL CHECK (side IN (0, 1)),
    run_id        uuid NOT NULL,
    text          text NOT NULL CHECK (length(text) <= 100000),
    state         text NOT NULL CHECK (state IN ('done', 'failed')),
    problem       text CHECK (length(problem) BETWEEN 1 AND 40),
    PRIMARY KEY (evaluation_id, question, side)
);
GRANT SELECT ON assistant.evaluation_answers TO aiyori_app;
GRANT SELECT, INSERT ON assistant.evaluation_answers TO aiyori_work;

-- A person starts at most AI_EVALUATIONS_PER_PERSON_PER_HOUR evaluations
-- an hour. Each start is a row here, apart from the evaluation, so
-- deleting an evaluation does not give the start back. The api inserts
-- and counts them; it deletes a person's starts with their account and,
-- in the retention sweep, every start older than the hour, which counts
-- no more. Who started an evaluation is kept nowhere else. No UPDATE: a
-- start is never changed.
CREATE TABLE assistant.evaluation_starts (
    started_by uuid NOT NULL,
    started_at timestamptz NOT NULL
);
CREATE INDEX evaluation_starts_person ON assistant.evaluation_starts (started_by, started_at);
CREATE INDEX evaluation_starts_at ON assistant.evaluation_starts (started_at);
GRANT SELECT, INSERT, DELETE ON assistant.evaluation_starts TO aiyori_app;

-- Event rules (V2-12): per channel, set by its owners and the workspace's
-- admins, a rule starts its assistant when something happens there,
-- without a mention: a message that matches words, a pattern or a sender,
-- a message with a file, or a new member (kinds message, file, member,
-- each with the instruction the run follows); or it reminds the person
-- concerned of an open item of the channel's record (kinds question and
-- actionItem, after after_minutes), with no model call. The api matches
-- and fires them; the work role never reads them, since the run carries
-- the rule's id and instruction in its job. A firing remembers what a
-- rule acted on that no answer's message marks: the person who joined, or
-- the record's entry it reminded of, so each happens once per rule. Who
-- created a rule and the sender it names are personal data: exported,
-- and erased with the account (the creator becomes NULL, a rule naming
-- the person as sender goes).
CREATE TABLE assistant.event_rules (
    id            uuid PRIMARY KEY,
    channel_id    uuid NOT NULL,
    assistant_id  uuid NOT NULL,
    name          text NOT NULL CHECK (length(name) BETWEEN 1 AND 80),
    kind          text NOT NULL CHECK (kind IN ('message', 'file', 'member', 'question', 'actionItem')),
    words         text[] NOT NULL DEFAULT '{}' CHECK (cardinality(words) <= 20),
    pattern       text NOT NULL DEFAULT '' CHECK (length(pattern) <= 200),
    sender_id     uuid,
    instruction   text NOT NULL DEFAULT '' CHECK (length(instruction) <= 2000),
    after_minutes integer NOT NULL DEFAULT 0 CHECK (after_minutes BETWEEN 0 AND 43200),
    paused        boolean NOT NULL DEFAULT false,
    created_by    uuid,
    created_at    timestamptz NOT NULL,
    updated_at    timestamptz NOT NULL,
    CHECK ((kind IN ('question', 'actionItem')) = (instruction = '')),
    CHECK ((kind IN ('question', 'actionItem')) = (after_minutes > 0)),
    UNIQUE (channel_id, name)
);
CREATE INDEX event_rules_assistant ON assistant.event_rules (assistant_id);
CREATE INDEX event_rules_follow_ups ON assistant.event_rules (kind) WHERE kind IN ('question', 'actionItem') AND NOT paused;
CREATE INDEX event_rules_sender ON assistant.event_rules (sender_id) WHERE sender_id IS NOT NULL;
CREATE INDEX event_rules_created_by ON assistant.event_rules (created_by) WHERE created_by IS NOT NULL;
GRANT SELECT, INSERT, DELETE, UPDATE (name, words, pattern, instruction, after_minutes, paused, created_by, updated_at)
    ON assistant.event_rules TO aiyori_app;

-- DELETE: a firing whose run could not open is taken back, and a person's
-- go with their account.
CREATE TABLE assistant.event_rule_firings (
    rule_id    uuid NOT NULL REFERENCES assistant.event_rules (id) ON DELETE CASCADE,
    subject_id uuid NOT NULL,
    fired_at   timestamptz NOT NULL,
    PRIMARY KEY (rule_id, subject_id)
);
CREATE INDEX event_rule_firings_subject ON assistant.event_rule_firings (subject_id);
GRANT SELECT, INSERT, DELETE ON assistant.event_rule_firings TO aiyori_app;

-- The answers the channel's rules opened: one row each, counted and
-- added under the channel's advisory lock before the answer opens, so a
-- burst opens no more than the hourly cap. It holds a channel and a time,
-- nobody's data; rows older than an hour are pruned each round.
CREATE TABLE assistant.event_rule_runs (
    id         uuid PRIMARY KEY,
    channel_id uuid NOT NULL,
    opened_at  timestamptz NOT NULL
);
CREATE INDEX event_rule_runs_channel ON assistant.event_rule_runs (channel_id, opened_at);
GRANT SELECT, INSERT, DELETE ON assistant.event_rule_runs TO aiyori_app;

-- The workspace search (V2-8, docs/explanation/assistants.md, "Asking the
-- workspace"): the organization's embedding model is one row, NULL while
-- the search is off. The api reads and sets it, the work role reads it to
-- embed messages and questions.
CREATE TABLE assistant.search_settings (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    provider   text CHECK (length(provider) BETWEEN 1 AND 60),
    model      text CHECK (length(model) BETWEEN 1 AND 200),
    updated_by uuid NOT NULL,
    updated_at timestamptz NOT NULL,
    CHECK ((provider IS NULL) = (model IS NULL))
);
GRANT SELECT, INSERT, UPDATE (provider, model, updated_by, updated_at) ON assistant.search_settings TO aiyori_app;
GRANT SELECT ON assistant.search_settings TO aiyori_work;

-- What assistants do later: a follow-up an assistant set itself, a
-- person's recurring task of their own assistant and a connector's long
-- job (an MCP task) it follows. user_id is the person each is for: who
-- asked, or the task's owner. run_at is when a follow-up or the next run
-- of a task is due; the tasks' round claims it with attempt_id, the id
-- the answer opens with, and claimed_until. A connector's job has none:
-- its River job follows it, and reply_id is the answer that shows it.
-- depth is how many follow-ups in a row led to a follow-up (assistant's
-- tasks.MaxFollowUpDepth), agent_depth the setting run's place in a chain
-- of outside agents. guests: a connector's long job started beside a
-- guest (docs/explanation/guests.md), so its follow-up signs in with the channel's own
-- connection only, as the run that started it did. The work role, where
-- assistants run, sets them, the api a person's recurring task; the api's
-- round wakes them and both cancel them.
CREATE TABLE assistant.tasks (
    id             uuid PRIMARY KEY,
    kind           text NOT NULL CHECK (kind IN ('followUp', 'recurring', 'connector')),
    assistant_id   uuid NOT NULL,
    user_id        uuid NOT NULL,
    channel_id     uuid,
    thread_root_id uuid,
    asked          text NOT NULL CHECK (asked IN ('mention', 'direct')),
    instruction    text NOT NULL DEFAULT '' CHECK (length(instruction) <= 2000),
    depth          smallint NOT NULL DEFAULT 0 CHECK (depth BETWEEN 0 AND 3),
    run_at         timestamptz,
    repeat         text CHECK (repeat IN ('daily', 'weekdays', 'weekly')),
    time_zone      text NOT NULL DEFAULT '' CHECK (length(time_zone) <= 64),
    attempt_id     uuid,
    claimed_until  timestamptz,
    reply_id       uuid,
    server_id      uuid,
    tool           text NOT NULL DEFAULT '' CHECK (length(tool) <= 200),
    remote_id      text NOT NULL DEFAULT '' CHECK (length(remote_id) <= 500),
    status         text NOT NULL DEFAULT '' CHECK (length(status) <= 500),
    canceled       boolean NOT NULL DEFAULT false,
    created_at     timestamptz NOT NULL,
    agent_depth    smallint NOT NULL DEFAULT 0 CHECK (agent_depth BETWEEN 0 AND 3),
    guests         boolean NOT NULL DEFAULT false,
    CHECK ((kind = 'connector') = (run_at IS NULL)),
    CHECK ((kind = 'recurring') = (repeat IS NOT NULL)),
    CHECK (kind <> 'connector' OR (reply_id IS NOT NULL AND server_id IS NOT NULL AND channel_id IS NOT NULL)),
    CHECK (kind <> 'followUp' OR channel_id IS NOT NULL)
);
CREATE INDEX tasks_due ON assistant.tasks (run_at) WHERE run_at IS NOT NULL;
CREATE INDEX tasks_user ON assistant.tasks (user_id, id);
CREATE INDEX tasks_assistant ON assistant.tasks (assistant_id, id);
CREATE INDEX tasks_long_jobs ON assistant.tasks (created_at, id) WHERE kind = 'connector';
GRANT SELECT, INSERT, DELETE, UPDATE (run_at, attempt_id, claimed_until, status, canceled) ON assistant.tasks TO aiyori_app;
GRANT SELECT, INSERT, DELETE, UPDATE (status) ON assistant.tasks TO aiyori_work;
