-- contract: v0.1.23 the check of a hook's action is replaced by a wider one that admits proceed; nothing is removed, and the release before ignores a proceed hook it reads, so a rollback asks before every writing tool as before
-- A rule hook may take the action proceed (docs/explanation/agent-tools.md, docs/explanation/connectors.md): the
-- organization's alone, it lets the writing tools it names that ask the
-- person by default (a module's, in the person's own account) run
-- without asking. It names its tools, never all of them: at least one
-- pattern, none that is only a wildcard.

-- +goose Up
ALTER TABLE assistant.hooks
    DROP CONSTRAINT hooks_action_check,
    ADD CONSTRAINT hooks_action_check CHECK (action IN ('allow', 'deny', 'confirm', 'proceed', 'redact', 'cap')),
    ADD CONSTRAINT hooks_proceed_check CHECK (
        action <> 'proceed'
        OR (scope = 'organization' AND cardinality(tools) > 0 AND NOT ('*' = ANY (tools)))
    );
