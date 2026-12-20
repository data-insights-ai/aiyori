-- contract: v0.2.0 a rule that lets a call run without asking is a trust rule (docs/explanation/trust-rules.md), and v0.2.0 reads no proceed rule, so the proceed rules v0.1.22 wrote while 00017 rolled out become trust rules here as 00017 turned the older ones, and the action check no longer admits proceed. v0.1.35 writes no proceed rule and reads the trust rules: it runs on this schema, and a rollback to it changes nothing
-- A proceed rule becomes a trust rule that lifts no more than it did:
-- without targets, of its tools; with targets that all name
-- destinations, of those; any other is removed, as it would lift more.

-- +goose Up
SET LOCAL lock_timeout = '5s';
DELETE FROM assistant.hooks WHERE action = 'proceed' AND (scope <> 'organization' OR cardinality(targets) > 0 AND EXISTS (
    SELECT FROM unnest(targets) AS t WHERE t !~ '^(mail:[^ *@]*@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+|host:(\*\*?\.)?[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+|(folder|file):[^ */]+)$'
));
UPDATE assistant.hooks SET action = 'trust', level = CASE WHEN cardinality(targets) = 0 THEN 'tool' ELSE 'target' END WHERE action = 'proceed';
ALTER TABLE assistant.hooks
    DROP CONSTRAINT hooks_proceed_check,
    DROP CONSTRAINT hooks_action_check,
    ADD CONSTRAINT hooks_action_check CHECK (action IN ('allow', 'deny', 'confirm', 'trust', 'redact', 'cap')) NOT VALID;
