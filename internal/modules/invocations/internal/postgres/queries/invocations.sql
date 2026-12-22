-- name: LockHolds :exec
-- Shared, around an erasure or sweep that keeps what legal holds cover
-- (chat.HoldsLock).
SELECT pg_advisory_xact_lock_shared(hashtextextended('chat.holds', 0));

-- name: OpenInvocation :exec
INSERT INTO invocations.invocations (id, agent_id, asker_id, channel_id, message_id, reply_id, trigger, hops,
    grant_reach, grant_documents, runtime, host, outcome, cost_usd, created_at, closed_at, member, thread_root_id)
VALUES (sqlc.arg(id), sqlc.arg(agent_id), sqlc.arg(asker_id), sqlc.arg(channel_id), sqlc.narg(message_id),
    sqlc.narg(reply_id), sqlc.arg(trigger), sqlc.arg(hops), sqlc.arg(grant_reach), sqlc.arg(grant_documents),
    sqlc.arg(runtime), sqlc.arg(host), sqlc.narg(outcome), sqlc.narg(cost_usd)::float8, sqlc.arg(created_at),
    sqlc.narg(closed_at), sqlc.arg(member), sqlc.narg(thread_root_id));

-- name: AskedBy :many
SELECT * FROM invocations.invocations WHERE asker_id = sqlc.arg(person) ORDER BY created_at, id;

-- name: InvocationsOf :many
SELECT * FROM invocations.invocations WHERE agent_id = ANY(sqlc.arg(agents)::uuid[]) ORDER BY created_at, id;

-- name: ForgetAskers :exec
-- Erased askers' invocations keep agent, conversation, trigger,
-- outcome and cost and name nobody; a held conversation, or a hold naming
-- the asker as custodian, keeps them (docs/explanation/legal-holds.md). The caller holds
-- chat.HoldsLock shared and read the holds in its transaction.
UPDATE invocations.invocations SET asker_id = '00000000-0000-0000-0000-000000000000'
WHERE asker_id = ANY(sqlc.arg(people)::uuid[]) AND NOT asker_id = ANY(sqlc.arg(custodians)::uuid[])
    AND NOT channel_id = ANY(sqlc.arg(held_channels)::uuid[]);

-- name: ForgetAskersBefore :execrows
-- One batch of invocations past their retention, but those a hold keeps
-- (ForgetAskers), which fill no batch.
UPDATE invocations.invocations SET asker_id = '00000000-0000-0000-0000-000000000000'
WHERE id IN (
    SELECT i.id FROM invocations.invocations i
    WHERE i.created_at < sqlc.arg(before)::timestamptz
      AND i.asker_id <> '00000000-0000-0000-0000-000000000000'
      AND NOT i.asker_id = ANY(sqlc.arg(custodians)::uuid[])
      AND NOT i.channel_id = ANY(sqlc.arg(held_channels)::uuid[])
    LIMIT sqlc.arg(batch)::bigint);

-- name: NamedPeople :many
-- The people the person columns a hold may keep still name, by id after
-- the cursor: a demo instance's sweep looks among them for the visitors
-- identity deleted (identity.ErasedSweep).
SELECT id::uuid FROM (
    SELECT asker_id AS id FROM invocations.invocations
    UNION SELECT member_id FROM invocations.consents
    UNION SELECT set_by FROM invocations.policies
    UNION SELECT off_by FROM invocations.switches
) named
WHERE id > sqlc.arg(after)::uuid
ORDER BY id
LIMIT sqlc.arg(page)::bigint;

-- name: SetPolicy :exec
INSERT INTO invocations.policies (channel_id, agent_id, grant_reach, grant_documents, set_by, set_at)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: PoliciesSetBy :many
SELECT * FROM invocations.policies WHERE set_by = sqlc.arg(person) ORDER BY set_at, channel_id, agent_id;

-- name: ForgetPolicySetters :exec
UPDATE invocations.policies SET set_by = '00000000-0000-0000-0000-000000000000'
WHERE set_by = ANY(sqlc.arg(people)::uuid[]) AND NOT set_by = ANY(sqlc.arg(custodians)::uuid[])
    AND NOT channel_id = ANY(sqlc.arg(held_channels)::uuid[]);

-- name: SayYes :exec
INSERT INTO invocations.consents (channel_id, agent_id, member_id, said_at) VALUES ($1, $2, $3, $4);

-- name: ConsentsOf :many
SELECT * FROM invocations.consents WHERE member_id = sqlc.arg(person) ORDER BY said_at, channel_id, agent_id;

-- name: DeleteConsents :exec
DELETE FROM invocations.consents
WHERE member_id = ANY(sqlc.arg(people)::uuid[]) AND NOT member_id = ANY(sqlc.arg(custodians)::uuid[])
    AND NOT channel_id = ANY(sqlc.arg(held_channels)::uuid[]);

-- name: KeepErasedConsents :exec
-- A hold keeps an erased member's yes, in a held conversation or of a
-- custodian, marked so that it no longer counts as one.
UPDATE invocations.consents SET erased_at = sqlc.arg(at)
WHERE member_id = ANY(sqlc.arg(people)::uuid[]) AND erased_at IS NULL
    AND (member_id = ANY(sqlc.arg(custodians)::uuid[]) OR channel_id = ANY(sqlc.arg(held_channels)::uuid[]));

-- name: SwitchOff :exec
INSERT INTO invocations.switches (channel_id, off_by, off_at) VALUES ($1, $2, $3);

-- name: SwitchesOffBy :many
SELECT * FROM invocations.switches WHERE off_by = sqlc.arg(person) ORDER BY off_at, channel_id;

-- name: ForgetSwitchers :exec
UPDATE invocations.switches SET off_by = '00000000-0000-0000-0000-000000000000'
WHERE off_by = ANY(sqlc.arg(people)::uuid[]) AND NOT off_by = ANY(sqlc.arg(custodians)::uuid[])
    AND NOT channel_id = ANY(sqlc.arg(held_channels)::uuid[]);

-- name: ShowNotice :exec
INSERT INTO invocations.notices (person_id, agent_id, host, shown_at) VALUES ($1, $2, $3, $4);

-- name: NoticesOf :many
SELECT * FROM invocations.notices WHERE person_id = sqlc.arg(person) ORDER BY shown_at, agent_id;

-- name: DeleteNotices :exec
DELETE FROM invocations.notices WHERE person_id = sqlc.arg(person);

-- name: OptIn :exec
INSERT INTO invocations.envelopes (agent_id, version, askers, opted_in_by, opted_in_at) VALUES ($1, $2, $3, $4, $5);

-- name: EnvelopesOptedInBy :many
SELECT * FROM invocations.envelopes WHERE opted_in_by = sqlc.arg(person) ORDER BY opted_in_at, agent_id;

-- name: ForgetOptIns :exec
UPDATE invocations.envelopes SET opted_in_by = '00000000-0000-0000-0000-000000000000'
WHERE opted_in_by = sqlc.arg(person);

-- name: CloseInvocation :execrows
UPDATE invocations.invocations SET outcome = sqlc.arg(outcome), closed_at = sqlc.arg(at)::timestamptz
WHERE id = sqlc.arg(id) AND closed_at IS NULL;

-- name: CloseOpenOf :execrows
-- Every open invocation of an agent whose integration went
-- (invocations_open).
UPDATE invocations.invocations SET outcome = sqlc.arg(outcome), closed_at = sqlc.arg(at)::timestamptz
WHERE agent_id = sqlc.arg(agent) AND closed_at IS NULL;

-- name: OpenHops :many
SELECT hops FROM invocations.invocations
WHERE agent_id = sqlc.arg(agent) AND channel_id = sqlc.arg(channel) AND closed_at IS NULL;

-- name: IssueHandle :exec
INSERT INTO invocations.handles (invocation_id, token_hash, expires_at) VALUES ($1, $2, $3);

-- name: HandleByHash :one
SELECT sqlc.embed(h), sqlc.embed(i) FROM invocations.handles h
JOIN invocations.invocations i ON i.id = h.invocation_id
WHERE h.token_hash = sqlc.arg(hash);

-- name: EndHandles :execrows
-- The open handles of the invocations that match every id given, or
-- every open handle; the store never passes an empty scope.
UPDATE invocations.handles h SET ended_at = sqlc.arg(at)::timestamptz, end_reason = sqlc.arg(reason)
FROM invocations.invocations i
WHERE h.invocation_id = i.id AND h.ended_at IS NULL
    AND (sqlc.arg(every)::boolean OR (
        (sqlc.narg(invocation)::uuid IS NULL OR i.id = sqlc.narg(invocation)::uuid)
        AND (sqlc.narg(message)::uuid IS NULL OR i.message_id = sqlc.narg(message)::uuid)
        AND (sqlc.narg(agent)::uuid IS NULL OR i.agent_id = sqlc.narg(agent)::uuid)
        AND (sqlc.narg(channel)::uuid IS NULL OR i.channel_id = sqlc.narg(channel)::uuid)
        AND (sqlc.narg(asker)::uuid IS NULL OR i.asker_id = sqlc.narg(asker)::uuid)));

-- name: OpenWithoutMembership :many
-- The agent's open invocations in the channel where it is no member,
-- which chat reads its grants by.
SELECT * FROM invocations.invocations
WHERE agent_id = sqlc.arg(agent) AND channel_id = sqlc.arg(channel) AND closed_at IS NULL AND NOT member
ORDER BY created_at, id;

-- name: CloseInvocationOfReply :one
UPDATE invocations.invocations SET outcome = sqlc.arg(outcome), closed_at = sqlc.arg(at)::timestamptz
WHERE reply_id = sqlc.arg(reply) AND closed_at IS NULL
RETURNING id;

-- name: MentionWithoutMembership :one
-- The workspace's switch; off without its row.
SELECT COALESCE((SELECT mention_without_membership FROM invocations.settings), false)::boolean;

-- name: SwitchedOff :one
SELECT EXISTS (SELECT 1 FROM invocations.switches WHERE channel_id = sqlc.arg(channel));

-- name: PolicyOf :many
SELECT grant_reach, grant_documents FROM invocations.policies
WHERE channel_id = sqlc.arg(channel) AND agent_id = sqlc.arg(agent);

-- name: YesesTo :many
-- Every yes to the agent in the conversation; one a hold keeps after its
-- member's erasure is marked, and counts as none.
SELECT member_id, (erased_at IS NOT NULL)::boolean AS erased FROM invocations.consents
WHERE channel_id = sqlc.arg(channel) AND agent_id = sqlc.arg(agent);

-- name: EnvelopesOf :many
SELECT * FROM invocations.envelopes WHERE agent_id = ANY(sqlc.arg(agents)::uuid[]) ORDER BY agent_id;

-- name: AddCost :exec
-- A hosted run's cost adds up over its attempts, open or closed.
UPDATE invocations.invocations SET cost_usd = COALESCE(cost_usd, 0) + sqlc.arg(cost)::float8
WHERE reply_id = sqlc.arg(reply);

-- name: InvocationByID :many
SELECT * FROM invocations.invocations WHERE id = sqlc.arg(id);

-- name: OpenExternalOf :many
-- The open calls of external agents a message asked, which their
-- envelopes go to.
SELECT * FROM invocations.invocations
WHERE message_id = sqlc.arg(message) AND closed_at IS NULL AND runtime = 'external' AND NOT member
ORDER BY created_at, id;

-- name: HandleOf :many
SELECT * FROM invocations.handles WHERE invocation_id = sqlc.arg(invocation);

-- name: RetokenHandle :execrows
-- A retried envelope carries a new token; the handle keeps its expiry,
-- and one that ended takes none.
UPDATE invocations.handles SET token_hash = sqlc.arg(hash)
WHERE invocation_id = sqlc.arg(invocation) AND ended_at IS NULL;

-- name: CloseOpenExternal :many
-- Closes with outcome the open calls without membership of external
-- agents that match every id given, or every one, as EndHandles scopes
-- their handles; the store never passes an empty scope.
UPDATE invocations.invocations SET outcome = sqlc.arg(outcome), closed_at = sqlc.arg(at)::timestamptz
WHERE closed_at IS NULL AND runtime = 'external' AND NOT member
    AND (sqlc.arg(every)::boolean OR (
        (sqlc.narg(invocation)::uuid IS NULL OR id = sqlc.narg(invocation)::uuid)
        AND (sqlc.narg(message)::uuid IS NULL OR message_id = sqlc.narg(message)::uuid)
        AND (sqlc.narg(agent)::uuid IS NULL OR agent_id = sqlc.narg(agent)::uuid)
        AND (sqlc.narg(channel)::uuid IS NULL OR channel_id = sqlc.narg(channel)::uuid)
        AND (sqlc.narg(asker)::uuid IS NULL OR asker_id = sqlc.narg(asker)::uuid)))
RETURNING id;

-- name: CloseLapsed :many
-- An external reply still open when its handle ended or expired fails as
-- timedOut (ADR 0040).
UPDATE invocations.invocations i SET outcome = 'timedOut', closed_at = sqlc.arg(at)::timestamptz
FROM invocations.handles h
WHERE h.invocation_id = i.id AND i.closed_at IS NULL AND i.runtime = 'external' AND NOT i.member
    AND (h.ended_at IS NOT NULL OR h.expires_at <= sqlc.arg(at)::timestamptz)
RETURNING i.id;

-- name: BusiestAskers :many
-- The askers with the most invocations the caps count since a time; a
-- wake no person asked has the nil asker and is no asker's.
SELECT asker_id AS id, count(*)::integer AS used FROM invocations.invocations
WHERE created_at > sqlc.arg(since) AND trigger <> ALL(sqlc.arg(uncapped)::text[])
    AND asker_id <> '00000000-0000-0000-0000-000000000000'
GROUP BY asker_id ORDER BY used DESC, asker_id LIMIT sqlc.arg(max);

-- name: BusiestChannels :many
SELECT channel_id AS id, count(*)::integer AS used FROM invocations.invocations
WHERE created_at > sqlc.arg(since) AND trigger <> ALL(sqlc.arg(uncapped)::text[])
GROUP BY channel_id ORDER BY used DESC, channel_id LIMIT sqlc.arg(max);
