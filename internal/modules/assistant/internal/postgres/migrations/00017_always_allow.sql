-- contract: v0.1.23 the check of a hook's action is replaced by a wider one that admits trust, and the organization's proceed rules become trust rules that lift no more than they did (no targets: level tool; only destination patterns: level target; any other target: removed); the release before reads a trust rule as nothing, so a rollback asks before every writing tool as with no rule. proceed stays admitted for that release's writes during a rolling deploy
-- Always allow (docs/explanation/trust-rules.md): a trust rule lets the calls it covers run
-- without asking the person, at a level (conversation, target, tool or
-- all); a person's within the organization's caps (trust_policy). The
-- work role counts the calls each rule let run (trust_uses) for its rate
-- caps, and a confirmation keeps why it asks and what its card offers.

-- +goose Up
SET LOCAL lock_timeout = '5s';

ALTER TABLE assistant.hooks
    ADD COLUMN level             text CHECK (level IN ('conversation', 'target', 'tool', 'all')),
    ADD COLUMN channel_id        uuid,
    ADD COLUMN unattended        boolean NOT NULL DEFAULT false,
    ADD COLUMN guards            text[] NOT NULL DEFAULT '{}',
    ADD COLUMN calls_per_hour    integer NOT NULL DEFAULT 0 CHECK (calls_per_hour BETWEEN 0 AND 1000),
    ADD COLUMN external_per_hour integer NOT NULL DEFAULT 0 CHECK (external_per_hour BETWEEN 0 AND 1000),
    ADD COLUMN expires_at        timestamptz,
    DROP CONSTRAINT hooks_action_check,
    ADD CONSTRAINT hooks_action_check CHECK (action IN ('allow', 'deny', 'confirm', 'proceed', 'trust', 'redact', 'cap'));

-- A proceed rule becomes a trust rule that lifts no more than it did
-- (hooks.FromProceed reads one the release before writes the same way):
-- without targets, of its tools; with targets that all name destinations,
-- of those; with any other target it would lift more, so it is removed.
DELETE FROM assistant.hooks WHERE action = 'proceed' AND (scope <> 'organization' OR cardinality(targets) > 0 AND EXISTS (
    SELECT FROM unnest(targets) AS t WHERE t !~ '^(mail:[^ *@]*@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+|host:(\*\*?\.)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+|(folder|file):[^ */]+)$'
));
UPDATE assistant.hooks SET action = 'trust', level = CASE WHEN cardinality(targets) = 0 THEN 'tool' ELSE 'target' END WHERE action = 'proceed';

ALTER TABLE assistant.hooks
    ADD CONSTRAINT hooks_trust_check CHECK (
        (action = 'trust') = (level IS NOT NULL)
        AND (action <> 'trust' OR scope IN ('organization', 'person'))
        AND (coalesce(level, '') = 'conversation') = (channel_id IS NOT NULL)
        AND (unattended = false OR level = 'target')
        AND (cardinality(guards) = 0 OR (scope = 'organization' AND action = 'trust'))
    );

-- The organization's caps on its people's trust rules. At most one row;
-- without one the defaults hold (hooks.DefaultPolicy).
CREATE TABLE assistant.trust_policy (
    id                 boolean PRIMARY KEY DEFAULT true CHECK (id),
    max_levels         jsonb NOT NULL CHECK (jsonb_typeof(max_levels) = 'object'),
    blanket            boolean NOT NULL,
    internal_mail_only boolean NOT NULL,
    internal_domains   text[] NOT NULL CHECK (cardinality(internal_domains) <= 50),
    rule_days          integer NOT NULL CHECK (rule_days BETWEEN 0 AND 3650),
    calls_per_hour     integer NOT NULL CHECK (calls_per_hour BETWEEN 1 AND 1000),
    external_per_hour  integer NOT NULL CHECK (external_per_hour BETWEEN 1 AND 1000),
    unattended         boolean NOT NULL,
    updated_by         uuid NOT NULL,
    updated_at         timestamptz NOT NULL
);
GRANT SELECT, INSERT, UPDATE (max_levels, blanket, internal_mail_only, internal_domains, rule_days, calls_per_hour,
    external_per_hour, unattended, updated_by, updated_at) ON assistant.trust_policy TO aiyori_app;
GRANT SELECT ON assistant.trust_policy TO aiyori_work;

-- The calls a trust rule let run in the last hour, with their outside
-- recipients; the work role writes one per call and drops the rule's
-- older ones as it does. A rule's removal removes them.
CREATE TABLE assistant.trust_uses (
    hook_id  uuid NOT NULL REFERENCES assistant.hooks (id) ON DELETE CASCADE,
    used_at  timestamptz NOT NULL,
    external integer NOT NULL CHECK (external >= 0)
);
CREATE INDEX trust_uses_hook ON assistant.trust_uses (hook_id, used_at);
GRANT SELECT, INSERT, DELETE ON assistant.trust_uses TO aiyori_work;

ALTER TABLE assistant.confirmations
    ADD COLUMN ask jsonb NOT NULL DEFAULT '{}' CHECK (octet_length(ask::text) <= 32768);
GRANT INSERT (ask) ON assistant.confirmations TO aiyori_work;
